#!/usr/bin/env bash
# Checks that the Go version answers exactly like the Python version: builds the example repo,
# serves a copy with each, sends both the same requests and CLI commands, and diffs the
# normalized results. Exits non-zero on any difference.
#
#   scripts/parity.sh            # needs go, git and python3
#   KEEP=1 scripts/parity.sh     # keep the work directory (transcripts: python.txt, go.txt)
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/local-review-parity.XXXXXX")"
[ -n "${KEEP:-}" ] || trap 'rm -rf "$work"' EXIT

go build -o "$work/local-review" "$root/cmd/local-review"

base="$work/base/tipcalc"
"$root/docs/example/make-example.sh" "$base" >/dev/null
# Uncommitted work on top of the branch: a re-indent (whitespace only), a real edit, an untracked
# file with a space in its name, and a stack.conf listing the checked-out branch.
(
  cd "$base"
  sed -i.bak 's/^        val share = cents \/ people$/          val share = cents \/ people/' src/main/kotlin/tips/TipCalculator.kt
  rm src/main/kotlin/tips/TipCalculator.kt.bak
  printf '\n// TODO: round each share separately?\n' >> src/main/kotlin/tips/Split.kt
  mkdir -p notes && printf 'Remember to update the README.\n' > "notes/Read Me.md"
  printf 'trunk = main  # the stack sits on main\nA | feature/split-bill | Split the bill\n' > stack.conf
)

python3 "$root/scripts/parity.py" --repo-root "$root" --work "$work" --go "$work/local-review" --base-repo "$base"
