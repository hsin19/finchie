#!/usr/bin/env bash
# Parse every document of the deployment with two versions of Finchie and diff what each one's API reads
# back: documents, statements and their transactions, accounts and their lines, units, net worth,
# investments, and open notifications. A refactor shows no difference; a fix shows the documents it
# changes, and nothing else.
#
# The documents come from the deployment through the CLI with its settings (apps/cli/README.md), cached
# in .local/documents/ (ADR 0006). Each version gets an empty database in a Postgres container of its own,
# its own parser and backend built from its tree, and the documents uploaded in the deployment's order,
# parsed one at a time, so the two runs differ only in code. What the owner entered by hand and what
# exchanges report are not in the documents, so neither version has them. The backend reaches nothing
# outside this machine (a proxy that refuses), so rates, quotes, and pushes stay out of the comparison.
# Ids and times differ between runs by nature: statements and documents are named by the deployment's
# document id, accounts by institution, kind, number, and label, units by kind, symbol, and code.
#
#   compare.sh [<base-ref> [<ref>]]
#
# <ref> defaults to this checkout's working tree, and <base-ref>, left out or empty, to where <ref> left
# origin/main: what the change itself does, not what reached main after it branched. Before a release, give
# the version the deployment runs, its last tag, to see everything the release changes.
#
# Exits 1 when the two differ; the diff is in .local/compare/<time>/diff.txt.
set -euo pipefail

base_ref=${1:-}
ref=${2:-}
root=$(git rev-parse --show-toplevel)
cli=$root/apps/cli
documents=$root/.local/documents
parser_env=$root/.local/parser.env
out=$root/.local/compare/$(date +%Y%m%d-%H%M%S)
today=$(TZ=Asia/Taipei date +%F)

finchie() { uv run --quiet --project "$cli" finchie "$@"; }
sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
free_port() { python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
listening() { nc -z 127.0.0.1 "$1" >/dev/null 2>&1; }
die() {
    echo "compare: $*" >&2
    exit 2
}

[ -f "$parser_env" ] || die "no $parser_env: the parser needs the owner's details to open the statements (ADR 0014)"
[ -z "$ref" ] || git rev-parse --verify --quiet "$ref^{commit}" >/dev/null || die "no commit $ref"
if [ -z "$base_ref" ]; then
    base_ref=$(git merge-base origin/main "${ref:-HEAD}") || die "${ref:-HEAD} shares no history with origin/main"
fi
git rev-parse --verify --quiet "$base_ref^{commit}" >/dev/null || die "no commit $base_ref"

umask 077
mkdir -p "$documents" "$out"
work=$(mktemp -d)
container=finchie-compare-$$
pids=()
# Bash 3.2, macOS's own, takes an empty "${pids[@]}" for unset.
stop() {
    for pid in ${pids[@]+"${pids[@]}"}; do kill "$pid" 2>/dev/null || true; done
    pids=()
}
cleanup() {
    stop
    docker rm -f "$container" >/dev/null 2>&1 || true
    for tree in "$work"/tree-*; do
        [ -d "$tree" ] && git -C "$root" worktree remove --force "$tree" >/dev/null 2>&1
    done
    rm -rf "$work"
}
trap cleanup EXIT

echo "Fetching the deployment's documents into $documents"
finchie list-documents --all | jq -r '[.id, .sha256, .filename] | @tsv' | sort -n >"$out/documents.tsv"
fetched=0
while IFS=$'\t' read -r id sha _; do
    file=$documents/$id.eml
    [ -f "$file" ] && [ "$(sha256 "$file")" = "$sha" ] && continue
    finchie get-document-content "$id" >"$work/content"
    [ "$(sha256 "$work/content")" = "$sha" ] || die "document $id: the bytes received do not match its sha256"
    mv "$work/content" "$file"
    fetched=$((fetched + 1))
done <"$out/documents.tsv"
echo "  $(wc -l <"$out/documents.tsv" | tr -d ' ') documents, $fetched fetched"
# The deployment's id of each document, by its bytes.
jq -Rn '[inputs | split("\t") | {key: .[1], value: (.[0] | tonumber)}] | from_entries' \
    <"$out/documents.tsv" >"$work/ids.json"

echo "Starting Postgres"
docker run -d --name "$container" -e POSTGRES_USER=finchie -e POSTGRES_PASSWORD=finchie \
    -p 127.0.0.1::5432 "$(sed -n 's/^ *image: *\(postgres:.*\)$/\1/p' "$root/compose.yaml")" >/dev/null
for _ in $(seq 60); do
    docker exec "$container" pg_isready -U finchie -q 2>/dev/null && break
    sleep 1
done
docker exec "$container" pg_isready -U finchie -q || die "Postgres did not start"
pg_port=$(docker port "$container" 5432/tcp | head -1 | sed 's/.*://')
psql() { docker exec "$container" psql -U finchie -d "$1" -Atc "$2"; }

wait_for() { # wait_for <seconds> <what> <command...>
    local seconds=$1 what=$2
    shift 2
    for _ in $(seq "$seconds"); do
        "$@" && return 0
        sleep 1
    done
    die "$what"
}

# Every parse and every notice it raises is done, twice over, so as not to catch the moment between a
# parse finishing and the notice job it queues.
busy() {
    psql "$1" "SELECT count(*) FROM river_job WHERE kind IN ('parse_document', 'notify')
    AND state NOT IN ('completed', 'discarded', 'cancelled')"
}
idle() {
    [ "$(busy "$1")" = 0 ] && sleep 3 && [ "$(busy "$1")" = 0 ]
}

# The normalization every file goes through: ids that differ between runs become what they stand for, and
# times go. Defined after the maps are bound, since jq binds names where a function is defined.
read -r -d '' NORM <<'JQ' || true
$m.document as $document | $m.statement as $statement | $m.account as $account | $m.unit as $unit
| def norm: walk(
  if type == "object" then
    (if (.statementId | type) == "number" then .statementId = ($statement[.statementId | tostring] // "?") else . end)
    | (if (.documentId | type) == "number" then .documentId = ($document[.documentId | tostring] // "?") else . end)
    | (if (.duplicateOf | type) == "number" then .duplicateOf = ($document[.duplicateOf | tostring] // "?") else . end)
    | (if (.accountId | type) == "number" then .accountId = ($account[.accountId | tostring] // "?") else . end)
    | (if (.unitId | type) == "number" then .unitId = ($unit[.unitId | tostring] // "?") else . end)
    | del(.id, .receivedAt, .parsedAt, .raisedAt, .readAt, .handledAt, .resolvedAt)
  else . end);
JQ

run() { # run <name> <ref, or empty for this checkout>
    local name=$1 at=$2 tree dir api parser_port http_port
    dir=$out/$name
    mkdir -p "$dir" "$out/logs"
    if [ -n "$at" ]; then
        tree=$work/tree-$name
        git -C "$root" worktree add --quiet --detach "$tree" "$at"
        echo "$name: $(git -C "$tree" log -1 --format='%h %s')"
    else
        tree=$root
        echo "$name: this checkout, $(git -C "$tree" log -1 --format='%h %s')$(git -C "$tree" diff --quiet HEAD || echo ' (with uncommitted changes)')"
    fi

    echo "  building"
    (cd "$tree/apps/backend" && go build -o "$work/backend-$name" ./cmd/backend)
    uv sync --quiet --frozen --project "$tree/apps/parser"

    docker exec "$container" createdb -U finchie "$name"
    parser_port=$(free_port)
    (
        set -a
        # shellcheck source=/dev/null
        source "$parser_env"
        exec env PARSER_HOST=127.0.0.1 PARSER_PORT="$parser_port" PARSER_LOG_LEVEL=WARNING \
            "$tree/apps/parser/.venv/bin/python" -m finchie_parser
    ) >"$out/logs/$name-parser.log" 2>&1 &
    pids+=($!)
    wait_for 120 "$name: the parser did not start (see $out/logs/$name-parser.log)" listening "$parser_port"

    http_port=$(free_port)
    api=http://127.0.0.1:$http_port
    env -i PATH="$PATH" HOME="$HOME" \
        BACKEND_DATABASE_URL="postgres://finchie:finchie@127.0.0.1:$pg_port/$name?sslmode=disable" \
        BACKEND_HTTP_ADDR="127.0.0.1:$http_port" BACKEND_PARSER_ADDR="127.0.0.1:$parser_port" \
        BACKEND_PARSE_CONCURRENCY=1 BACKEND_LOG_FORMAT=text \
        HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 NO_PROXY=127.0.0.1,localhost \
        "$work/backend-$name" >"$out/logs/$name-backend.log" 2>&1 &
    pids+=($!)
    wait_for 60 "$name: the backend did not start (see $out/logs/$name-backend.log)" curl -sf "$api/healthz" -o /dev/null

    echo "  parsing $(wc -l <"$out/documents.tsv" | tr -d ' ') documents"
    while IFS=$'\t' read -r id _; do
        curl -sf -F "file=@$documents/$id.eml" "$api/api/documents" -o /dev/null || die "$name: uploading document $id failed"
    done <"$out/documents.tsv"
    wait_for 1800 "$name: parsing did not finish in 30 minutes (see $out/logs/$name-backend.log)" idle "$name"

    echo "  reading back"
    get() { curl -sf "$api$1" || die "$name: GET $1 failed"; }
    local page before=""
    : >"$work/documents.jsonl"
    while :; do
        page=$(get "/api/documents?limit=500${before:+&before=$before}")
        jq -c '.items[]' <<<"$page" >>"$work/documents.jsonl"
        [ "$(jq '.items | length' <<<"$page")" -lt 500 ] && break
        before=$(jq '.items[-1].id' <<<"$page")
    done
    get "/api/statements?limit=500" >"$work/statements.json"
    [ "$(jq length "$work/statements.json")" -lt 500 ] || die "500 statements or more: list them a page at a time"
    get "/api/accounts" >"$work/accounts.json"
    get "/api/units" >"$work/units.json"

    local maps
    maps=$(jq -n --slurpfile ids "$work/ids.json" --slurpfile docs "$work/documents.jsonl" \
        --slurpfile statements "$work/statements.json" --slurpfile accounts "$work/accounts.json" \
        --slurpfile units "$work/units.json" '
    ($docs | map({key: (.id | tostring), value: $ids[0][.sha256]}) | from_entries) as $document
    | {
        document: $document,
        statement: ($statements[0] | map({key: (.id | tostring), value: "document \($document[.documentId | tostring])"}) | from_entries),
        account: ($accounts[0] | map({key: (.id | tostring), value: ([.institution, .kind, .number, (.label // "")] | join("/"))}) | from_entries),
        unit: ($units[0] | map({key: (.id | tostring), value: ([.kind, .symbol, (.code // "")] | join(":"))}) | from_entries)
      }')
    normalize() { jq --argjson m "$maps" "$NORM $1"; }

    mkdir -p "$dir/documents" "$dir/statements" "$dir/accounts"
    local item key
    while read -r item; do
        key=$(jq --argjson m "$maps" -r '$m.document[.id | tostring]' <<<"$item")
        normalize 'norm' <<<"$item" >"$dir/documents/$key.json"
    done <"$work/documents.jsonl"
    for id in $(jq '.[].id' "$work/statements.json"); do
        key=$(jq --argjson m "$maps" -r --arg id "$id" '$m.statement[$id] | sub("^document "; "")' <<<"{}")
        jq -n --argjson statement "$(get "/api/statements/$id")" --argjson transactions "$(get "/api/statements/$id/transactions")" \
            '{statement: $statement, transactions: $transactions}' | normalize 'norm' >"$dir/statements/$key.json"
    done
    for id in $(jq '.[].id' "$work/accounts.json"); do
        key=$(jq --argjson m "$maps" -r --arg id "$id" '$m.account[$id] | gsub("/"; "_")' <<<"{}")
        local offset=0 lines="[]" batch
        while :; do
            batch=$(get "/api/accounts/$id/lines?limit=500&offset=$offset")
            lines=$(jq -n --argjson a "$lines" --argjson b "$batch" '$a + $b')
            [ "$(jq length <<<"$batch")" -lt 500 ] && break
            offset=$((offset + 500))
        done
        jq -n --argjson account "$(get "/api/accounts/$id")" --argjson lines "$lines" \
            '{account: $account, lines: $lines}' | normalize 'norm' >"$dir/accounts/$key.json"
    done
    normalize 'norm | sort_by(tojson)' <"$work/units.json" >"$dir/units.json"
    get "/api/net-worth/history?from=2015-01-01&to=$today&step=month" | normalize 'norm' >"$dir/net-worth.json"
    get "/api/investments/history?from=2015-01-01&to=$today&step=month" | normalize 'norm' >"$dir/investments.json"
    get "/api/notifications?open=true&limit=500" | normalize 'norm | .items | sort_by(tojson)' >"$dir/notifications.json"

    stop
    echo "  $(find "$dir/documents" "$dir/statements" "$dir/accounts" -name '*.json' | wc -l | tr -d ' ') files in $dir"
}

# Exits 1, through being the script's last command, when the two differ: a plain `exit` at the end of the
# script hides from ShellCheck 0.11 every function only called through trap or wait_for.
report() {
    cd "$out"
    if diff -ru base new >diff.txt; then
        echo "No difference."
        return 0
    fi
    echo "Differences (the whole diff: $out/diff.txt):"
    diff -rq base new >"$work/changes" || true
    local part names
    for part in documents statements accounts; do
        names=$(sed -nE "s#^Files base/$part/(.+)\.json and .*#\1#p; s#^Only in (base|new)/$part: (.+)\.json\$#\2 (only in \1)#p" \
            "$work/changes" | sort -n | paste -sd, - | sed 's/,/, /g')
        [ -z "$names" ] || echo "  $part: $names"
    done
    sed -nE 's#^Files base/([^/]+) and .*#  \1#p; s#^Only in (base|new): (.+)$#  \2 (only in \1)#p' "$work/changes"
    # A statement that changed under an unchanged parser version is the backend's doing or a parser that changed
    # without saying so: the backend parses a document again only when its parser's version moves (ADR 0005).
    sed -nE 's#^Files base/statements/([0-9]+)\.json and .*#\1#p' "$work/changes" | while read -r file; do
        jq -rs 'if .[0].parserVersion == .[1].parserVersion then "\(.[1].parser)@\(.[1].parserVersion)" else empty end' \
            "base/documents/$file.json" "new/documents/$file.json"
    done | sort | uniq -c | while read -r count version; do
        echo "  $version: $count statements changed and its version did not; if the parser's output changed, bump the version"
    done
    return 1
}

run base "$base_ref"
run new "$ref"
report
