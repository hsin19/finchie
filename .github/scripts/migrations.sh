#!/usr/bin/env bash
# Fails when a migration BASE already has is changed, renamed, or deleted, or when a new one does not come
# after BASE's newest. Compares with the working tree, so a change fails before it is committed.
# Usage: migrations.sh <base ref>
set -euo pipefail

base=${1:?usage: migrations.sh <base ref>}
dir=apps/backend/internal/db/migrations
if ! git rev-parse --verify --quiet "$base^{commit}" >/dev/null; then
  echo "migrations: no $base to compare with, nothing checked"
  exit 0
fi

bad=()
while IFS=$'\t' read -r status path _; do
  [[ $status == A ]] || bad+=("$path: changed since $base ($status)")
done < <(git diff --name-status "$base" -- "$dir")

newest=$(git ls-tree --name-only "$base" -- "$dir/" | sed -n 's|.*/\([0-9]*\)_.*|\1|p' | sort -n | tail -1)
for path in "$dir"/*.sql; do
  git cat-file -e "$base:$path" 2>/dev/null && continue
  name=${path##*/}
  if ((10#${name%%_*} <= 10#${newest:-0})); then
    bad+=("$path: new, but not after $base's newest, $newest")
  fi
done

if ((${#bad[@]})); then
  printf '%s\n' "${bad[@]}"
  cat <<MESSAGE
A migration on $base may already have run against a database, the deployment's or a laptop's, and goose
never runs one twice: a change to it would reach no database that ran it. Undo the change and put it in a
new migration numbered after the newest (goose create, or copy the newest's form).
MESSAGE
  exit 1
fi
