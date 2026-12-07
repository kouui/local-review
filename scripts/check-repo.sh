#!/usr/bin/env bash
# Repository hygiene, run by CI and `make test`:
#   - local-review is Go only: no .py file is tracked, and nothing refers to the Python
#     interpreter by name (`git grep` for it finds nothing);
#   - docs/ holds nothing stale: each file in it is named by a tracked file outside docs/ (the
#     README, a test or a script), web/dist aside;
#   - the README is short, and README_cn.md and README_jp.md (the same for Chinese and Japanese
#     readers) are as short, have the same links and link to each other under the title
#     (scripts/smoke.sh checks that it runs every command any of them shows);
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

# The README stays short: well under the README it replaced (211 lines, 22197 bytes). The cap
# was half of that plus the language switcher (107 lines, 11098 bytes); it is 130 lines and
# 14000 bytes now, so a feature can be described without cutting another sentence. The bytes
# bind the Japanese README first (about 100 bytes a line, against about 75 in English).
readmes=(README.md README_cn.md README_jp.md)
for readme in "${readmes[@]}"; do
  lines=$(wc -l < "$readme") bytes=$(wc -c < "$readme")
  if [ "$lines" -gt 130 ] || [ "$bytes" -gt 14000 ]; then
    echo "check-repo: $readme has $lines lines, $bytes bytes; keep it to 130 lines and 14000 bytes" >&2; fail=1
  fi
done
# README_cn.md and README_jp.md are README.md for Chinese and Japanese readers: they link to
# the same images, docs and pages (the language switchers aside).
links() { grep -oE '\]\([^)]+\)' "$1" | grep -vE '^\]\(README(_cn|_jp)?\.md\)$' | sort -u; }
for readme in README_cn.md README_jp.md; do
  if ! diff <(links README.md) <(links "$readme") >&2; then
    echo "check-repo: README.md (<) and $readme (>) link to different targets" >&2; fail=1
  fi
done
# Each one's language switcher, the line under the title, names the three languages in the same
# order and links to the other two.
for readme in "${readmes[@]}"; do
  want="[中文](README_cn.md) / [English](README.md) / [日本語](README_jp.md)"
  case "$readme" in
    README.md) want="${want/\[English\](README.md)/English}" ;;
    README_cn.md) want="${want/\[中文\](README_cn.md)/中文}" ;;
    README_jp.md) want="${want/\[日本語\](README_jp.md)/日本語}" ;;
  esac
  if [ "$(sed -n 3p "$readme")" != "$want" ]; then
    echo "check-repo: line 3 of $readme should be the language switcher: $want" >&2; fail=1
  fi
done

# Each process scripts/smoke.sh starts in the background is recorded in pids on the next line,
# so that its cleanup stops it on every way out (a failed step exits through set -e).
if ! awk 'bg { if ($0 != "pids+=($!)") { print FILENAME ":" bg ": " start; bad = 1 }; bg = 0 }
          /[^&]&$/ { bg = FNR; start = $0 } END { exit bad }' scripts/smoke.sh; then
  echo "check-repo: the lines above start a background process that cleanup does not stop (add pids+=(\$!) after it)" >&2; fail=1
fi

[ "$fail" = 0 ] && echo "check-repo: OK"
exit "$fail"
