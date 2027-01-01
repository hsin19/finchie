#!/usr/bin/env bash
# Runs migrations.sh on a scratch repository: what may change about a migration that is on main, and that a
# baseline passes only in place of old ones it builds the same as. Without Docker, which compares them, it skips
# those, except in CI.
#
#   migrations-test.sh
set -euo pipefail

scripts=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
script=$scripts/migrations.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
# The scratch repository ignores the machine's git settings: hooks and signing would get in the way.
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
git init -q -b main "$work/repo"
grep 'image: postgres:' "$scripts/../../compose.yaml" | head -1 >"$work/repo/compose.yaml"
cd "$work/repo"
git config user.name test
git config user.email test@example.com
dir=apps/backend/internal/db/migrations
mkdir -p $dir

write() { # write <name> <statement>
    printf -- '-- +goose Up\n%s\n-- +goose Down\nSELECT 1;\n' "$2" >"$dir/$1.sql"
}
commit() { # commit <days ago>
    git add -A
    GIT_COMMITTER_DATE="$(($(date +%s) - $1 * 86400)) +0000" git commit -q -m "chore: migrate"
}
restore() {
    git reset -q --hard
    git clean -qfd
}

failures=0
expect() { # expect <case> <ok | what it says when it fails>
    local out status=0
    out=$("$script" main 2>&1) || status=$?
    if [[ $2 == ok && $status == 0 ]] || [[ $2 != ok && $status != 0 && $out == *"$2"* ]]; then
        echo "ok: $1"
    else
        echo "FAIL: $1: expected '$2', got exit $status: $out"
        failures=$((failures + 1))
    fi
    restore
}

write 00001_init "CREATE TABLE a (id BIGINT GENERATED ALWAYS AS IDENTITY, x TEXT NOT NULL);"
write 00002_seed "INSERT INTO a (x) VALUES ('kept');"
commit 90
write 00003_more "ALTER TABLE a ADD COLUMN y TEXT;"
commit 60
git tag v1.2.3
write 00004_new "ALTER TABLE a ADD COLUMN z TEXT;"
commit 3

write 00005_next "SELECT 1;"
expect "a new one after the newest" ok
write 00004_twice "SELECT 1;"
expect "a new one that takes the newest's number" "not after main's newest"
write 00002_seed "INSERT INTO a (x) VALUES ('changed');"
expect "a change to one on main" "00002_seed.sql: changed since main (M)"
git rm -q $dir/00001_init.sql
expect "one on main deleted" "00001_init.sql: changed since main (D)"

if ! docker info >/dev/null 2>&1 && [[ -z ${CI-} ]]; then
    echo "skipped: baselines, which need Docker"
    exit $((failures > 0))
fi

"$script" --squash main >/dev/null
if [[ $(echo $dir/*) != "$dir/00003_baseline.sql $dir/00004_new.sql" ]] \
    || ! grep -q 'goes through v1.2.3 first' $dir/00003_baseline.sql; then
    echo "FAIL: --squash merges the old ones, and names the release before it: $(head -1 $dir/*)"
    failures=$((failures + 1))
fi
cp $dir/00003_baseline.sql "$work/baseline.sql"
expect "a baseline as --squash writes it" ok

tidy() { # tidy <the baseline's statements>
    git rm -q $dir/0000[123]_*.sql
    write 00003_baseline "$1"
}
tidy "CREATE TABLE a (id BIGINT GENERATED ALWAYS AS IDENTITY, x TEXT NOT NULL, y TEXT); INSERT INTO a (x) VALUES ('kept');"
expect "one tidied by hand" ok
tidy "CREATE TABLE a (id BIGINT GENERATED ALWAYS AS IDENTITY, y TEXT, x TEXT NOT NULL); INSERT INTO a (x) VALUES ('kept');"
expect "one with its columns in another order" "does not build what"
tidy "CREATE TABLE a (id BIGINT GENERATED ALWAYS AS IDENTITY, x TEXT NOT NULL, y TEXT);"
expect "one without a seeded row" "does not build what"
tidy "CREATE TABLE a (id BIGINT; "
expect "one that does not run" "does not build what"
cp "$work/baseline.sql" $dir/00003_baseline.sql
git rm -q $dir/0000[12]_*.sql
expect "one beside a migration it replaces" "00003_more.sql: still there"
git rm -q $dir/0000[123]_*.sql
cp "$work/baseline.sql" $dir/00003_baseline.sql
write 00004_new "ALTER TABLE a ADD COLUMN zz TEXT;"
expect "one that comes with a change to a later migration" "00004_new.sql: changed since main (M)"
git rm -q $dir/*.sql
mkdir -p $dir
write 00004_baseline "CREATE TABLE a (id BIGINT GENERATED ALWAYS AS IDENTITY, x TEXT NOT NULL, y TEXT, z TEXT); INSERT INTO a (x) VALUES ('kept');"
expect "one in place of a migration a backup may need" "too early"

((failures == 0))
