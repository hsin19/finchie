#!/usr/bin/env bash
# Fails when this branch changes, renames, or deletes a migration BASE already has, or adds one that is misnamed
# or does not come after BASE's newest. Compares with the working tree, so a change fails before it is committed.
#
# The one way to take migrations away is a baseline, NNNNN_baseline.sql, in place of every one up to NNNNN. It keeps
# the number of the last, so a database that ran them skips it, and a new one runs it alone. It passes when it builds
# what they built (compared in a throwaway Postgres, which needs Docker), and when no backup needs them any more.
#
# Usage: migrations.sh <base ref>            BASE is what this branch left, which may have moved on since
#        migrations.sh --before <commit>     the commit this branch stood at before a push, forced or not
#        migrations.sh --squash [<base ref>] writes the baseline of BASE's (default origin/main) that are old enough
set -euo pipefail
shopt -s nullglob

# A backup is restored at the schema it was taken at, and the homelab keeps its backups for 30 days. One more for the
# release to get there.
keep_days=31

cd "$(git rev-parse --show-toplevel)"
dir=apps/backend/internal/db/migrations

# The number of a migration, 0 for one that has none.
number() { sed -e 's|.*/0*\([0-9][0-9]*\)_[^/]*$|\1|' -e t -e 's/.*/0/'; }
list() { git ls-tree --name-only "$1" -- "$dir/" | grep '\.sql$' || true; }
# The statements of a migration, without the way back.
up() { awk '/^-- \+goose Down/ { exit } on { print } /^-- \+goose Up/ { on = 1 }'; }
# The day a migration may go: keep_days after the merge that brought it to main, not after it was written.
may_go() { # may_go <ref> <path>
    local merged
    merged=$(git log -1 --first-parent --format=%ct "$1" -- "$2")
    echo $((merged + keep_days * 86400))
}
day() { date -u -r "$1" +%F 2>/dev/null || date -u -d "@$1" +%F; }

# What the migrations read on stdin build: the schema, then the rows they seed, in any order.
built() { # built <container> <database>
    docker exec "$1" createdb -U postgres "$2"
    docker exec -i "$1" psql -qXv ON_ERROR_STOP=1 -U postgres -d "$2" >/dev/null
    # \restrict carries a random token. Warnings about circular foreign keys are for restoring the rows, unless it fails.
    docker exec "$1" pg_dump -U postgres --schema-only "$2" | sed '/^\\\(un\)\{0,1\}restrict /d'
    docker exec "$1" pg_dump -U postgres --data-only --inserts "$2" 2>/dev/null \
        | { grep -E '^(INSERT|SELECT pg_catalog.setval)' || true; } | sort
}

# Diffs what SINCE's migrations build with what the working tree's up to the same number do.
compare() { # compare <since>
    local newest image container path work
    newest=$(list "$1" | number | sort -n | tail -1)
    image=$(sed -n 's/^ *image: *\(postgres:[^ ]*\).*/\1/p' compose.yaml | head -1)
    work=$(mktemp -d)
    container=$(docker run -d --rm -e POSTGRES_PASSWORD=postgres "$image")
    # shellcheck disable=SC2064 # both are this call's
    trap "docker rm -f $container >/dev/null; rm -rf '$work'" EXIT
    # Over TCP: the server that sets the database up listens on the socket only.
    until docker exec "$container" pg_isready -qh 127.0.0.1 -U postgres; do
        docker inspect "$container" >/dev/null # gone: fail rather than wait
        sleep 0.3
    done
    for path in $(list "$1"); do git show "$1:$path" | up; done >"$work/before.sql"
    for path in "$dir"/*.sql; do
        (($(number <<<"$path") > newest)) || up <"$path"
    done >"$work/after.sql"
    built "$container" before <"$work/before.sql" >"$work/before"
    built "$container" after <"$work/after.sql" >"$work/after"
    diff -U2 -L "what the migrations on $1 build" -L "what this branch's build" "$work/before" "$work/after"
}

squash() { # squash <base>
    local path newest='' release='' tag target merged=() alone=()
    for path in $(list "$1"); do
        (($(may_go "$1" "$path") <= $(date +%s))) || break
        merged+=("$path")
        newest=$path
        [[ $(git show "$1:$path") != *'-- +goose NO TRANSACTION'* ]] || alone+=("$(basename "$path")")
    done
    if ((${#merged[@]} < 2)); then
        echo "migrations: nothing to merge, fewer than two are older than $keep_days days on $1"
        return
    fi
    for tag in $(git tag --sort=-version:refname --list 'v*'); do
        if git cat-file -e "$tag:$newest" 2>/dev/null; then release=$tag && break; fi
    done
    [[ -n $release ]] || { echo "migrations: no release has $newest, for older databases to go through" >&2 && return 1; }
    target=$dir/$(basename "$newest" | sed 's/_.*//')_baseline.sql
    {
        echo "-- Replaces migrations 1 to $(number <<<"$newest"): a database or backup from before the last of them goes through $release first."
        printf '\n-- +goose Up\n'
        for path in "${merged[@]}"; do git show "$1:$path" | up; done
        printf '%s\n' '-- +goose Down' '-- Nothing comes before it.'
    } >"$target.new"
    rm -f "${merged[@]}"
    mv "$target.new" "$target"
    cat <<MESSAGE
$target: ${#merged[@]} migrations one after another.
Make it read as the schema it builds: fold each ALTER into its CREATE TABLE, keeping the order of the columns, and
drop what only changed rows older databases held. Keep the comments that still hold. \`task history\` then fails on
anything that is not built the same.
MESSAGE
    ((${#alone[@]} == 0)) || echo "It runs in one transaction, which these could not: take out a VACUUM, or a CONCURRENTLY: ${alone[*]}"
}

before=false
case ${1-} in
    --squash)
        squash "${2:-origin/main}"
        exit
        ;;
    --compare) # for below: on its own, so that any step of it that fails ends it
        compare "$2"
        exit
        ;;
    --before)
        before=true
        shift
        ;;
esac
base=${1:?usage: migrations.sh [--before] <base ref> | --squash [<base ref>]}
if ! git rev-parse --verify --quiet "$base^{commit}" >/dev/null; then
    echo "migrations: no $base to compare with, nothing checked"
    exit 0
fi

bad=() squashed=()
if $before; then
    # Every migration the branch had before the push: a force push may replace or drop one that has run.
    since=$base
else
    # Against where this branch left BASE: a migration BASE gained since is not one this branch deleted.
    since=$(git merge-base "$base" HEAD)
fi

# A baseline that is new here, and the migration whose number it takes.
baseline='' upto=0
for path in "$dir"/*_baseline.sql; do
    git cat-file -e "$since:$path" 2>/dev/null && continue
    for last in $(list "$since"); do
        [[ $(number <<<"$last") == "$(number <<<"$path")" ]] || continue
        baseline=$path upto=$(number <<<"$last")
        until=$(may_go "$since" "$last")
        ((until <= $(date +%s))) \
            || squashed+=("$path: too early, backups from before $(basename "$last") are kept until $(day "$until") (UTC): run this again after that")
    done
done

while IFS=$'\t' read -r status path; do
    [[ $status == A ]] && continue
    [[ $status == D && -n $baseline ]] && (($(number <<<"$path") <= upto)) && continue
    bad+=("$path: changed since $base ($status)")
done < <(git diff --no-renames --name-status "$since" -- "$dir")

newest=$(list "$base" | number | sort -n | tail -1)
for path in "$dir"/*.sql; do
    git cat-file -e "$base:$path" 2>/dev/null && continue
    name=${path##*/}
    if [[ $path == "$baseline" ]]; then
        for old in "$dir"/*.sql; do
            [[ $old == "$path" ]] || (($(number <<<"$old") > upto)) || squashed+=("$old: still there, though $name replaces it")
        done
    elif ! [[ $name =~ ^([0-9]+)_[a-z0-9_]+\.sql$ ]]; then
        bad+=("$path: new, but not named NNNNN_<what>.sql")
    elif ((10#${BASH_REMATCH[1]} <= 10#${newest:-0})); then
        bad+=("$path: new, but not after $base's newest, $newest")
    fi
done

if [[ -n $baseline ]] && ! "$0" --compare "$since"; then
    squashed+=("$baseline: does not build what the migrations it replaces built, as above")
fi

if ((${#bad[@]})); then
    printf '%s\n' "${bad[@]}"
    cat <<MESSAGE
A migration on $base may already have run against a database, the deployment's or a laptop's, and goose
never runs one twice: a change to it would reach no database that ran it. Undo the change and put it in a
new migration numbered after the newest, named like the others (NNNNN_<what>.sql). To merge old ones into
one, \`task migrations:squash\`.
MESSAGE
fi
((${#squashed[@]} == 0)) || printf '%s\n' "${squashed[@]}"
((${#bad[@]} + ${#squashed[@]} == 0))
