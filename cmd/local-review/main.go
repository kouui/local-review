// Command local-review is a local, GitHub-style diff review tool whose comments an LLM agent can
// act on.
//
// Human side: `local-review` opens a browser UI to review the branch (or uncommitted changes),
// leave line comments as drafts, and submit them as a batch. A chat panel sends messages to the
// agent straight away, optionally about a line or range of the diff.
//
// Agent side: `local-review prompt` prints the instructions to give the agent; `local-review
// watch --once` tells it when there is something to handle; `local-review list` / `local-review
// reply` read and answer submitted comments; `local-review chat` reads and answers the chat.
//
// Stacks: with a `stack.conf` (the push-stack format) at the repo root, the "stack" view reviews
// each branch of a stacked-PR series against the branch below it, like its PR will.
//
// State lives in <git-dir>/local-review/state.json, so it is per-worktree and never committed.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	localreview "github.com/kouui/local-review"
	"github.com/kouui/local-review/internal/hub"
	"github.com/kouui/local-review/internal/preview"
	"github.com/kouui/local-review/internal/review"
	"github.com/kouui/local-review/internal/server"
	"github.com/kouui/local-review/internal/watch"
)

// maxWatchInterval is the longest watch poll, in seconds.
const maxWatchInterval = 3600

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// cli carries a command's streams and context.
type cli struct {
	ctx            context.Context
	stdin          io.Reader
	stdout, stderr io.Writer
	openBrowser    func(url string)
	// ready, if set, is called with the server's address once serve is listening (for tests).
	ready func(addr string)
}

func run(ctx context.Context, argv []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return (&cli{ctx: ctx, stdin: stdin, stdout: stdout, stderr: stderr, openBrowser: openBrowser}).run(argv)
}

func (c *cli) run(argv []string) int {
	a, err := parseArgs(argv)
	var help helpRequest
	var usage *usageError
	switch {
	case errors.As(err, &help):
		printHelp(c.stdout, help.cmd)
		return 0
	case errors.As(err, &usage):
		fmt.Fprintln(c.stderr, usageLine(usage.cmd))
		name := "local-review"
		if usage.cmd != nil {
			name += " " + usage.cmd.name
		}
		fmt.Fprintf(c.stderr, "%s: error: %s\n", name, usage.msg)
		return 2
	}
	if err := c.dispatch(a); err != nil {
		if a.cmd == "status" && a.flags["hook"] {
			return 0
		}
		var exit exitCode
		if errors.As(err, &exit) {
			return int(exit)
		}
		fmt.Fprintf(c.stderr, "local-review: %v\n", err)
		return 1
	}
	return 0
}

// exitCode ends a command with a status and no message.
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit %d", int(e)) }

func port(a *args) int {
	if p := a.ints["port"]; p != 0 {
		return p
	}
	return hub.DefaultPort
}

func (c *cli) dispatch(a *args) error {
	switch a.cmd {
	case "worktrees":
		return c.worktrees(a)
	case "version":
		fmt.Fprintf(c.stdout, "local-review %s\n", versionString())
		return nil
	case "prompt":
		_, err := io.WriteString(c.stdout, review.AgentPrompt)
		return err
	}
	repo, err := review.Open(a.path)
	if err != nil {
		return err
	}
	switch a.cmd {
	case "serve":
		return c.serve(repo, a)
	case "detach":
		removed, err := hub.Detach(port(a), repo.Root())
		if err != nil {
			return err
		}
		what := "was not attached"
		if removed {
			what = "detached"
		}
		fmt.Fprintf(c.stdout, "local-review: %s %s\n", repo.Root(), what)
	case "list":
		if a.flags["archived"] {
			if _, ok := a.strs["branch"]; ok {
				return errors.New("--branch does not apply to --archived, which prints the whole archive")
			}
			return repo.ListArchived(c.stdout, a.flags["json"])
		}
		return repo.List(c.stdout, review.ListOptions{All: a.flags["all"], JSON: a.flags["json"], Branch: a.strs["branch"]})
	case "reply":
		msg, err := c.messageArg(a, false)
		if err != nil {
			return err
		}
		out, err := repo.Reply(a.pos["id"], msg, author(a), a.flags["addressed"])
		if err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, out)
	case "chat":
		return c.chat(repo, a)
	case "status":
		return repo.Status(c.stdout, a.flags["hook"])
	case "clean":
		line, err := repo.Clean(review.CleanOptions{All: a.flags["all"], Force: a.flags["force"], DryRun: a.flags["dry_run"]})
		if err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, line)
		if !a.flags["dry_run"] {
			if removed, _ := hub.Detach(port(a), repo.Root()); removed {
				fmt.Fprintln(c.stdout, "Stopped serving this worktree's review (`local-review serve` brings it back).")
			}
		}
	case "watch":
		interval := 1.0
		if v, ok := a.floats["interval"]; ok {
			interval = v
		}
		// A zero or negative interval would poll in a tight loop, and a huge one overflows
		// time.Duration into a negative; NaN fails both comparisons.
		if !(interval > 0 && interval <= maxWatchInterval) {
			return fmt.Errorf("--interval must be more than 0 and at most %d seconds", maxWatchInterval)
		}
		err := watch.Run(c.ctx, repo, c.stdout, a.flags["once"], time.Duration(interval*float64(time.Second)))
		if err == nil && c.ctx.Err() != nil {
			return exitCode(130)
		}
		return err
	}
	return nil
}

func author(a *args) string {
	if v, ok := a.strs["author"]; ok {
		return v
	}
	return review.Agent
}

// messageArg is -m's text; without -m (or with "-" where allowed) it is read from stdin.
func (c *cli) messageArg(a *args, dashReadsStdin bool) (string, error) {
	if m := a.str("message"); m != nil && !(dashReadsStdin && *m == "-") {
		return *m, nil
	}
	data, err := io.ReadAll(c.stdin)
	return string(data), err
}

func (c *cli) chat(repo *review.Repo, a *args) error {
	if a.flags["working"] {
		if err := repo.SetChatWorking(); err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, "chat: working")
		return nil
	}
	if a.str("message") != nil {
		body, err := c.messageArg(a, true)
		if err != nil {
			return err
		}
		msg, err := repo.PostAgentChat(body, author(a), a.appends["suggest"])
		if err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "%s: sent\n", msg.ID)
		return nil
	}
	last := 20
	if v, ok := a.ints["last"]; ok {
		last = v
	}
	return repo.ShowChat(c.stdout, review.ChatOptions{All: a.flags["all"], Last: last, JSON: a.flags["json"]})
}

func (c *cli) worktrees(a *args) error {
	entries, ok := hub.Probe(port(a))
	if !ok {
		fmt.Fprintln(c.stdout, "no local-review server running")
	}
	for _, e := range entries {
		fmt.Fprintf(c.stdout, "%s  %s  (base %s, %s)  %s\n", e.ID, e.Branch, e.Base, e.Mode, e.Root)
	}
	return nil
}

func (c *cli) attach(port int, spec hub.Spec, noOpen bool) error {
	path, err := hub.Attach(port, spec)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("http://127.0.0.1:%d%s", port, path)
	fmt.Fprintf(c.stdout, "local-review: %s attached to the server on :%d\n  url:  %s\n", spec.Root, port, url)
	if !noOpen {
		c.openBrowser(url)
	}
	return nil
}

func (c *cli) serve(repo *review.Repo, a *args) error {
	p := port(a)
	spec := hub.Spec{Root: repo.Root(), Base: a.str("base"), Mode: a.str("mode")}
	if s := a.str("stack"); s != nil {
		abs, err := filepath.Abs(*s)
		if err != nil {
			return err
		}
		spec.Stack = &abs
	}
	noOpen := a.flags["no_open"]
	repo.PruneOrphans(false, review.OrphanMinAge) // housekeeping only; never block opening the UI
	if _, ok := hub.Probe(p); ok {
		// A server is already up: it serves this worktree too.
		return c.attach(p, spec, noOpen)
	}
	app, err := hub.MakeApp(repo, spec)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
	if err != nil {
		if _, ok := hub.Probe(p); ok { // another local-review started in the meantime
			return c.attach(p, spec, noOpen)
		}
		return fmt.Errorf("cannot listen on 127.0.0.1:%d (%v); another program is using the port. "+
			"Stop it, or pass --port to use a different one", p, errors.Unwrap(err))
	}
	h := hub.New()
	h.Load()
	id := h.Add(app)
	if err := h.Save(); err != nil {
		fmt.Fprintf(c.stderr, "local-review: cannot remember the worktree: %v\n", err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	url := fmt.Sprintf("http://127.0.0.1:%d/w/%s/", addr.Port, id)
	where := "base: " + app.Base
	if app.Mode == "stack" {
		where = fmt.Sprintf("stack: %d branches on %s", len(app.Stack.Phases), app.Stack.Trunk)
	}
	fmt.Fprintf(c.stdout, "local-review: %s\n  %s\n  url:  %s\n  serving %d worktree(s)\n(Ctrl-C to stop)\n", repo.Root(), where, url, h.Len())
	if !noOpen {
		c.openBrowser(url)
	}
	// The HTML preview has origins of its own, other ports: one for pages with their scripts, one
	// for pages without (see package preview).
	var plns []net.Listener
	for range 2 {
		pln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			for _, l := range plns {
				l.Close()
			}
			return fmt.Errorf("cannot listen for the HTML preview: %v", err)
		}
		plns = append(plns, pln)
	}
	origin := func(l net.Listener) string { return fmt.Sprintf("http://127.0.0.1:%d", l.Addr().(*net.TCPAddr).Port) }
	ui := server.New(h, localreview.Assets)
	key := preview.NewKey()
	ui.Preview, ui.PreviewNoJS, ui.PreviewIgnored = origin(plns[0]), origin(plns[1]), preview.IgnoredRev(key)
	script, _ := fs.ReadFile(localreview.Assets, "assets/annotate.js")
	origins := []string{fmt.Sprintf("http://127.0.0.1:%d", addr.Port), fmt.Sprintf("http://localhost:%d", addr.Port)}
	if dev := os.Getenv("LOCAL_REVIEW_UI_ORIGIN"); dev != "" {
		origins = append(origins, dev) // the Vite dev server of `make dev`
	}
	servers := []*http.Server{
		{Handler: ui, ReadHeaderTimeout: 10 * time.Second},
		{Handler: &preview.Server{Hub: h, Mode: "js", Script: script, Origins: origins, IgnoredKey: key}, ReadHeaderTimeout: 10 * time.Second},
		{Handler: &preview.Server{Hub: h, Mode: "nojs", Script: script, Origins: origins, IgnoredKey: key}, ReadHeaderTimeout: 10 * time.Second},
	}
	if c.ready != nil {
		c.ready(addr.String())
	}
	done := make(chan error, len(servers))
	for i, l := range append([]net.Listener{ln}, plns...) {
		go func() { done <- servers[i].Serve(l) }()
	}
	select {
	case err := <-done:
		for _, srv := range servers {
			srv.Close()
		}
		return err
	case <-c.ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		for _, srv := range servers {
			srv.Shutdown(shutdown)
		}
		return nil
	}
}

// openBrowser opens url in the user's browser ($BROWSER, else the platform's opener), quietly.
func openBrowser(url string) {
	var cmd *exec.Cmd
	if b := os.Getenv("BROWSER"); b != "" {
		first := strings.Split(b, string(os.PathListSeparator))[0]
		if strings.Contains(first, "%s") {
			first = strings.ReplaceAll(first, "%s", url)
			cmd = exec.Command("sh", "-c", first)
		} else {
			cmd = exec.Command(first, url)
		}
	} else {
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("open", url)
		case "windows":
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		default:
			cmd = exec.Command("xdg-open", url)
		}
	}
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}
