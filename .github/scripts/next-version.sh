#!/usr/bin/env bash
# The version the next release of <ref> takes, or nothing when it needs none (nightly.yml).
#
# A release is needed when what the images are built from changed since the last release tag reachable
# from <ref>: the backend with the web app inside it, and the parser (each one's Dockerfile COPY lines).
# Tests, docs, CI, the CLI, and the mailbox ship in neither image. The step is minor when a commit among
# those changes is a feat, else patch. A major is tagged by hand: a breaking change among them (`!:` or a
# BREAKING CHANGE footer) fails, so the night fails, and keeps failing, until someone tags it.
#
#   next-version.sh [<ref>]   <ref> defaults to HEAD
set -euo pipefail

ref=${1:-HEAD}
cd "$(git rev-parse --show-toplevel)"

# Pre-releases (v2.1.0-rc.1) are not what the next release steps on from.
last=$(git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*' --exclude '*-*' "$ref")
shipped=(
    apps/backend apps/web
    apps/parser/src apps/parser/pyproject.toml apps/parser/uv.lock apps/parser/Dockerfile
    ':(glob,exclude)**/*_test.go' ':(glob,exclude)**/*.test.ts' ':(glob,exclude)**/*.md'
)
git diff --quiet "$last" "$ref" -- "${shipped[@]}" && exit 0

IFS=. read -r major minor patch <<<"${last#v}"
changes() { git log --no-merges "$@" "$last..$ref" -- "${shipped[@]}"; }

breaking=$({
    changes --format='%h %s' | grep -E '^[0-9a-f]+ [a-z]+(\([a-z-]+\))?!:' || true
    changes --format='%h %s' -E --grep='^BREAKING[ -]CHANGE: '
} | sort -u | paste -sd ',' - | sed 's/,/, /g')
if [ -n "$breaking" ]; then
    echo "::error::Breaking since $last: $breaking. A major is tagged by hand: git tag v$((major + 1)).0.0 <commit> && git push origin v$((major + 1)).0.0" >&2
    exit 1
fi

# Kept before matching: under pipefail, `git log | grep -q` fails when grep stops at its first match.
subjects=$(changes --format=%s)
if grep -qE '^feat(\([a-z-]+\))?:' <<<"$subjects"; then
    echo "$major.$((minor + 1)).0"
else
    echo "$major.$minor.$((patch + 1))"
fi
