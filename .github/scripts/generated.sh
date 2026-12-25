#!/usr/bin/env bash
# Runs the given Task targets, which regenerate code, and fails if that changed any file: the copy in the
# tree was stale or edited by hand. Works on a dirty tree, so it runs before a commit as well as in CI.
# Usage: generated.sh <task>...
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
snapshot() {
    # Regular files only: a link (.claude/skills, to a folder) has no content of its own, and a file deleted in the
    # tree has none at all.
    git ls-files -z --cached --others --exclude-standard | while IFS= read -r -d '' file; do
        if [[ -f $file && ! -L $file ]]; then
            printf '%s\0' "$file"
        fi
    done | xargs -0 shasum | sort -k2
}
before=$(snapshot)
task "$@"
after=$(snapshot)
# Changed, added, or removed by regenerating.
changed=$(diff <(echo "$before") <(echo "$after") | sed -n 's/^[<>] [0-9a-f]*  //p' | sort -u || true)

if [[ -n $changed ]]; then
    echo "$changed"
    cat <<MESSAGE
Regenerating changed the files above, so they were stale or edited by hand; they are regenerated now, so
commit them. Generated code is never edited by hand: change its source and regenerate.
- proto/                                      -> task proto (Go and Python stubs)
- internal/db/queries/*.sql, migrations       -> task backend:generate (sqlc, internal/db/dbq/)
- apps/backend/api/openapi.yaml               -> task backend:generate (internal/api/openapi.gen.go)
                                                 and task web:generate (apps/web/src/lib/api/schema.d.ts)
- the parsers' claims (senders, subjects)     -> task parser:generate (internal/mailfilter/gmail-filters.xml)
MESSAGE
    exit 1
fi
