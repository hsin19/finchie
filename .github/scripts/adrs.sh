#!/usr/bin/env bash
# Fails when docs/adr/ breaks its numbering or the root README's list of ADRs disagrees with it.
set -euo pipefail
shopt -s nullglob

cd "$(git rev-parse --show-toplevel)"
if [[ ! -d docs/adr ]]; then
    echo "docs/adr/ is missing"
    exit 1
fi
# The README's sentence that lists every ADR: "... are in [`docs/adr/`](docs/adr/): 0001 rewrite as V2, ...".
listed=$(grep -m1 '](docs/adr/):' README.md | grep -oE '(^|[:,] )[0-9]{4} ' | grep -oE '[0-9]{4}' || true)

bad=()
expected=1
for path in docs/adr/*.md; do
    name=${path##*/}
    if ! [[ $name =~ ^([0-9]{4})-[a-z0-9-]+\.md$ ]]; then
        bad+=("$path: not named NNNN-<slug>.md")
        continue
    fi
    number=${BASH_REMATCH[1]}
    ((10#$number == expected)) || bad+=("$path: numbered $number, expected $(printf '%04d' "$expected")")
    expected=$((10#$number + 1))
    grep -qx "$number" <<<"$listed" || bad+=("$path: missing from the list of ADRs in README.md")
done
for number in $listed; do
    files=(docs/adr/"$number"-*.md)
    ((${#files[@]})) || bad+=("README.md lists ADR $number, which docs/adr/ does not have")
done

if ((${#bad[@]})); then
    printf '%s\n' "${bad[@]}"
    cat <<MESSAGE
ADRs are docs/adr/NNNN-<slug>.md, numbered one after another, each in README.md's sentence that lists them
("NNNN <title>", comma-separated). An accepted ADR is not rewritten: a later correction goes in parentheses
next to the sentence it affects, and one superseded entirely gets a new ADR and a pointer to it.
MESSAGE
    exit 1
fi
