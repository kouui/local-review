package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kouui/local-review/internal/hub"
	"github.com/kouui/local-review/internal/testutil"
)

type result struct {
	code           int
	stdout, stderr string
}

func cmd(t *testing.T, ctx context.Context, stdin string, argv ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	c := &cli{ctx: ctx, stdin: strings.NewReader(stdin), stdout: &out, stderr: &errb, openBrowser: func(string) {
		t.Error("browser opened despite --no-open")
	}}
	code := c.run(argv)
	return result{code, out.String(), errb.String()}
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestServeRefusesAPortHeldByAnotherProgram(t *testing.T) {
	t.Setenv("LOCAL_REVIEW_HOME", t.TempDir())
	repo := testutil.Standard(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go http.Serve(ln, http.NotFoundHandler()) // something that is not local-review
	port := ln.Addr().(*net.TCPAddr).Port

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r := cmd(t, ctx, "", "-C", repo.Dir, "serve", "--no-open", "--base", "main", "--port", fmt.Sprint(port))
	if r.code == 0 {
		t.Fatalf("serve exited 0 on a busy port: %+v", r)
	}
	want := fmt.Sprintf("local-review: cannot listen on 127.0.0.1:%d (bind: address already in use); another program is using the port.", port)
	if !strings.HasPrefix(r.stderr, want) || !strings.Contains(r.stderr, "--port") {
		t.Fatalf("stderr: %q", r.stderr)
	}
	if ctx.Err() != nil {
		t.Fatal("serve did not exit")
	}
}

func TestServeAttachesToALocalReviewServerOnThePort(t *testing.T) {
	t.Setenv("LOCAL_REVIEW_HOME", t.TempDir())
	first, second := testutil.Standard(t), testutil.Standard(t)
	port := freePort(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan string, 1)
	served := make(chan result, 1)
	go func() {
		var out, errb bytes.Buffer
		c := &cli{ctx: ctx, stdout: &out, stderr: &errb, openBrowser: func(string) {}, ready: func(a string) { ready <- a }}
		code := c.run([]string{"-C", first.Dir, "serve", "--no-open", "--base", "main", "--port", fmt.Sprint(port)})
		served <- result{code, out.String(), errb.String()}
	}()
	select {
	case <-ready:
	case r := <-served:
		t.Fatalf("serve exited: %+v", r)
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not start")
	}
	r := cmd(t, context.Background(), "", "-C", second.Dir, "serve", "--no-open", "--base", "main", "--port", fmt.Sprint(port))
	if r.code != 0 {
		t.Fatalf("attach failed: %+v", r)
	}
	id := strings.Split(strings.TrimSpace(r.stdout), "/w/")[1]
	want := fmt.Sprintf("local-review: %s attached to the server on :%d\n  url:  http://127.0.0.1:%d/w/%s\n", second.Dir, port, port, id)
	if r.stdout != want {
		t.Fatalf("got %q\nwant %q", r.stdout, want)
	}
	if listing, _ := hub.Probe(port); len(listing) != 2 {
		t.Fatalf("listing: %v", listing)
	}
	r = cmd(t, context.Background(), "", "worktrees", "--port", fmt.Sprint(port))
	if strings.Count(r.stdout, "(base main, branch)") != 2 {
		t.Fatalf("worktrees: %q", r.stdout)
	}
	r = cmd(t, context.Background(), "", "-C", second.Dir, "detach", "--port", fmt.Sprint(port))
	if r.stdout != "local-review: "+second.Dir+" detached\n" {
		t.Fatalf("detach: %q", r.stdout)
	}
	cancel()
	if r := <-served; r.code != 0 || !strings.Contains(r.stdout, "  base: main\n  url:  http://127.0.0.1:") {
		t.Fatalf("serve: %+v", r)
	}
}

func TestAgentCommands(t *testing.T) {
	t.Setenv("LOCAL_REVIEW_HOME", t.TempDir())
	repo := testutil.Standard(t)
	bg := context.Background()
	run := func(stdin string, argv ...string) result {
		return cmd(t, bg, stdin, append([]string{"-C", repo.Dir}, argv...)...)
	}

	if r := run("", "status"); r.stdout != "draft=0 open=0 replied=0 addressed=0 resolved=0 chat=0\n" {
		t.Fatalf("status: %+v", r)
	}
	if r := run("", "list"); r.stdout != "No open review comments.\n" {
		t.Fatalf("list: %+v", r)
	}
	if r := run("", "chat"); r.stdout != "The chat is empty.\n" {
		t.Fatalf("chat: %+v", r)
	}
	if r := run("", "reply", "c1", "-m", "x"); r.code != 1 || r.stderr != "local-review: no comment with id c1\n" {
		t.Fatalf("reply: %+v", r)
	}
	if r := run("", "reply", "c1", "-m", "  "); r.code != 1 || r.stderr != "local-review: reply message is empty\n" {
		t.Fatalf("empty reply: %+v", r)
	}
	for _, iv := range []string{"0", "-1", "nan", "inf", "1e300", "3601"} {
		if r := run("", "watch", "--interval", iv); r.code != 1 || r.stderr != "local-review: --interval must be more than 0 and at most 3600 seconds\n" {
			t.Fatalf("watch --interval %s: %+v", iv, r)
		}
	}
	if r := run("", "chat", "--working"); r.stdout != "chat: working\n" {
		t.Fatalf("working: %+v", r)
	}
	if r := run("answer from stdin\n", "chat", "-m", "-", "--sugg", "Do X", "--suggest=Leave it"); !strings.HasSuffix(r.stdout, ": sent\n") {
		t.Fatalf("chat -m -: %+v", r)
	}
	r := run("", "chat", "--json")
	if !strings.Contains(r.stdout, `"body": "answer from stdin"`) || !strings.Contains(r.stdout, "\"suggestions\": [\n      \"Do X\",\n      \"Leave it\"\n    ]") {
		t.Fatalf("chat --json: %s", r.stdout)
	}
	if r := run("", "list", "--al"); r.code != 0 { // --all is the only list option starting so
		t.Fatalf("list --al: %+v", r)
	}
	if r := run("", "list", "--a"); r.code != 2 || !strings.Contains(r.stderr, "ambiguous option: --a could match --all, --archived") {
		t.Fatalf("list --a: %+v", r)
	}
	archive := "Nothing archived yet: `local-review clean` archives resolved threads and answered chat to "
	if r := run("", "list", "--archived"); r.code != 0 || !strings.HasPrefix(r.stdout, archive) || !strings.HasSuffix(r.stdout, "archive.json.\n") {
		t.Fatalf("list --archived: %+v", r)
	}
	if r := run("", "list", "--archived", "--json"); r.code != 0 || r.stdout != "[]\n" {
		t.Fatalf("list --archived --json: %+v", r)
	}
	if r := run("", "list", "--archived", "--branch", "s1"); r.code != 1 || !strings.Contains(r.stderr, "--branch does not apply to --archived") {
		t.Fatalf("list --archived --branch: %+v", r)
	}
	os.WriteFile(repo.Dir+"/.git/local-review/archive.json", []byte("{not json"), 0o666)
	if r := run("", "list", "--archived"); r.code != 1 || !strings.HasPrefix(r.stderr, "local-review: cannot read ") || r.stdout != "" {
		t.Fatalf("list --archived with a malformed archive: %+v", r)
	}
	os.Remove(repo.Dir + "/.git/local-review/archive.json")
	if r := run("", "chat", "--a"); r.code != 2 || !strings.Contains(r.stderr, "ambiguous option: --a could match --all, --author") {
		t.Fatalf("chat --a: %+v", r)
	}
	if r := run("", "serve", "--mode", "nope"); r.code != 2 || !strings.Contains(r.stderr, "invalid choice: 'nope'") {
		t.Fatalf("bad mode: %+v", r)
	}
	if r := run("", "reply"); r.code != 2 || !strings.Contains(r.stderr, "the following arguments are required: id") {
		t.Fatalf("reply without id: %+v", r)
	}
	if r := run("", "status", "--hook"); r.code != 0 || r.stdout != "" {
		t.Fatalf("hook: %+v", r)
	}
	if r := cmd(t, bg, "", "-C", t.TempDir(), "status", "--hook"); r.code != 0 || r.stdout != "" || r.stderr != "" {
		t.Fatalf("hook outside a repo must be silent: %+v", r)
	}
	if r := cmd(t, bg, "", "-C", t.TempDir(), "status"); r.code != 1 || !strings.HasPrefix(r.stderr, "local-review: git rev-parse --show-toplevel failed: fatal: not a git repository") {
		t.Fatalf("status outside a repo: %+v", r)
	}
	if r := run("", "clean", "--dry-run", "--port", fmt.Sprint(freePort(t))); !strings.HasPrefix(r.stdout, "Would remove 0 thread(s)") {
		t.Fatalf("clean: %+v", r)
	}
	if r := run("", "--help"); r.code != 0 || !strings.Contains(r.stdout, "usage: local-review") {
		t.Fatalf("help: %+v", r)
	}
}

func TestParseArgs(t *testing.T) {
	a, err := parseArgs([]string{"-C/x"})
	if err != nil || a.cmd != "serve" || a.path != "/x" {
		t.Fatalf("%+v %v", a, err)
	}
	a, err = parseArgs([]string{"reply", "-mhello", "c12", "--addr"})
	if err != nil || a.pos["id"] != "c12" || a.strs["message"] != "hello" || !a.flags["addressed"] {
		t.Fatalf("%+v %v", a, err)
	}
	a, err = parseArgs([]string{"watch", "--once", "--interval", "0.1"})
	if err != nil || !a.flags["once"] || a.floats["interval"] != 0.1 {
		t.Fatalf("%+v %v", a, err)
	}
	a, err = parseArgs([]string{"chat", "--last", "-3"})
	if err != nil || a.ints["last"] != -3 {
		t.Fatalf("%+v %v", a, err)
	}
	// --help takes part in abbreviation like any option, as in argparse.
	if _, err := parseArgs([]string{"status", "--h"}); err == nil || err.Error() != "ambiguous option: --h could match --help, --hook" {
		t.Fatalf("status --h: %v", err)
	}
	if _, err := parseArgs([]string{"status", "--he"}); !errors.As(err, new(helpRequest)) {
		t.Fatalf("status --he should ask for help, got %v", err)
	}
	if a, err := parseArgs([]string{"status", "--ho"}); err != nil || !a.flags["hook"] {
		t.Fatalf("status --ho: %+v %v", a, err)
	}
	for _, bad := range [][]string{{"nope"}, {"list", "extra"}, {"serve", "--port", "x"}, {"list", "--json=1"}, {"reply", "x", "-m"}} {
		if _, err := parseArgs(bad); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
}

func TestVersionNeedsNoRepository(t *testing.T) {
	r := cmd(t, context.Background(), "", "-C", t.TempDir(), "version")
	if r.code != 0 || !strings.HasPrefix(r.stdout, "local-review ") || r.stderr != "" {
		t.Fatalf("version: %+v", r)
	}
	version = "v1.2.3"
	defer func() { version = "" }()
	if r := cmd(t, context.Background(), "", "version"); r.stdout != "local-review v1.2.3\n" {
		t.Fatalf("version with a release version: %+v", r)
	}
}
