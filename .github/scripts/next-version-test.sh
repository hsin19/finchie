#!/usr/bin/env bash
# Runs next-version.sh on a scratch repository: what releases and at which step, and that a breaking change
# fails rather than ship as a minor or patch.
#
#   next-version-test.sh
set -euo pipefail

script=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/next-version.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
# The scratch repository ignores the machine's git settings: hooks and signing would get in the way.
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
git init -q -b main "$work/repo"
cd "$work/repo"
git config user.name test
git config user.email test@example.com

commit() { # commit <file> <message> [<body>]
    mkdir -p "$(dirname "$1")"
    echo "$RANDOM" >>"$1"
    git add "$1"
    git commit -q -m "$2" ${3:+-m "$3"}
}

failures=0
expect() { # expect <case> <a version | none | breaking>
    local out status=0 ok=false
    out=$("$script" 2>"$work/err") || status=$?
    case $2 in
        none) [[ $status == 0 && -z $out ]] && ok=true ;;
        breaking) [[ $status == 1 ]] && grep -q "Breaking since" "$work/err" && ok=true ;;
        *) [[ $status == 0 && $out == "$2" ]] && ok=true ;;
    esac
    if $ok; then
        echo "ok: $1"
    else
        echo "FAIL: $1: expected $2, got exit $status, output '$out', stderr: $(cat "$work/err")"
        failures=$((failures + 1))
    fi
}

commit apps/backend/main.go "feat(backend): start"
git tag v2.4.1
expect "nothing since the last tag" none

commit apps/backend/main_test.go "test(backend): cover start"
commit apps/web/README.md "docs(web): explain start"
commit .github/workflows/check.yml "ci: check start"
expect "tests, docs, and CI ship in no image" none

commit apps/parser/uv.lock "chore(deps): bump pdfplumber"
expect "a dependency the image is built from" 2.4.2

commit apps/web/src/app.ts "feat(web): show start"
expect "a feat among them" 2.5.0

git tag v2.5.0
commit apps/parser/src/parse.py "feat(parser)!: drop the old reply"
expect "a breaking subject" breaking
grep -q "drop the old reply" "$work/err" || {
    echo "FAIL: the error names the breaking commit: $(cat "$work/err")"
    failures=$((failures + 1))
}

git tag v3.0.0
expect "once the major is tagged by hand" none

commit apps/backend/api.go "fix(backend): rename a field" "BREAKING CHANGE: clients read the new name"
expect "a BREAKING CHANGE footer" breaking

git tag v4.0.0
commit .github/workflows/check.yml "ci!: require a newer runner"
commit apps/backend/api.go "fix(backend): keep the field"
expect "a breaking change outside the images" 4.0.1

[ "$failures" = 0 ] || exit 1
