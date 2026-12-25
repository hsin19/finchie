#!/usr/bin/env bash
# Fails on a file in the repository that looks like the owner's statements or details (ADR 0006): a statement
# file, or a national ID other than the synthetic one the tests use. Checks tracked and new files alike.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
synthetic=A123456789

statements=$(git ls-files --cached --others --exclude-standard \
    | grep -iE '\.(eml|pdf|png|jpe?g|gif|webp|heic|tiff?|zip|xlsx?|csv)$' || true)
# The synthetic ID taken out of each line, not the line: one beside it is still found. Only where it is, never
# the line: the log of a public repository's CI is public too.
ids=$(git grep --untracked -nIwE '[A-Z][12][0-9]{8}' -- . ':!*.lock' ':!*lock.yaml' \
    | sed "s/$synthetic//g" | grep -wE '[A-Z][12][0-9]{8}' | cut -d: -f1,2 || true)

if [[ -n $statements || -n $ids ]]; then
    [[ -z $statements ]] || echo "$statements"
    [[ -z $ids ]] || echo "$ids"
    cat <<MESSAGE
These look like the owner's statements or details. Real statements and the details their passwords are built
from stay in .local/ (ADR 0006), which git ignores; this repository is public. A test builds its statement
from synthetic rows (see apps/parser/tests/pdfs.py and fakes.py), with $synthetic as the national ID.
MESSAGE
    exit 1
fi
