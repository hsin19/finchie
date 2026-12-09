#!/usr/bin/env bash
# Fails when this branch changes, renames, or deletes a migration BASE already has, or adds one that is misnamed
# or does not come after BASE's newest. Compares with the working tree, so a change fails before it is committed.
# Usage: migrations.sh <base ref>
set -euo pipefail
shopt -s nullglob

cd "$(git rev-parse --show-toplevel)"
base=${1:?usage: migrations.sh <base ref>}
dir=apps/backend/internal/db/migrations
if ! git rev-parse --verify --quiet "$base^{commit}" >/dev/null; then
  echo "migrations: no $base to compare with, nothing checked"
  exit 0
fi

bad=()
# Against where this branch left BASE: a migration BASE gained since is not one this branch deleted.
fork=$(git merge-base "$base" HEAD)
while IFS=$'\t' read -r status path _; do
  [[ $status == A ]] || bad+=("$path: changed since $base ($status)")
done < <(git diff --name-status "$fork" -- "$dir")

newest=$(git ls-tree --name-only "$base" -- "$dir/" | sed -n 's|.*/\([0-9][0-9]*\)_.*|\1|p' | sort -n | tail -1)
for path in "$dir"/*.sql; do
  git cat-file -e "$base:$path" 2>/dev/null && continue
  name=${path##*/}
  if ! [[ $name =~ ^([0-9]+)_[a-z0-9_]+\.sql$ ]]; then
    bad+=("$path: new, but not named NNNNN_<what>.sql")
  elif ((10#${BASH_REMATCH[1]} <= 10#${newest:-0})); then
    bad+=("$path: new, but not after $base's newest, $newest")
  fi
done

if ((${#bad[@]})); then
  printf '%s\n' "${bad[@]}"
  cat <<MESSAGE
A migration on $base may already have run against a database, the deployment's or a laptop's, and goose
never runs one twice: a change to it would reach no database that ran it. Undo the change and put it in a
new migration numbered after the newest, named like the others (NNNNN_<what>.sql).
MESSAGE
  exit 1
fi
