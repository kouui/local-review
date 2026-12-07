#!/usr/bin/env bash
# End-to-end smoke test of the built binary, following the README's commands on the example
# repo: prompt → serve → comment → submit → watch → list → reply → chat → clean → list --archived → detach.
#
# The binary is built, copied to a directory with nothing else in it, and run with a PATH that
# has only git (no node: the UI is embedded). The reviewer's side (comments, submit, a chat
# message) goes through the HTTP API the UI uses; the agent's side is the CLI. The server
# listens on http://127.0.0.1:${SMOKE_PORT:-7400} (the default port when SMOKE_PORT is unset).
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/local-review-smoke.XXXXXX")"
pids=()
cleanup() {
  for p in ${pids[@]+"${pids[@]}"}; do kill -INT "$p" 2>/dev/null && wait "$p" 2>/dev/null || true; done
  rm -rf "$work"
}
trap cleanup EXIT
fail() { echo "smoke: $*" >&2; exit 1; }
step() { echo; echo "== $*"; }
# expect TEXT PATTERN WHAT: TEXT contains the fixed string PATTERN.
expect() { case "$1" in *"$2"*) ;; *) printf '%s\n' "$1" >&2; fail "$3: no \"$2\" in the output above" ;; esac; }

step "build"
(cd "$root" && go build -o "$work/build/local-review" ./cmd/local-review)
mkdir -p "$work/real" && cp "$work/build/local-review" "$work/real/" && rm -rf "$work/build"
# Every run goes through bin/local-review, which logs its arguments to runs.log (one line a run,
# each argument followed by a tab, in a single write) and execs the binary, so that signals reach
# the binary itself. The end of this script checks that log against the README.
mkdir -p "$work/bin"
cat > "$work/bin/local-review" <<EOF
#!/bin/sh
run="\$(printf '%s\t' "\$@")"
printf '%s\n' "\$run" >> '$work/runs.log'
exec '$work/real/local-review' "\$@"
EOF
chmod +x "$work/bin/local-review"
# Only git on the PATH: the binary must not need node (or anything from web/) at run time.
mkdir -p "$work/path" && ln -s "$(command -v git)" "$work/path/git"
if PATH="$work/path" command -v node >/dev/null; then fail "node still on PATH"; fi
export LOCAL_REVIEW_HOME="$work/home"
port="${SMOKE_PORT:-}"
url="http://127.0.0.1:${port:-7400}"
case "$port" in *[!0-9]*) fail "SMOKE_PORT is not a port number: $port" ;; esac
# Used unquoted, a string rather than an array: this script runs on bash 3.2 (macOS), where under
# set -u an empty array is unbound (hence also ${pids[@]+...} in cleanup).
portflag="${port:+--port $port}"
# local-review ARGS...: the copied binary, PATH reduced to git, in the current directory (in the
# background, through exec, so that the signal of cleanup reaches the binary itself).
local-review() { PATH="$work/path" "$work/bin/local-review" "$@"; }
get() { curl -sf --noproxy '*' "$url$1"; }
post() { curl -sf --noproxy '*' -H 'Content-Type: application/json' -H 'X-Local-Review: 1' -d "$2" "$url/w/tipcalc$1"; }

out="$(local-review version)"
expect "$out" "local-review " "version"
echo "$out"

step "local-review prompt"
# The instructions the README tells the reviewer to give the agent, which name the commands below.
out="$(local-review prompt)"
echo "$out"
for want in '`local-review watch --once`' 'in the background' '`local-review list`' \
  '`local-review reply <id> -m "..."`' '--addressed' '`local-review chat`' '`local-review chat -m "..."`'; do
  expect "$out" "$want" "prompt"
done

step "docs/example/make-example.sh"
"$root/docs/example/make-example.sh" "$work/tipcalc" >/dev/null
cd "$work/tipcalc"

step "local-review serve --base main"
(PATH="$work/path" exec "$work/bin/local-review" serve --no-open --base main $portflag) > "$work/serve.log" 2>&1 &
pids+=($!)
for _ in $(seq 50); do
  get /api/worktrees >/dev/null 2>&1 && break
  kill -0 "${pids[0]}" 2>/dev/null || { cat "$work/serve.log"; fail "server exited"; }
  sleep 0.2
done
cat "$work/serve.log"
# Fetch into variables first: `curl | grep -q` fails under pipefail when grep exits early.
ui="$(get /w/tipcalc/)"
expect "$ui" '<title>local-review</title>' "UI"
# The UI's script and styles are embedded in the binary: nothing here has Node or web/node_modules.
expect "$ui" '/assets/app.js' "UI script"
for asset in $(printf '%s' "$ui" | grep -o '/assets/[A-Za-z0-9._-]*' | sort -u) /assets/highlight.js-LICENSE.txt; do
  get "$asset" >/dev/null || fail "$asset not served"
done
expect "$(get /w/tipcalc/api/meta)" "\"root\":\"$(pwd -P)\"" "/api/meta"
expect "$(get /w/tipcalc/api/diff)" '"path":"src/main/kotlin/tips/Split.kt"' "/api/diff"
out="$(local-review worktrees $portflag)"
echo "$out"
expect "$out" "tipcalc  feature/split-bill" "worktrees"

step "local-review watch (in the background)"
(PATH="$work/path" exec "$work/bin/local-review" watch) > "$work/watch.log" 2>&1 &
pids+=($!)
watcher=$! watcher_at=$(( ${#pids[@]} - 1 ))
for _ in $(seq 50); do [ -f .git/local-review/watch.heartbeat ] && break; sleep 0.1; done
[ -f .git/local-review/watch.heartbeat ] || fail "watch keeps no heartbeat"
# wait_for FILE PATTERN: until FILE has PATTERN (at most 10 s).
wait_for() {
  for _ in $(seq 100); do grep -qF -- "$2" "$1" 2>/dev/null && return; sleep 0.1; done
  cat "$1" >&2; fail "no \"$2\" in $1"
}

step "comment and submit (the reviewer, in the UI)"
id() { printf '%s' "$1" | grep -o '"id":"[^"]*"' | head -1 | cut -d'"' -f4; }
line="$(id "$(post /api/comments '{"target":{"path":"src/main/kotlin/tips/TipCalculator.kt"},"selector":{"type":"lines","start_line":19,"line":22},"body":"Why do leftover cents go to the first shares?"}')")"
file="$(id "$(post /api/comments '{"target":{"path":"src/main/kotlin/tips/Split.kt"},"selector":{"type":"file"},"body":"Does this need its own file?"}')")"
[ -n "$line" ] && [ -n "$file" ] || fail "comments not added"
out="$(local-review list)"
expect "$out" "No open review comments." "list before submit (drafts are not shown)"
post /api/submit '{"summary":""}' >/dev/null
wait_for "$work/watch.log" "submitted with 2 comment(s)"
cat "$work/watch.log"

step "local-review list"
out="$(local-review list)"
echo "$out"
expect "$out" "## $line · open · src/main/kotlin/tips/TipCalculator.kt:19-22" "list"
expect "$out" "## $file · open · src/main/kotlin/tips/Split.kt (file)" "list"
expect "$(local-review list --json)" "\"id\": \"$line\"" "list --json"
out="$(local-review status)"
echo "$out"
expect "$out" "open=2" "status"
expect "$(local-review status --hook)" "2 open review comment(s)" "status --hook"

step "local-review reply"
out="$(local-review reply "$line" -m "So the shares add up to the total; documented in the KDoc." --addressed)"
echo "$out"
out="$(echo "It mirrors TipCalculator's own file layout." | local-review reply "$file")"
echo "$out"
out="$(local-review list --all)"
expect "$out" "## $line · addressed ·" "list --all after reply --addressed"
expect "$out" "## $file · replied ·" "list --all after reply"
expect "$(local-review list)" "No open review comments." "list after the replies"

step "local-review chat"
post /api/chat '{"body":"Should split() round each share, or the total?"}' >/dev/null
wait_for "$work/watch.log" "reviewer sent 1 chat message(s)"
out="$(local-review chat)"
echo "$out"
expect "$out" "(1 unanswered)" "chat"
expect "$out" "Should split() round each share, or the total?" "chat"
expect "$(local-review chat --working)" "chat: working" "chat --working"
out="$(local-review chat -m "The total: the shares then add up exactly." --suggest "Add a test" --suggest "Leave it")"
echo "$out"
expect "$out" ": sent" "chat -m"
echo "Rounding happens once, in cents." | local-review chat -m - >/dev/null
out="$(local-review chat --json)"
expect "$out" '"Leave it"' "chat --json"
expect "$out" "Rounding happens once, in cents." "chat -m - (stdin)"
expect "$(local-review chat)" "(0 unanswered)" "chat after the answer"

step "local-review watch --once"
# The agent runs watch --once in the background, handles what it reports, then starts it again.
# What the reviewer sends while no watch runs is reported as soon as the next one starts.
kill -INT "$watcher"
code=0; wait "$watcher" || code=$?
[ "$code" = 130 ] || fail "watch, interrupted, exited with $code instead of 130"
unset "pids[$watcher_at]" # reaped: cleanup must not signal its pid
[ -f .git/local-review/watch.heartbeat ] && fail "the heartbeat stayed after watch stopped"
post /api/chat '{"body":"Thanks!"}' >/dev/null
# exited WHAT: watch --once exits within 10 s, and successfully.
exited() {
  for _ in $(seq 100); do kill -0 "$once" 2>/dev/null || break; sleep 0.1; done
  kill -0 "$once" 2>/dev/null && fail "$1 did not exit"
  # It has exited: cleanup no longer needs to stop it (and must not signal its pid once reaped).
  unset "pids[$(( ${#pids[@]} - 1 ))]"
  wait "$once" || fail "$1 failed"
}
(PATH="$work/path" exec "$work/bin/local-review" watch --once) > "$work/once.log" 2>&1 &
pids+=($!)
once=$!
exited "watch --once, with a chat message already waiting,"
out="$(cat "$work/once.log")"
echo "$out"
expect "$out" "local-review: 1 unanswered chat message(s) waiting in " "watch --once"
expect "$out" ". Run \`local-review chat\`." "watch --once"
[ "$(printf '%s\n' "$out" | wc -l)" -eq 1 ] || fail "watch --once: one line expected"
# The agent answers, then starts it again: its answer doesn't wake the new watch, and what the
# reviewer sends next does.
local-review chat -m "You're welcome." >/dev/null
(PATH="$work/path" exec "$work/bin/local-review" watch --once) > "$work/again.log" 2>&1 &
pids+=($!)
once=$!
sleep 1.5
kill -0 "$once" 2>/dev/null || { cat "$work/again.log" >&2; fail "watch --once woke on the chat the agent answered"; }
post /api/chat '{"body":"One more thing: add a test."}' >/dev/null
exited "watch --once, started again, after an event"
expect "$(cat "$work/again.log")" "reviewer sent 1 chat message(s)" "watch --once, started again"
cat "$work/again.log"

step "local-review clean"
post "/api/comments/$line/status" '{"status":"resolved"}' >/dev/null
out="$(local-review clean --dry-run)"
echo "$out"
[ -f .git/local-review/state.json ] || fail "clean --dry-run changed the state"
# The chat up to the agent's last answer is archived; the reviewer's message after it waits.
expect "$out" "Would archive 5 chat message(s), keep 1 unanswered." "clean --dry-run counts the chat"
[ -f .git/local-review/archive.json ] && fail "clean --dry-run wrote the archive"
out="$(local-review clean $portflag)"
echo "$out"
expect "$out" "Stopped serving this worktree's review" "clean detaches the worktree"
[ -f .git/local-review/archive.json ] || fail "clean archived nothing"
expect "$out" "Archived 5 chat message(s), kept 1 unanswered." "clean archives the answered chat"
expect "$(cat .git/local-review/archive.json)" "$line" "clean archives the resolved thread"
expect "$(cat .git/local-review/archive.json)" '"kind": "chat"' "clean archives the answered chat"
expect "$(cat .git/local-review/archive.json)" "You're welcome." "clean archives the answered chat"
out="$(local-review chat --all)"
expect "$out" "(1 unanswered)" "clean keeps the unanswered chat"
expect "$out" "One more thing: add a test." "clean keeps the unanswered chat"
case "$out" in *"Thanks!"*) echo "$out" >&2; fail "clean kept answered chat" ;; esac
expect "$(local-review status --hook)" "1 unanswered chat message(s)" "status --hook after clean"
expect "$(local-review list --all)" "## $file · replied ·" "clean keeps unresolved threads"
out="$(local-review worktrees $portflag)"
case "$out" in *tipcalc*) echo "$out" >&2; fail "worktree still served after clean" ;; esac

step "local-review list --archived"
archive="$(cat .git/local-review/archive.json)"
out="$(local-review list --archived)"
echo "$out"
expect "$out" ": 1 thread(s), 5 chat message(s) from 1 clean(s), oldest first" "list --archived"
expect "$out" "### $line · resolved · src/main/kotlin/tips/TipCalculator.kt:19-22" "list --archived shows the resolved thread"
expect "$out" "**agent:** So the shares add up to the total; documented in the KDoc." "list --archived shows its replies"
expect "$out" "### chat · agent · " "list --archived shows the answered chat"
expect "$out" "Suggested follow-ups: Add a test | Leave it" "list --archived shows the answered chat"
case "$out" in *"One more thing: add a test."*) echo "$out" >&2; fail "list --archived shows the unanswered chat" ;; esac
# --json is archive.json as stored; neither form writes it.
[ "$(local-review list --archived --json)" = "$archive" ] || fail "list --archived --json is not archive.json as stored"
[ "$(cat .git/local-review/archive.json)" = "$archive" ] || fail "list --archived changed archive.json"
# A draft (the reviewer's comment not yet submitted) makes clean --all ask for --force.
local-review serve --no-open --base main $portflag
expect "$(get /w/tipcalc/api/archive)" "\"body\":\"You're welcome.\"" "/api/archive"
post /api/comments '{"target":{"path":"build.gradle.kts"},"selector":{"type":"file"},"body":"Still a draft"}' >/dev/null
if out="$(local-review clean --all $portflag 2>&1)"; then echo "$out" >&2; fail "clean --all discarded a draft without --force"; fi
echo "$out"
expect "$out" "pass --force" "clean --all with a draft"
expect "$out" "1 unanswered chat message(s)" "clean --all with a chat message waiting"
local-review clean --all --force $portflag
expect "$(local-review list --all)" "No open review comments." "clean --all --force discards the rest"
expect "$(local-review chat)" "The chat is empty." "clean --all --force empties the chat"
expect "$(local-review list --archived)" ": 3 thread(s), 6 chat message(s) from 2 clean(s)" "list --archived after clean --all --force"

step "local-review detach"
local-review serve --no-open --base main $portflag
expect "$(local-review worktrees $portflag)" "tipcalc" "serve attaches the worktree again"
out="$(local-review detach $portflag)"
echo "$out"
expect "$out" "detached" "detach"
out="$(local-review worktrees $portflag)"
case "$out" in *tipcalc*) echo "$out" >&2; fail "worktree still served after detach" ;; esac

# Each local-review command a README (README.md, README_cn.md or README_jp.md) shows was run
# above, with each long option the README gives it (in its comment too): checked against
# runs.log, what was run, not this script's text.
step "README coverage"
while IFS= read -r use; do
  cmd="$(printf '%s' "$use" | cut -d' ' -f2)"
  for flag in "" $(printf '%s' "$use" | grep -oE -- '--[a-z-]+' || true); do
    awk -F'\t' -v c="$cmd" -v f="$flag" '
      $1 == c { if (f == "") found = 1; for (i = 2; i < NF; i++) if ($i == f || index($i, f "=") == 1) found = 1 }
      END { exit !found }' "$work/runs.log" ||
      fail "\`local-review $cmd${flag:+ $flag}\` was never run (README: $use)"
  done
done < <(grep -ohE 'local-review [a-z]+[^`]*' "$root/README.md" "$root/README_cn.md" "$root/README_jp.md")
echo "every local-review command and long option in README.md, README_cn.md and README_jp.md was run"

echo
echo "smoke: OK"
