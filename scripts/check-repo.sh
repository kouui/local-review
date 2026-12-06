#!/usr/bin/env bash
# Repository hygiene, run by CI and `make test`:
#   - local-review is Go only: no .py file is tracked, and nothing refers to the Python
#     interpreter by name (`git grep` for it finds nothing);
#   - docs/ holds nothing stale: each file in it is named by a tracked file outside docs/ (the
#     README, a test or a script), web/dist aside;
#   - the README is short, and scripts/smoke.sh runs every local-review command it shows.
set -euo pipefail
cd "$(dirname "$0")/.."

fail=0
py="$(git ls-files -- '*.py')"
if [ -n "$py" ]; then
  echo "check-repo: Python files are tracked:" >&2; echo "$py" >&2; fail=1
fi
# The pattern is spelt so that this script doesn't match it.
if git grep -n 'pytho[n]3' -- . ; then
  echo "check-repo: the lines above refer to the Python interpreter" >&2; fail=1
fi

while IFS= read -r f; do
  if ! git grep -qF -e "$f" -- . ':!docs/' ':!web/dist/'; then
    echo "check-repo: $f is not referenced outside docs/ (by the README, a test or a script)" >&2; fail=1
  fi
done < <(git ls-files -- docs/)

# The README stays short: at most half the length of the README it replaced (211 lines,
# 22197 bytes).
lines=$(wc -l < README.md) bytes=$(wc -c < README.md)
if [ "$lines" -gt 105 ] || [ "$bytes" -gt 11098 ]; then
  echo "check-repo: README.md has $lines lines, $bytes bytes; keep it to 105 lines and 11098 bytes" >&2; fail=1
fi
# Each local-review command the README shows is run by scripts/smoke.sh, with each long option
# the README gives it (in its comment too).
while IFS= read -r use; do
  cmd="$(printf '%s' "$use" | cut -d' ' -f2)"
  runs="$(grep -E "local-review\"? $cmd( |\)|\$)" scripts/smoke.sh || true)"
  [ -n "$runs" ] || { echo "check-repo: scripts/smoke.sh never runs \`local-review $cmd\` (README: $use)" >&2; fail=1; continue; }
  for flag in $(printf '%s' "$use" | grep -oE -- '--[a-z-]+' || true); do
    printf '%s' "$runs" | grep -qF -- "$flag" ||
      { echo "check-repo: scripts/smoke.sh never runs \`local-review $cmd $flag\` (README: $use)" >&2; fail=1; }
  done
done < <(grep -oE 'local-review [a-z]+[^`]*' README.md)

[ "$fail" = 0 ] && echo "check-repo: OK"
exit "$fail"
