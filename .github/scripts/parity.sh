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

# The commands that the given tasks would run, as `task: [<task>] <command>`.
plan() {
    local out
    # --verbose: check:slim is silent. HEAD: proto:breaking leaves itself out when the ref it compares with is not
    # there, as in CI's shallow clone.
    if ! out=$(task --dry --verbose --color=false "$@" AGAINST=HEAD 2>&1); then
        echo "$out" >&2
        return 1
    fi
    echo "$out"
}
all=$(plan check)
# Task cannot see what run-checks starts for check:slim, so ask it about those tasks by name.
read -ra slim < <(sed -nE 's/^task: \[check:slim\] .* run-checks task //p' <<<"$all" | sed 's/ then / /g')
all+=$'\n'$(plan "${slim[@]}")
here=$(sed -nE -e '/^task: \[check:slim\]/d' -e 's/^task: \[generated\] //p' -e t -e 's/^task: \[([^]]+)\].*/task \1/p' <<<"$all" | checks)
# `run: |` blocks work out what a step needs; installing is no check.
ci=$(sed -nE 's/^ +(- )?run: ([^|].*)/\2/p' "$workflow" | grep -vE '^task [a-z0-9]+:install$' | checks)

only_here=$(comm -23 <(echo "$here") <(echo "$ci"))
only_ci=$(comm -13 <(echo "$here") <(echo "$ci"))
if [[ -n $only_here || -n $only_ci ]]; then
    [[ -z $only_here ]] || printf 'Only task check runs:\n%s\n' "$only_here"
    [[ -z $only_ci ]] || printf 'Only %s runs:\n%s\n' "$workflow" "$only_ci"
    cat <<MESSAGE
A check is a task, in the list of \`check:slim\` (an end-to-end test: in \`check\`) and in a step of
$workflow, \`run: task <name>\`, so passing here means passing there.
MESSAGE
    exit 1
fi
