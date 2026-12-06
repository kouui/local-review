#!/usr/bin/env bash
# Repository hygiene, run by CI and `make test`:
#   - local-review is Go only: no .py file is tracked, and nothing refers to the Python
#     interpreter by name (`git grep` for it finds nothing);
#   - docs/ holds nothing stale: each file in it is named by a tracked file outside docs/ (the
#     README, a test or a script), web/dist aside;
#   - the README is short, and README_cn.md (the same for Chinese readers) is as short and has
#     the same links (scripts/smoke.sh checks that it runs every command either shows);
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
for readme in README.md README_cn.md; do
  lines=$(wc -l < "$readme") bytes=$(wc -c < "$readme")
  if [ "$lines" -gt 107 ] || [ "$bytes" -gt 11098 ]; then
    echo "check-repo: $readme has $lines lines, $bytes bytes; keep it to 107 lines and 11098 bytes" >&2; fail=1
  fi
done
# README_cn.md is README.md for Chinese readers: it links to the same images, docs and pages
# (the language switchers aside).
links() { grep -oE '\]\([^)]+\)' "$1" | grep -vE '^\]\(README(_cn)?\.md\)$' | sort -u; }
if ! diff <(links README.md) <(links README_cn.md) >&2; then
  echo "check-repo: README.md (<) and README_cn.md (>) link to different targets" >&2; fail=1
fi

# Each process scripts/smoke.sh starts in the background is recorded in pids on the next line,
# so that its cleanup stops it on every way out (a failed step exits through set -e).
if ! awk 'bg { if ($0 != "pids+=($!)") { print FILENAME ":" bg ": " start; bad = 1 }; bg = 0 }
          /[^&]&$/ { bg = FNR; start = $0 } END { exit bad }' scripts/smoke.sh; then
  echo "check-repo: the lines above start a background process that cleanup does not stop (add pids+=(\$!) after it)" >&2; fail=1
fi

[ "$fail" = 0 ] && echo "check-repo: OK"
exit "$fail"
