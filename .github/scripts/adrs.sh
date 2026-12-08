#!/usr/bin/env bash
# Fails when docs/adr/ breaks its numbering or the root README's list of ADRs leaves one out.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
[[ -d docs/adr ]] || exit 0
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
  grep -q "\b$number [a-z]" README.md || bad+=("$path: missing from the list of ADRs in README.md")
done

if ((${#bad[@]})); then
  printf '%s\n' "${bad[@]}"
  cat <<MESSAGE
ADRs are docs/adr/NNNN-<slug>.md, numbered one after another, each in README.md's list ("NNNN <title in
lower case>"). An accepted ADR is not rewritten: a later correction goes in parentheses next to the sentence
it affects, and one superseded entirely gets a new ADR and a pointer to it.
MESSAGE
  exit 1
fi
