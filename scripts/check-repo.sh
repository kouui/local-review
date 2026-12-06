#!/usr/bin/env bash
# Repository hygiene, run by CI and `make test`:
#   - local-review is Go only: no .py file is tracked, and nothing refers to the Python
#     interpreter (`git grep python3` finds nothing);
#   - docs/ holds nothing stale: each file in it is named by a tracked file outside docs/ (the
#     README, a test or a script), web/dist aside.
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

[ "$fail" = 0 ] && echo "check-repo: OK"
exit "$fail"
