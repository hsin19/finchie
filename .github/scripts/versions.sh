#!/usr/bin/env bash
# Fails when files that pin the same thing pin different versions of it: the tests would pass on one and the
# deployment run another. Dependabot moves some of them alone, and the images are only built for a release.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

# pin <file> <line, the version its one group>: every version the file pins, or that it pins none.
pin() {
    local found version
    found=$(sed -nE "s~^$2\$~\1~p" "$1")
    while read -r version; do echo "  $1: $version"; done <<<"${found:-no line like $2}"
}

bad=0
# same <what>, with pin's lines on stdin.
same() {
    local pins
    pins=$(cat)
    if (($(cut -d: -f2- <<<"$pins" | LC_ALL=C sort -u | wc -l) != 1)); then
        printf '%s is pinned at more than one version:\n%s\n' "$1" "$pins"
        bad=1
    fi
}

same Postgres < <(
    pin compose.yaml ' *image: postgres:(.*)'
    pin apps/backend/internal/testdb/testdb.go 'const image = "postgres:(.*)"'
)
same Python < <(
    for file in apps/parser/.python-version apps/cli/.python-version e2e/.python-version; do pin "$file" '(.*)'; done
    pin apps/parser/Dockerfile 'FROM python:([0-9.]+).*'
)
same Node < <(
    for file in apps/web/.node-version apps/mailbox/.node-version; do pin "$file" '(.*)'; done
    pin apps/backend/Dockerfile 'FROM node:([0-9.]+).*'
)

if ((bad)); then
    echo "Move them together, in one commit. A new Python also needs wheels for it, onnxruntime's above all."
    exit 1
fi
