#!/usr/bin/env bash
# Repository hygiene, run by CI and `make test`:
#   - local-review is Go only: no .py file is tracked, and nothing refers to the Python
#     interpreter by name (`git grep` for it finds nothing);
#   - docs/ holds nothing stale: each file in it is named by a tracked file outside docs/ (the
#     README, a test or a script), web/dist aside;
#   - the README is short (scripts/smoke.sh checks that it runs every command the README shows);
#   - scripts/smoke.sh records each process it starts in the background for its cleanup to stop.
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
# 22197 bytes), plus two lines for the language switcher under the title.
lines=$(wc -l < README.md) bytes=$(wc -c < README.md)
if [ "$lines" -gt 107 ] || [ "$bytes" -gt 11098 ]; then
  echo "check-repo: README.md has $lines lines, $bytes bytes; keep it to 107 lines and 11098 bytes" >&2; fail=1
fi

# Each process scripts/smoke.sh starts in the background is recorded in pids on the next line,
# so that its cleanup stops it on every way out (a failed step exits through set -e).
if ! awk 'bg { if ($0 != "pids+=($!)") { print FILENAME ":" bg ": " start; bad = 1 }; bg = 0 }
          /[^&]&$/ { bg = FNR; start = $0 } END { exit bad }' scripts/smoke.sh; then
  echo "check-repo: the lines above start a background process that cleanup does not stop (add pids+=(\$!) after it)" >&2; fail=1
fi

[ "$fail" = 0 ] && echo "check-repo: OK"
exit "$fail"
