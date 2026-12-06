#!/usr/bin/env bash
# Smoke test for the release shape: build the binary, copy it to a directory with nothing else
# in it, and run it in a fresh git repository with a PATH that has no node, then fetch the UI,
# its assets and /api/meta from
# http://127.0.0.1:${SMOKE_PORT:-7400} (the default port when SMOKE_PORT is unset).
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/local-review-smoke.XXXXXX")"
pid=""
cleanup() {
  [ -n "$pid" ] && kill -INT "$pid" 2>/dev/null && wait "$pid" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT

(cd "$root" && go build -o "$work/build/local-review" ./cmd/local-review)
mkdir -p "$work/bin" && cp "$work/build/local-review" "$work/bin/" && rm -rf "$work/build"

repo="$work/repo"
mkdir -p "$repo" && cd "$repo"
git init -q -b main
git config user.name smoke && git config user.email smoke@example.com
printf 'hello\n' > hello.txt && git add -A && git commit -qm base
printf 'hello, world\n' > hello.txt

port="${SMOKE_PORT:-}"
url="http://127.0.0.1:${port:-7400}"
# Only git on the PATH: the binary must not need node (or anything from web/) at run time.
mkdir -p "$work/path" && ln -s "$(command -v git)" "$work/path/git"
if PATH="$work/path" command -v node >/dev/null; then echo "smoke: node still on PATH" >&2; exit 1; fi
PATH="$work/path" LOCAL_REVIEW_HOME="$work/home" "$work/bin/local-review" serve --no-open --base main ${port:+--port "$port"} > "$work/serve.log" 2>&1 &
pid=$!
for _ in $(seq 50); do
  curl -sf --noproxy '*' "$url/api/worktrees" >/dev/null 2>&1 && break
  kill -0 "$pid" 2>/dev/null || { cat "$work/serve.log"; echo "smoke: server exited" >&2; exit 1; }
  sleep 0.2
done
cat "$work/serve.log"

# Fetch into variables first: `curl | grep -q` fails under pipefail when grep exits early.
ui="$(curl -sfL --noproxy '*' "$url/")"
case "$ui" in *'<title>local-review</title>'*) ;; *) echo "smoke: UI not served" >&2; exit 1 ;; esac
# The UI's script and styles are embedded in the binary: nothing here has Node or web/node_modules.
for asset in $(printf '%s' "$ui" | grep -o '/assets/[A-Za-z0-9._-]*' | sort -u) /assets/highlight.js-LICENSE.txt; do
  curl -sf --noproxy '*' -o /dev/null "$url$asset" || { echo "smoke: $asset not served" >&2; exit 1; }
done
printf '%s' "$ui" | grep -q '/assets/app.js' || { echo "smoke: UI does not load /assets/app.js" >&2; exit 1; }
meta="$(curl -sf --noproxy '*' "$url/api/meta")"
echo "$meta"
case "$meta" in
  *"\"root\":\"$(pwd -P)\""*) ;;
  *) echo "smoke: /api/meta does not name the repo" >&2; exit 1 ;;
esac
diff="$(curl -sf --noproxy '*' "$url/api/diff")"
case "$diff" in *'"path":"hello.txt"'*) ;; *) echo "smoke: diff missing hello.txt" >&2; exit 1 ;; esac
echo "smoke: OK"
