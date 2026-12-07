package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/kouui/local-review/internal/review"
)

// A small parser with argparse's rules, so every command line the Python version accepted
// still works: long options take --opt=value or --opt value and may be abbreviated to a
// unique prefix, short options take -mvalue or -m value, and options and positionals mix.

type optKind int

const (
	flagOpt optKind = iota
	strOpt
	intOpt
	floatOpt
	appendOpt
)

type opt struct {
	long, short string
	kind        optKind
	metavar     string
	choices     []string
	help        string
}

type command struct {
	name, help  string
	opts        []opt
	positionals []string
}

var commands = []command{
	{name: "serve", help: "open the review UI (default command)", opts: []opt{
		{long: "--base", kind: strOpt, metavar: "BASE", help: "base ref for branch mode (default: origin/HEAD)"},
		{long: "--mode", kind: strOpt, metavar: "{branch,commit,working,since,stack}", choices: []string{"branch", "commit", "working", "since", "stack"},
			help: "default: stack when stack.conf lists the checked-out branch, else branch"},
		{long: "--stack", kind: strOpt, metavar: "STACK", help: "stack.conf path (default: <repo>/stack.conf)"},
		{long: "--port", kind: intOpt, metavar: "PORT", help: "the server's port; worktrees join a server already on it (default 7400)"},
		{long: "--no-open", kind: flagOpt, help: "don't open a browser"},
	}},
	{name: "detach", help: "stop serving this worktree's review (its comments are kept)", opts: []opt{
		{long: "--port", kind: intOpt, metavar: "PORT"},
	}},
	{name: "worktrees", help: "list the worktrees the review server is serving", opts: []opt{
		{long: "--port", kind: intOpt, metavar: "PORT"},
	}},
	{name: "list", help: "print open review comments (for the agent)", opts: []opt{
		{long: "--all", kind: flagOpt, help: "include replied/addressed/resolved"},
		{long: "--json", kind: flagOpt},
		{long: "--branch", kind: strOpt, metavar: "BRANCH", help: "only comments left on this stack branch"},
		{long: "--archived", kind: flagOpt, help: "print the threads and chat that clean archived (read-only)"},
	}},
	{name: "reply", help: "reply to a comment as the agent", positionals: []string{"id"}, opts: []opt{
		{long: "--message", short: "-m", kind: strOpt, metavar: "MESSAGE", help: "reply text (default: read stdin)"},
		{long: "--addressed", kind: flagOpt, help: "mark as addressed (code changed)"},
		{long: "--author", kind: strOpt, metavar: "AUTHOR"},
	}},
	{name: "chat", help: "read the chat, or answer it as the agent with -m", opts: []opt{
		{long: "--message", short: "-m", kind: strOpt, metavar: "MESSAGE", help: "post this message as the agent ('-' reads stdin)"},
		{long: "--suggest", kind: appendOpt, metavar: "SUGGEST", help: "with -m: a follow-up the reviewer can send with one click (repeatable)"},
		{long: "--working", kind: flagOpt, help: "show the reviewer that you're working on an answer"},
		{long: "--all", kind: flagOpt, help: "print the whole conversation"},
		{long: "--last", kind: intOpt, metavar: "LAST", help: "print the last N messages (default 20)"},
		{long: "--json", kind: flagOpt},
		{long: "--author", kind: strOpt, metavar: "AUTHOR"},
	}},
	{name: "status", help: "print comment counts", opts: []opt{
		{long: "--hook", kind: flagOpt, help: "print a reminder only if comments are open"},
	}},
	{name: "clean", help: "archive resolved threads and answered chat, drop old snapshots (run when the work is done)", opts: []opt{
		{long: "--all", kind: flagOpt, help: "discard this worktree's whole review and chat, incl. latest snapshot"},
		{long: "--force", kind: flagOpt, help: "with --all: discard even draft/open comments and unanswered chat"},
		{long: "--dry-run", kind: flagOpt},
		{long: "--port", kind: intOpt, metavar: "PORT", help: "the server to detach this worktree from (default 7400)"},
	}},
	{name: "watch", help: "print what is waiting, then a line per new review, reply or chat message (for agents)", opts: []opt{
		{long: "--once", kind: flagOpt, help: "exit after the first report"},
		{long: "--interval", kind: floatOpt, metavar: "INTERVAL", help: "poll interval in seconds"},
	}},
	{name: "prompt", help: "print the instructions to give your agent at the start of a review"},
	{name: "version", help: "print the version of local-review"},
}

// args is a parsed command line.
type args struct {
	path    string // -C
	cmd     string
	flags   map[string]bool
	strs    map[string]string
	ints    map[string]int
	floats  map[string]float64
	appends map[string][]string
	pos     map[string]string
}

func (a *args) str(name string) *string {
	if v, ok := a.strs[name]; ok {
		return &v
	}
	return nil
}

type usageError struct {
	cmd *command
	msg string
}

func (e *usageError) Error() string { return e.msg }

type helpRequest struct{ cmd *command }

func (helpRequest) Error() string { return "help" }

func findCommand(name string) *command {
	for i := range commands {
		if commands[i].name == name {
			return &commands[i]
		}
	}
	return nil
}

func looksLikeOption(s string) bool {
	if !strings.HasPrefix(s, "-") || s == "-" {
		return false
	}
	_, err := strconv.ParseFloat(s, 64) // argparse treats negative numbers as values
	return err != nil
}

func parseArgs(argv []string) (*args, error) {
	a := &args{path: ".", flags: map[string]bool{}, strs: map[string]string{}, ints: map[string]int{},
		floats: map[string]float64{}, appends: map[string][]string{}, pos: map[string]string{}}
	i := 0
	// Global options, before the command.
	for ; i < len(argv); i++ {
		s := argv[i]
		switch {
		case s == "-h" || s == "--help" || (strings.HasPrefix(s, "--h") && strings.HasPrefix("--help", s)):
			return nil, helpRequest{}
		case s == "-C":
			if i+1 >= len(argv) || looksLikeOption(argv[i+1]) {
				return nil, &usageError{msg: "argument -C: expected one argument"}
			}
			i++
			a.path = argv[i]
			continue
		case strings.HasPrefix(s, "-C"):
			a.path = strings.TrimPrefix(strings.TrimPrefix(s, "-C"), "=")
			continue
		case looksLikeOption(s) || s == "--":
			return nil, &usageError{msg: "unrecognized arguments: " + strings.Join(argv[i:], " ")}
		}
		break
	}
	if i >= len(argv) {
		a.cmd = "serve"
		return a, nil
	}
	cmd := findCommand(argv[i])
	if cmd == nil {
		names := make([]string, len(commands))
		for k, c := range commands {
			names[k] = c.name
		}
		return nil, &usageError{msg: fmt.Sprintf("argument cmd: invalid choice: '%s' (choose from %s)", argv[i], strings.Join(names, ", "))}
	}
	a.cmd = cmd.name
	i++
	var positionals []string
	onlyPositional := false
	for ; i < len(argv); i++ {
		s := argv[i]
		if onlyPositional || !looksLikeOption(s) {
			positionals = append(positionals, s)
			continue
		}
		if s == "--" {
			onlyPositional = true
			continue
		}
		if s == "-h" || s == "--help" {
			return nil, helpRequest{cmd}
		}
		var o *opt
		var value *string
		if strings.HasPrefix(s, "--") {
			name, v, hasValue := strings.Cut(s, "=")
			if hasValue {
				value = &v
			}
			var matches []*opt
			for k := range cmd.opts {
				if cmd.opts[k].long == name {
					matches = []*opt{&cmd.opts[k]}
					break
				}
				if strings.HasPrefix(cmd.opts[k].long, name) {
					matches = append(matches, &cmd.opts[k])
				}
			}
			// argparse counts the built-in --help among the candidates: `--h` alone is help, but
			// next to --hook it is ambiguous.
			exact := len(matches) == 1 && matches[0].long == name
			if !exact && strings.HasPrefix("--help", name) {
				if len(matches) == 0 {
					return nil, helpRequest{cmd}
				}
				names := []string{"--help"}
				for _, m := range matches {
					names = append(names, m.long)
				}
				return nil, &usageError{cmd, fmt.Sprintf("ambiguous option: %s could match %s", name, strings.Join(names, ", "))}
			}
			switch len(matches) {
			case 0:
				return nil, &usageError{cmd, "unrecognized arguments: " + s}
			case 1:
				o = matches[0]
			default:
				var names []string
				for _, m := range matches {
					names = append(names, m.long)
				}
				return nil, &usageError{cmd, fmt.Sprintf("ambiguous option: %s could match %s", name, strings.Join(names, ", "))}
			}
		} else {
			for k := range cmd.opts {
				if sh := cmd.opts[k].short; sh != "" && strings.HasPrefix(s, sh) {
					o = &cmd.opts[k]
					if rest := s[len(sh):]; rest != "" {
						rest = strings.TrimPrefix(rest, "=")
						value = &rest
					}
				}
			}
			if o == nil {
				return nil, &usageError{cmd, "unrecognized arguments: " + s}
			}
		}
		label := o.long
		if o.short != "" {
			label = o.short + "/" + o.long
		}
		dest := strings.ReplaceAll(strings.TrimPrefix(o.long, "--"), "-", "_")
		if o.kind == flagOpt {
			if value != nil {
				return nil, &usageError{cmd, fmt.Sprintf("argument %s: ignored explicit argument '%s'", label, *value)}
			}
			a.flags[dest] = true
			continue
		}
		if value == nil {
			if i+1 >= len(argv) || looksLikeOption(argv[i+1]) {
				return nil, &usageError{cmd, fmt.Sprintf("argument %s: expected one argument", label)}
			}
			i++
			value = &argv[i]
		}
		switch o.kind {
		case strOpt:
			if o.choices != nil && !contains(o.choices, *value) {
				return nil, &usageError{cmd, fmt.Sprintf("argument %s: invalid choice: '%s' (choose from %s)", label, *value, strings.Join(o.choices, ", "))}
			}
			a.strs[dest] = *value
		case appendOpt:
			a.appends[dest] = append(a.appends[dest], *value)
		case intOpt:
			n, err := review.ParseIntString(*value)
			if err != nil {
				return nil, &usageError{cmd, fmt.Sprintf("argument %s: invalid int value: '%s'", label, *value)}
			}
			a.ints[dest] = n
		case floatOpt:
			f, err := strconv.ParseFloat(strings.TrimSpace(*value), 64)
			if err != nil {
				return nil, &usageError{cmd, fmt.Sprintf("argument %s: invalid float value: '%s'", label, *value)}
			}
			a.floats[dest] = f
		}
	}
	if len(positionals) < len(cmd.positionals) {
		return nil, &usageError{cmd, "the following arguments are required: " + strings.Join(cmd.positionals[len(positionals):], ", ")}
	}
	if len(positionals) > len(cmd.positionals) {
		return nil, &usageError{cmd, "unrecognized arguments: " + strings.Join(positionals[len(cmd.positionals):], " ")}
	}
	for k, name := range cmd.positionals {
		a.pos[name] = positionals[k]
	}
	return a, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func usageLine(cmd *command) string {
	if cmd == nil {
		var names []string
		for _, c := range commands {
			names = append(names, c.name)
		}
		return fmt.Sprintf("usage: local-review [-h] [-C PATH] {%s} ...", strings.Join(names, ","))
	}
	parts := []string{"usage: local-review " + cmd.name, "[-h]"}
	for _, o := range cmd.opts {
		flag := o.long
		if o.short != "" {
			flag = o.short
		}
		if o.kind != flagOpt {
			flag += " " + o.metavar
		}
		parts = append(parts, "["+flag+"]")
	}
	parts = append(parts, cmd.positionals...)
	return strings.Join(parts, " ")
}

func printHelp(w io.Writer, cmd *command) {
	fmt.Fprintln(w, usageLine(cmd))
	fmt.Fprintln(w)
	if cmd == nil {
		fmt.Fprintln(w, "local-review: a local, GitHub-style diff review tool whose comments an LLM agent can act on.")
		fmt.Fprintln(w)
		fmt.Fprintln(w, "commands:")
		for _, c := range commands {
			fmt.Fprintf(w, "  %-10s %s\n", c.name, c.help)
		}
		fmt.Fprintln(w)
		fmt.Fprintln(w, "options:")
		fmt.Fprintln(w, "  -h, --help  show this help message and exit")
		fmt.Fprintln(w, "  -C PATH     repository path (default: cwd)")
		return
	}
	fmt.Fprintln(w, cmd.help)
	if len(cmd.positionals) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "positional arguments:")
		for _, p := range cmd.positionals {
			fmt.Fprintf(w, "  %s\n", p)
		}
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "options:")
	fmt.Fprintln(w, "  -h, --help            show this help message and exit")
	for _, o := range cmd.opts {
		flag := o.long
		if o.short != "" {
			flag = o.short + ", " + o.long
		}
		if o.kind != flagOpt {
			flag += " " + o.metavar
		}
		fmt.Fprintf(w, "  %-21s %s\n", flag, o.help)
	}
}
