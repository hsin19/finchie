#!/usr/bin/env bash
# Fails when `task check` and check.yml do not run the same checks: one only CI runs surprises a push that
# passed here, and one only `task check` runs lets a change through that nobody ran it on.
set -euo pipefail
export LC_ALL=C

cd "$(git rev-parse --show-toplevel)"
workflow=.github/workflows/check.yml

# Commands, one a line, as the checks they run: a task by its name, generated.sh by what it regenerates (CI
# splits that between jobs), and anything else as it is.
checks() {
    sed -E 's/^task ([^ ]+).*/\1/' | awk '$1 ~ /generated\.sh$/ { for (i = 2; i <= NF; i++) print "generated.sh " $i; next } { print }' | sort -u
}

# HEAD: proto:breaking leaves itself out when the ref it compares with is not there, as in CI's shallow clone.
plan=$(task --dry --color=false check AGAINST=HEAD 2>&1) || {
    echo "$plan"
    exit 1
}
here=$(sed -nE -e 's/^task: \[generated\] //p' -e t -e 's/^task: \[([^]]+)\].*/task \1/p' <<<"$plan" | checks)
# `run: |` blocks work out what a step needs; installing is no check.
ci=$(sed -nE 's/^ +(- )?run: ([^|].*)/\2/p' "$workflow" | grep -vE '^task [a-z0-9]+:install$' | checks)

only_here=$(comm -23 <(echo "$here") <(echo "$ci"))
only_ci=$(comm -13 <(echo "$here") <(echo "$ci"))
if [[ -n $only_here || -n $only_ci ]]; then
    [[ -z $only_here ]] || printf 'Only task check runs:\n%s\n' "$only_here"
    [[ -z $only_ci ]] || printf 'Only %s runs:\n%s\n' "$workflow" "$only_ci"
    cat <<MESSAGE
A check is a task, in a Taskfile's \`check\` (the root one's, or a component's, which that runs) and in a step
of $workflow, \`run: task <name>\`, so passing here means passing there.
MESSAGE
    exit 1
fi
