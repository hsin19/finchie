#!/usr/bin/env bash
# Fails on a commit after BASE whose subject is not a Conventional Commit in English with one of this
# repository's scopes. Usage: commits.sh <base ref>
set -euo pipefail

base=${1:?usage: commits.sh <base ref>}
if ! git rev-parse --verify --quiet "$base^{commit}" >/dev/null; then
    echo "commits: no $base to compare with, nothing checked"
    exit 0
fi

types='feat|fix|perf|refactor|test|docs|ci|build|chore|style|revert'
# The components; deps and deps-dev are Dependabot's.
scopes='backend|parser|web|cli|mailbox|proto|docs|deps|deps-dev'
pattern="^($types)(\(($scopes)\))?!?: [^ ]"

bad=()
while IFS= read -r line; do
    subject=${line#* }
    if ! [[ $subject =~ $pattern ]] || LC_ALL=C grep -q '[^ -~]' <<<"$subject"; then
        bad+=("$line")
    fi
done < <(git log --no-merges --format='%h %s' "$base..HEAD")

if ((${#bad[@]})); then
    printf '%s\n' "${bad[@]}"
    cat <<MESSAGE
These subjects are not Conventional Commits in English: type(scope): summary, ASCII only.
- type: ${types//|/, }
- scope: the component changed (backend, parser, web, cli, mailbox, proto, docs), left out for a change
  across components
Reword them before they are pushed: git commit --amend for the last one.
MESSAGE
    exit 1
fi
