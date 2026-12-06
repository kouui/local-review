#!/usr/bin/env python3
"""Runs one sequence of HTTP requests and CLI commands against the Python and the Go version,
each on its own copy of the example repo, and diffs the normalized results.

Usage (scripts/parity.sh sets this up): parity.py --repo-root DIR --work DIR --go BINARY

Ids, timestamps, state versions, ports and temp paths differ between the two runs and are
normalized; everything else must match exactly: JSON (compared with sorted keys) and CLI output
(compared byte for byte). A handful of requests are left out on purpose because the Go version
fixes a Python bug there; see INTENTIONAL_DIFFERENCES.
"""
import argparse
import difflib
import hashlib
import http.client
import json
import os
import re
import shutil
import signal
import socket
import subprocess
import sys
import time

INTENTIONAL_DIFFERENCES = """\
Not compared, because the Go version deliberately differs (see the commit message):
- a busy port: Python silently picks a random port, Go exits with an error
- submit with nothing to submit: Python leaves refs/local-review/{tmp,<id>} behind, Go leaves none
  (the error response itself is compared; the refs are compared only before it)
- clean with an unreadable archive.json: Python overwrites it, Go refuses
- /api/attach or /api/detach without "root", or with a missing directory: Python drops the
  connection, Go answers 400
- option-like revisions (old_rev, new_tree, rev, base starting with "-"): Python passes them to
  git, Go rejects them as unknown
- comment/chat file paths outside the worktree (../..): Python reads them, Go refuses
- key order inside objects (JSON is compared parsed; `list --json`/`chat --json` are checked to be
  indented the same way)
- methods other than GET and POST: both answer 501, Python with an HTML error page
- /api/tree, /api/file, /api/revs and /api/diff?mode=compare: new in the Go version, which the
  web/ UI needs for snapshot and compare views; the Python version doesn't have them
(Both serve the same built UI, web/dist, so the page and its /assets/ files are compared.)
"""

TS = re.compile(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?\+00:00")
ID = re.compile(r"^[cmr][0-9a-f]{6}$")
HHMM = re.compile(r"(## \w+ · <ID[^>]*>) · \d\d:\d\d")
FIXED_DATE = "2026-01-01T00:00:00+00:00"
FILE = "src/main/kotlin/tips/TipCalculator.kt"


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class Side:
    def __init__(self, name, cmd, work, base_repo):
        self.name, self.cmd = name, cmd
        self.dir = os.path.realpath(os.path.join(work, name))
        os.makedirs(self.dir)
        self.repo = os.path.join(self.dir, "tipcalc")
        self.wt = os.path.join(self.dir, "tipcalc-wt")
        shutil.copytree(base_repo, self.repo, symlinks=True)
        self.home = os.path.join(self.dir, "home")
        self.port = free_port()
        self.env = dict(os.environ, LOCAL_REVIEW_HOME=self.home, TZ="UTC", no_proxy="*", NO_PROXY="*",
                        GIT_COMMITTER_DATE=FIXED_DATE, GIT_AUTHOR_DATE=FIXED_DATE)
        for k in ("http_proxy", "HTTP_PROXY", "https_proxy", "HTTPS_PROXY"):
            self.env.pop(k, None)
        self.ids = {}  # real id or snapshot sha -> placeholder
        self.vars = {}
        self.server = None
        git(self.repo, "worktree", "add", "-q", self.wt, "main")

    # ------------------------------------------------------------------ normalization

    def register(self, value, kind):
        if value not in self.ids:
            n = sum(1 for p in self.ids.values() if p.startswith(f"<{kind}")) + 1
            self.ids[value] = f"<{kind}{n}>"
        return self.ids[value]

    def scan(self, obj, key=None):
        """Registers ids and snapshot shas found in a JSON response, in order of appearance."""
        if isinstance(obj, dict):
            for k, v in obj.items():
                self.scan(v, k)
        elif isinstance(obj, list):
            for v in obj:
                self.scan(v, key)
        elif isinstance(obj, str):
            if key in ("id", "review_id") and ID.match(obj):
                self.register(obj, "ID")
            elif key == "snapshot":
                self.register(obj, "SNAP")

    def norm_text(self, s):
        s = s.replace(self.dir, "<DIR>")
        s = s.replace(f":{self.port}", ":<PORT>")
        s = TS.sub("<TS>", s)
        for real, placeholder in sorted(self.ids.items(), key=lambda kv: -len(kv[0])):
            s = s.replace(real, placeholder)
        return HHMM.sub(r"\1 · <HH:MM>", s)

    def norm_json(self, obj, key=None):
        if isinstance(obj, dict):
            return {k: self.norm_json(v, k) for k, v in obj.items()}
        if isinstance(obj, list):
            return [self.norm_json(v, key) for v in obj]
        if key == "v" and isinstance(obj, int):
            return "<V>"
        if isinstance(obj, str):
            return self.norm_text(obj)
        return obj

    # ------------------------------------------------------------------ actions

    def http(self, method, path, body=None, headers=None, host=None):
        conn = http.client.HTTPConnection("127.0.0.1", self.port, timeout=30)
        hdrs = {"Host": host or f"127.0.0.1:{self.port}"}
        if method == "POST":
            hdrs["X-Local-Review"] = "1"
            hdrs["Content-Type"] = "application/json"
        hdrs.update(headers or {})
        data = body if isinstance(body, (bytes, type(None))) else json.dumps(body).encode()
        conn.request(method, path, body=data, headers=hdrs)
        r = conn.getresponse()
        raw = r.read()
        conn.close()
        ctype = r.getheader("Content-Type") or ""
        out = {"status": r.status, "content_type": ctype}
        if r.getheader("Location"):
            out["location"] = r.getheader("Location")
        if ctype == "application/json":
            out["json"] = json.loads(raw)
            self.scan(out["json"])
        elif ctype.startswith("text/html") or ctype.startswith("text/javascript") or ctype.startswith("text/css"):
            out["sha256"] = hashlib.sha256(raw).hexdigest()
        else:
            out["body"] = raw.decode("utf-8", "replace")
        return out

    def cli(self, *args, stdin=None, cwd=None):
        p = subprocess.run(self.cmd + ["-C", cwd or self.repo, *args], input=(stdin or "").encode(),
                           capture_output=True, env=self.env, timeout=60)
        out = p.stdout.decode()
        for m in re.finditer(r"^(m[0-9a-f]{6}): sent$", out, re.M):
            self.register(m.group(1), "ID")
        result = {"exit": p.returncode, "stdout": out, "stderr": p.stderr.decode()}
        if "--json" in args and p.returncode == 0:
            # Same JSON, but Python's key order depends on how each object was built: compare parsed.
            result["stdout"] = json.loads(out)
            result["stdout_indented_like_python"] = out.startswith("[\n  {") or out == "[]\n"
        return result

    def start_server(self):
        self.server = subprocess.Popen(
            self.cmd + ["-C", self.repo, "serve", "--no-open", "--base", "main", "--port", str(self.port)],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=self.env)
        banner = []
        while True:
            line = self.server.stdout.readline().decode()
            if not line:
                raise SystemExit(f"{self.name} server exited: {self.server.stderr.read().decode()}")
            banner.append(line)
            if line.startswith("(Ctrl-C"):
                return {"stdout": "".join(banner)}

    def stop_server(self):
        if self.server and self.server.poll() is None:
            self.server.send_signal(signal.SIGINT)
            try:
                self.server.wait(timeout=10)
            except subprocess.TimeoutExpired:
                self.server.kill()

    def watch_once(self, act):
        """Runs `watch --once`, then act() once the watcher's heartbeat is up; returns both results."""
        beat = os.path.join(self.repo, ".git", "local-review", "watch.heartbeat")
        p = subprocess.Popen(self.cmd + ["-C", self.repo, "watch", "--once", "--interval", "0.2"],
                             stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=self.env)
        deadline = time.time() + 10
        while not os.path.exists(beat) and time.time() < deadline:
            time.sleep(0.05)
        time.sleep(0.3)
        acted = act()
        try:
            out, err = p.communicate(timeout=10)
        except subprocess.TimeoutExpired:
            p.kill()
            out, err = p.communicate()
        return {"act": acted, "watch": {"exit": p.returncode, "stdout": out.decode(), "stderr": err.decode()},
                "heartbeat_left": os.path.exists(beat)}

    def file_json(self, path):
        try:
            with open(path) as f:
                data = json.load(f)
        except FileNotFoundError:
            return None
        self.scan(data)
        return data

    def refs(self):
        out = git(self.repo, "for-each-ref", "--format=%(refname)", "refs/local-review/")
        refs = out.split()
        for r in refs:
            rid = r.rsplit("/", 1)[-1]
            if ID.match(rid):
                self.register(rid, "ID")
        return refs


def git(cwd, *args):
    return subprocess.run(["git", *args], cwd=cwd, check=True, capture_output=True, text=True).stdout


def edit(path, fn):
    with open(path) as f:
        text = f.read()
    with open(path, "w") as f:
        f.write(fn(text))


class Run:
    def __init__(self, sides):
        self.sides = sides
        self.transcripts = {s.name: [] for s in sides}

    def step(self, title, fn):
        """Runs fn(side) on every side in turn and records the normalized result."""
        for s in self.sides:
            result = fn(s)
            text = json.dumps(s.norm_json(result), indent=1, sort_keys=True, ensure_ascii=False)
            self.transcripts[s.name].append(f"### {title}\n{text}\n")


def sequence(run, base_sha):
    st = run.step

    st("serve banner", lambda s: s.start_server())
    for s in run.sides:
        s.vars["commits"] = s.http("GET", "/api/commits")["json"]["commits"]

    # ---------------------------------------------------------------- read-only routes
    st("worktrees", lambda s: s.http("GET", "/api/worktrees"))
    st("root redirect", lambda s: s.http("GET", "/"))
    for path in ["/w/tipcalc/", "/w/tipcalc", "/assets/app.js", "/assets/index.css", "/assets/nope.js", "/assets/",
                 "/assets", "/w/tipcalc/assets/app.js", "/vendor/highlight.min.js",
                 "/api/meta", "/w/tipcalc/api/meta", "/api/nope", "/w/nope/api/meta", "/w/tipcalc/api/worktrees",
                 "/api/version", "/api/comments", "/api/commits", "/api/commits?base=main", "/api/commits?base=bogus"]:
        st(f"GET {path}", lambda s, p=path: s.http("GET", p))
    st("evil host", lambda s: s.http("GET", "/api/meta", host="evil.example"))
    st("evil host POST", lambda s: s.http("POST", "/api/comments", {"body": "x"}, host="evil.example:80"))
    st("POST without header", lambda s: s.http("POST", "/api/submit", b"{}", headers={"X-Local-Review": "0"}))

    # ---------------------------------------------------------------- diffs
    queries = ["", "mode=branch", "mode=working", "mode=since", "mode=stack", "mode=stack&branch=feature/split-bill",
               "mode=stack&branch=nope", "mode=commit", "mode=commit&rev=nope", "mode=commit&rev=HEAD",
               f"mode=commit&rev={base_sha}", "mode=bogus", "mode=branch&ws=1", "mode=working&ws=1",
               "mode=branch&context=0", "mode=branch&context=100000", "mode=branch&context=-5", "mode=branch&context=abc",
               "mode=branch&context=%201%20", "mode=branch&context=1_0", "mode=branch&context=", "mode=&base=",
               "mode=branch&base=bogus", "mode=branch&base=HEAD~1", f"mode=branch&path={FILE}",
               f"mode=branch&path={FILE}&old_path={FILE}", "mode=branch&path=notes/Read%20Me.md",
               "mode=branch&path=x&old_rev=nope&new_tree=nope", "mode=stack&branch=feature/split-bill&ws=1&context=1"]
    for q in queries:
        st(f"diff ?{q}", lambda s, q=q: s.http("GET", "/api/diff?" + q))
    for i in range(2):
        st(f"diff commit #{i}", lambda s, i=i: s.http("GET", "/api/diff?mode=commit&rev=" + s.vars["commits"][i]["sha"])
           if i < len(s.vars["commits"]) else "no such commit")

    def refetch(s, ws):
        view = s.http("GET", "/api/diff?mode=working")["json"]
        return s.http("GET", f"/api/diff?mode=working&path={FILE}&old_rev={view['old_rev']}&new_tree={view['new_tree']}" + ("&ws=1" if ws else ""))
    st("refetch one file against the view's trees", lambda s: refetch(s, False))
    st("refetch one file against the view's trees, ws", lambda s: refetch(s, True))

    # ---------------------------------------------------------------- comments
    def old_rev(s):
        return s.http("GET", "/api/diff?mode=branch")["json"]["old_rev"]

    def add(name, data):
        def fn(s):
            body = {k: (v(s) if callable(v) else v) for k, v in data.items()}
            r = s.http("POST", "/api/comments", body)
            if name and r["status"] == 200:
                s.vars[name] = r["json"]["id"]
            return r
        st(f"add comment {name or data}", fn)

    add("c1", {"file": FILE, "side": "new", "line": 10, "body": "Why 100?"})
    add("c2", {"file": FILE, "side": "new", "start_line": 17, "line": 19, "body": "Split this up — é"})
    add("c3", {"file": FILE, "side": "old", "line": 6, "old_rev": old_rev, "body": "Keep the old doc?"})
    add("c4", {"body": "  General thoughts  "})
    add("c5", {"file": "src/main/kotlin/tips/Split.kt", "side": "new", "line": 9, "branch": "feature/split-bill", "body": "on the branch"})
    add("c6", {"file": "notes/Read Me.md", "side": "new", "line": 1, "body": "untracked file"})
    add("c7", {"file": FILE, "side": "new", "line": "7", "start_line": 0, "body": "string line number"})
    add("c8", {"file": FILE, "side": "new", "line": 26, "body": "to delete"})
    for bad in [{"body": " "}, {"file": FILE, "side": "new", "line": 999, "body": "x"},
                {"file": FILE, "side": "new", "start_line": 9, "line": 5, "body": "x"},
                {"file": FILE, "side": "sideways", "line": 1, "body": "x"}, {"file": FILE, "side": "old", "line": 1, "body": "x"},
                {"file": FILE, "side": "new", "line": "abc", "body": "x"}, {"file": FILE, "side": "new", "body": "x"},
                {"file": FILE, "side": "new", "line": 1.9, "body": "float line"}]:
        add(None, bad)
    st("GET comments (drafts)", lambda s: s.http("GET", "/api/comments"))

    def act(name, action, body, cid=None):
        st(f"{action} {name} {body}", lambda s: s.http("POST", f"/api/comments/{cid or s.vars[name]}/{action}", body))

    act("c4", "edit", {"body": " Edited general thoughts "})
    act("c4", "edit", {"body": ""})
    act("c8", "delete", {})
    act("c8", "delete", {})
    act("c1", "reply", {"body": "too early"})
    act("c1", "status", {"status": "resolved"})
    act("unknown", "edit", {"body": "x"}, cid="zzzzzz")
    act("ambiguous", "edit", {"body": "x"}, cid="c")
    st("unknown action", lambda s: s.http("POST", f"/api/comments/{s.vars['c1']}/bogus", {}))
    st("POST /api/nope", lambda s: s.http("POST", "/api/nope", {}))

    # ---------------------------------------------------------------- chat
    def chat(name, data):
        def fn(s):
            r = s.http("POST", "/api/chat", data)
            if name and r["status"] == 200:
                s.vars[name] = r["json"]["id"]
            return r
        st(f"chat {data}", fn)

    chat("m1", {"body": "General question"})
    chat("m2", {"body": "Why **42**?", "ref": {"file": FILE, "side": "new", "start_line": 9, "line": 11}, "branch": "feature/split-bill"})
    chat(None, {"body": "  "})
    chat(None, {"body": "x", "ref": {"file": FILE, "side": "new", "line": 999}})

    # ---------------------------------------------------------------- submit, with a watcher
    def submit_watched(s):
        version = s.http("GET", "/api/version")  # the watcher's heartbeat is up
        return {"version_while_watching": version["json"]["watching"],
                **s.watch_once(lambda: s.http("POST", "/api/submit", {"summary": "  Looks close.  "}))}
    st("watch --once + submit", submit_watched)
    st("snapshot refs after submit", lambda s: s.refs())
    st("submit with nothing to submit", lambda s: s.http("POST", "/api/submit", {}))
    st("GET comments (submitted)", lambda s: s.http("GET", "/api/comments"))
    st("GET meta (has review)", lambda s: s.http("GET", "/api/meta"))
    st("diff since", lambda s: s.http("GET", "/api/diff?mode=since"))
    act("c4", "edit", {"body": "x"})
    act("c4", "delete", {})

    st("watch --once + reviewer reply", lambda s: s.watch_once(
        lambda: s.http("POST", f"/api/comments/{s.vars['c1']}/reply", {"body": " Please explain "})))
    act("c1", "reply", {"body": ""})
    act("c2", "status", {"status": "resolved"})
    act("c2", "status", {"status": "open"})
    act("c2", "status", {"status": "bogus"})
    act("c6", "status", {"status": "resolved"})
    st("watch --once + chat", lambda s: s.watch_once(lambda: s.http("POST", "/api/chat", {"body": "Are you there?"})))
    st("GET comments (chat working)", lambda s: s.http("GET", "/api/comments"))
    st("version", lambda s: s.http("GET", "/api/version"))

    # ---------------------------------------------------------------- agent CLI
    cli = lambda title, *args, stdin=None: st(title, lambda s: s.cli(*args, stdin=stdin))
    cli("status", "status")
    cli("status --hook", "status", "--hook")
    cli("list", "list")
    cli("list --all", "list", "--all")
    cli("list --json", "list", "--json")
    cli("list --branch", "list", "--branch", "feature/split-bill")
    cli("list --branch nope", "list", "--branch", "nope")
    cli("chat", "chat")
    cli("chat --all", "chat", "--all")
    cli("chat --last 1", "chat", "--last", "1")
    cli("chat --last 0", "chat", "--last", "0")
    cli("chat --json", "chat", "--json")
    cli("chat --working", "chat", "--working")
    cli("chat -m --suggest", "chat", "-m", "It's the answer.", "--suggest", "Rename it", "--suggest", " ")
    cli("chat -m - (stdin)", "chat", "-m", "-", stdin="| a | b |\n|---|---|\n| 1 | 2 |\n")
    cli("chat -m empty", "chat", "-m", "  ")
    st("reply --addressed", lambda s: s.cli("reply", s.vars["c1"], "--addressed", "-m", "Done."))
    st("reply by prefix", lambda s: s.cli("reply", s.vars["c3"][:5], "-m", "It moved."))
    st("reply from stdin", lambda s: s.cli("reply", s.vars["c4"], stdin="multi\nline\n"))
    st("reply to resolved", lambda s: s.cli("reply", s.vars["c6"], "--addressed", "-m", "noted"))
    cli("reply unknown", "reply", "zzzz", "-m", "x")
    cli("reply ambiguous", "reply", "c", "-m", "x")
    st("reply empty", lambda s: s.cli("reply", s.vars["c1"], "-m", " "))
    add("draft", {"body": "unsubmitted"})
    st("reply to draft", lambda s: s.cli("reply", s.vars["draft"], "-m", "x"))
    cli("list after replies", "list", "--all")
    cli("status after replies", "status")
    cli("chat after answers", "chat", "--all")

    # ---------------------------------------------------------------- the code moves
    def shift(s):
        edit(os.path.join(s.repo, FILE), lambda t: "// header\n\n" + t)
        return "ok"
    st("shift the file down two lines", shift)
    cli("list (moved)", "list", "--all")
    st("comments (moved)", lambda s: s.http("GET", "/api/comments"))
    cli("chat (moved)", "chat", "--all")
    st("diff since (moved)", lambda s: s.http("GET", "/api/diff?mode=since"))

    def rewrite(s):
        edit(os.path.join(s.repo, FILE), lambda t: t.replace("percent in 0..100", "percent in 0..MAX").replace(
            "val cents = total", "val totalCents = total"))
        return "ok"
    st("rewrite commented lines", rewrite)
    cli("list (outdated)", "list", "--all")
    cli("list --json (outdated)", "list", "--all", "--json")
    cli("chat --json (outdated)", "chat", "--all", "--json")

    # ---------------------------------------------------------------- several worktrees
    st("attach", lambda s: s.http("POST", "/api/attach", {"root": s.wt, "base": "main"}))
    st("attach bad base", lambda s: s.http("POST", "/api/attach", {"root": s.wt, "base": "no-such-ref"}))
    st("attach stack mode without stack.conf", lambda s: s.http("POST", "/api/attach", {"root": s.wt, "mode": "stack"}))
    st("worktrees (2)", lambda s: s.http("GET", "/api/worktrees"))
    st("wt meta", lambda s: s.http("GET", "/w/tipcalc-wt/api/meta"))
    st("wt diff", lambda s: s.http("GET", "/w/tipcalc-wt/api/diff"))
    st("wt comment", lambda s: s.http("POST", "/w/tipcalc-wt/api/comments", {"body": "in the worktree"}))
    st("wt comments", lambda s: s.http("GET", "/w/tipcalc-wt/api/comments"))
    st("hub file", lambda s: s.file_json(os.path.join(s.home, "worktrees.json")))
    st("CLI worktrees", lambda s: s.cli("worktrees", "--port", str(s.port)))
    st("CLI detach wt", lambda s: s.cli("detach", "--port", str(s.port), cwd=s.wt))
    st("CLI detach wt again", lambda s: s.cli("detach", "--port", str(s.port), cwd=s.wt))
    st("CLI serve attaches", lambda s: s.cli("serve", "--no-open", "--base", "main", "--port", str(s.port), cwd=s.wt))
    st("CLI worktrees after attach", lambda s: s.cli("worktrees", "--port", str(s.port)))
    st("detach unknown root", lambda s: s.http("POST", "/api/detach", {"root": "/no/such/root"}))
    st("CLI worktrees, no server", lambda s: s.cli("worktrees", "--port", str(free_port())))

    # ---------------------------------------------------------------- clean
    st("clean --dry-run", lambda s: s.cli("clean", "--dry-run", "--port", str(s.port)))
    st("clean --all without --force", lambda s: s.cli("clean", "--all", "--port", str(s.port)))
    st("clean", lambda s: s.cli("clean", "--port", str(s.port)))
    st("archive", lambda s: s.file_json(os.path.join(s.repo, ".git", "local-review", "archive.json")))
    st("worktrees after clean", lambda s: s.http("GET", "/api/worktrees"))
    st("state after clean", lambda s: s.file_json(os.path.join(s.repo, ".git", "local-review", "state.json")))
    st("refs after clean", lambda s: s.refs())
    st("clean --all --force", lambda s: s.cli("clean", "--all", "--force", "--port", str(s.port)))
    st("state after clean --all", lambda s: s.file_json(os.path.join(s.repo, ".git", "local-review", "state.json")))
    st("status after clean --all", lambda s: s.cli("status"))
    st("CLI detach wt (last)", lambda s: s.cli("detach", "--port", str(s.port), cwd=s.wt))
    st("root with no worktrees", lambda s: s.http("GET", "/"))
    st("meta with no worktrees", lambda s: s.http("GET", "/api/meta"))
    st("assets with no worktrees", lambda s: s.http("GET", "/assets/index.css"))


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--repo-root", required=True)
    p.add_argument("--work", required=True)
    p.add_argument("--go", required=True)
    p.add_argument("--base-repo", required=True)
    args = p.parse_args()

    base_sha = git(args.base_repo, "rev-parse", "main").strip()
    sides = [Side("python", [sys.executable, os.path.join(args.repo_root, "local_review.py")], args.work, args.base_repo),
             Side("go", [args.go], args.work, args.base_repo)]
    run = Run(sides)
    try:
        sequence(run, base_sha)
    finally:
        for s in sides:
            s.stop_server()
    outs = {}
    for s in sides:
        outs[s.name] = "".join(run.transcripts[s.name])
        with open(os.path.join(args.work, f"{s.name}.txt"), "w") as f:
            f.write(outs[s.name])
    diff = list(difflib.unified_diff(outs["python"].splitlines(True), outs["go"].splitlines(True), "python", "go"))
    print(INTENTIONAL_DIFFERENCES)
    steps = len(run.transcripts["go"])
    if diff:
        sys.stdout.writelines(diff)
        print(f"\nparity: FAILED ({steps} steps; KEEP=1 keeps the transcripts, python.txt and go.txt)")
        return 1
    print(f"parity: OK, {steps} steps identical after normalization")
    return 0


if __name__ == "__main__":
    sys.exit(main())
