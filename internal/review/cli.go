package review

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kouui/local-review/internal/anchor"
	"github.com/kouui/local-review/internal/textutil"
)

// The agent-facing output of list, chat and status. Agents parse this text, so it must not
// change (see the README's CLI section).

func linesLabel(start, end *int) string {
	e := "None"
	if end != nil {
		e = strconv.Itoa(*end)
	}
	if start != nil && *start != 0 && end != nil && *start < *end {
		return fmt.Sprintf("%d-%s", *start, e)
	}
	return e
}

func ip(v int) *int { return &v }

// describe is where a comment or chat reference points, for the agent.
func describe(loc *Location, branch string, ann *Annotation) string {
	prefix := ""
	if branch != "" {
		prefix = "[" + branch + "] "
	}
	if loc.File == nil || *loc.File == "" {
		return prefix + "(general review comment)"
	}
	if ann == nil {
		ann = &Annotation{}
	}
	a := loc.Anchor
	original := linesLabel(ip(a.Line-a.Lines()+1), ip(a.Line))
	file := *loc.File
	if loc.Side != nil && *loc.Side == "old" {
		rev := ""
		if loc.OldRev != nil {
			rev = textutil.Prefix(*loc.OldRev, 8)
		}
		return prefix + fmt.Sprintf("%s:%s (deleted/old line, at %s)", file, original, rev)
	}
	if ann.Outdated {
		what := "line"
		if a.Lines() > 1 {
			what = "lines"
		}
		return prefix + fmt.Sprintf("%s (OUTDATED: originally %s %s; that code has since changed)", file, what, original)
	}
	return prefix + fmt.Sprintf("%s:%s", file, linesLabel(ann.CurrentStart, ann.CurrentLine))
}

// Location describes a comment's position for the agent, e.g. "[s1] Foo.kt:7-9".
func (c *Comment) Describe() string { return describe(&c.Location, c.Branch.Get(), c.Annotation) }

// excerpt is the code around an anchored location, with line numbers and a marker on each
// commented line.
func (r *Repo) excerpt(loc *Location, branch string, ann *Annotation) string {
	a := loc.Anchor
	n := a.Lines()
	type row struct {
		n int
		s string
	}
	var rows []row
	var at int
	if loc.Side != nil && *loc.Side == "new" && ann != nil && ann.CurrentLine != nil && *ann.CurrentLine != 0 {
		lines, _ := r.BranchFileLines(branch, *loc.File)
		at = *ann.CurrentLine
		start := max(1, at-n+1-anchor.ContextLines)
		for i := start; i <= min(len(lines), at+anchor.ContextLines); i++ {
			rows = append(rows, row{i, lines[i-1]})
		}
	} else {
		at = a.Line
		// The stored context sits around the last line; a range carries its own text for the rest.
		head := a.Before
		if n > 1 {
			head = a.RangeText[:max(0, len(a.RangeText)-1)]
		}
		seq := append(append(append([]string{}, head...), a.LineText), a.After...)
		first := at - len(head)
		for k, s := range seq {
			rows = append(rows, row{first + k, s})
		}
	}
	width := 1
	if len(rows) > 0 {
		width = len(strconv.Itoa(rows[len(rows)-1].n))
	}
	out := make([]string, len(rows))
	for k, rw := range rows {
		mark := " "
		if at-n < rw.n && rw.n <= at {
			mark = ">"
		}
		out[k] = fmt.Sprintf("%s %*d | %s", mark, width, rw.n, rw.s)
	}
	return strings.Join(out, "\n")
}

// ListOptions are list's flags.
type ListOptions struct {
	All    bool   // include replied, addressed and resolved threads
	JSON   bool   // print JSON instead of text
	Branch string // only comments on this stack branch
}

// List prints the submitted comments waiting for the agent.
func (r *Repo) List(w io.Writer, o ListOptions) error {
	var st *State
	var comments []*Comment
	if err := r.Store.Read(func(s *State) error {
		st = s
		comments = r.AnnotateComments(s.Comments)
		return nil
	}); err != nil {
		return err
	}
	statuses := map[string]bool{"open": true}
	if o.All {
		statuses = map[string]bool{"open": true, "replied": true, "addressed": true, "resolved": true}
	}
	sel := []*Comment{}
	for _, c := range comments {
		if statuses[c.Status] && (o.Branch == "" || c.Branch.Get() == o.Branch) {
			sel = append(sel, c)
		}
	}
	sort.SliceStable(sel, func(i, j int) bool {
		a, b := sel[i], sel[j]
		if x, y := a.Branch.Get(), b.Branch.Get(); x != y {
			return x < y
		}
		af, bf := a.File != nil, b.File != nil
		if af != bf {
			return !af
		}
		if x, y := deref(a.File), deref(b.File); x != y {
			return x < y
		}
		return curLine(a) < curLine(b)
	})
	if o.JSON {
		out, err := textutil.JSONIndent(sel, "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(w, string(out))
		return nil
	}
	if waiting := len(Unanswered(st.Chat)); waiting > 0 {
		fmt.Fprintf(w, "%d unanswered chat message(s): run `local-review chat` to read them.\n\n", waiting)
	}
	if len(sel) == 0 {
		fmt.Fprintln(w, "No open review comments.")
		return nil
	}
	fmt.Fprintf(w, "# %d review comment(s) in %s\n\n", len(sel), r.Root())
	fmt.Fprint(w, "Reply with: local-review reply <id> [--addressed] -m \"...\"\n\n")
	for _, c := range sel {
		if c.Branch.Get() != "" {
			fmt.Fprint(w, "Comments marked [branch] belong to that stack branch: check it out to change it, then rebase\n"+
				"the branches stacked above it.\n\n")
			break
		}
	}
	kindOf := r.Classifier()
	labels := map[string]string{"tests": " · test", "project": " · project", "resources": " · resource"}
	for _, c := range sel {
		kind := labels[kindOf(deref(c.File))]
		fmt.Fprintf(w, "## %s · %s · %s%s\n\n", c.ID, c.Status, c.Describe(), kind)
		if deref(c.File) != "" {
			fmt.Fprintf(w, "```\n%s\n```\n\n", r.excerpt(&c.Location, c.Branch.Get(), c.Annotation))
		}
		fmt.Fprintf(w, "**%s:** %s\n\n", c.Author, c.Body)
		for _, rp := range c.Replies {
			fmt.Fprintf(w, "**%s:** %s\n\n", rp.Author, rp.Body)
		}
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func curLine(c *Comment) int {
	if c.Annotation == nil || c.CurrentLine == nil {
		return 0
	}
	return *c.CurrentLine
}

// Reply answers a submitted comment as the agent and returns "<id>: <status>".
func (r *Repo) Reply(id, message, author string, addressed bool) (string, error) {
	msg := textutil.Strip(message)
	if msg == "" {
		return "", fmt.Errorf("reply message is empty")
	}
	var out string
	err := r.Store.Update(func(st *State) error {
		c, err := FindComment(st, id)
		if err != nil {
			return err
		}
		if c.Status == "draft" {
			return fmt.Errorf("%s is an unsubmitted draft", c.ID)
		}
		c.Replies = append(c.Replies, Reply{Author: author, Body: msg, At: Now()})
		if c.Status != "resolved" {
			c.Status = "replied"
			if addressed {
				c.Status = "addressed"
			}
		}
		out = c.ID + ": " + c.Status
		return nil
	})
	return out, err
}

// ChatOptions are the reading flags of chat.
type ChatOptions struct {
	All  bool // the whole conversation
	Last int  // otherwise the last N messages
	JSON bool
}

// tail is Python's seq[-n:].
func tail[T any](s []T, n int) []T {
	start := -n
	if start < 0 {
		start = max(0, len(s)+start)
	}
	return s[min(start, len(s)):]
}

// whenLabel is a stored timestamp as local HH:MM.
func whenLabel(iso string) string {
	if t, err := time.Parse(time.RFC3339, iso); err == nil {
		return t.Local().Format("15:04")
	}
	if t, err := time.ParseInLocation("2006-01-02T15:04:05", iso, time.Local); err == nil {
		return t.Format("15:04")
	}
	return ""
}

// ShowChat prints the conversation for the agent, marking what is unanswered.
func (r *Repo) ShowChat(w io.Writer, o ChatOptions) error {
	var chat []*ChatMessage
	if err := r.Store.Read(func(st *State) error {
		chat = r.AnnotateChat(st.Chat)
		return nil
	}); err != nil {
		return err
	}
	waiting := map[string]bool{}
	for _, m := range Unanswered(chat) {
		waiting[m.ID] = true
	}
	shown := chat
	if !o.All {
		shown = tail(chat, o.Last)
	}
	if o.JSON {
		out, err := textutil.JSONIndent(shown, "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(w, string(out))
		return nil
	}
	if len(chat) == 0 {
		fmt.Fprintln(w, "The chat is empty.")
		return nil
	}
	fmt.Fprintf(w, "# Chat in %s (%d unanswered)\n\n", r.Root(), len(waiting))
	fmt.Fprint(w, "Answer with: local-review chat -m \"...\" [--suggest \"a follow-up the reviewer can click\"]...\n\n")
	if len(shown) < len(chat) {
		fmt.Fprintf(w, "(%d earlier message(s); --all shows them)\n\n", len(chat)-len(shown))
	}
	for _, m := range shown {
		who := m.Author
		tags := []string{m.ID, whenLabel(m.At)}
		if waiting[m.ID] {
			tags = append(tags, "UNANSWERED")
		}
		about := ""
		ref := m.Ref.Value
		if ref != nil {
			branch := ref.Branch.Get()
			if !ref.Branch.Present {
				branch = m.Branch.Get()
			}
			about = " about " + describe(&ref.Location, branch, ref.Annotation)
		} else if b := m.Branch.Get(); b != "" {
			about = " [" + b + "]"
		}
		fmt.Fprintf(w, "## %s · %s%s\n\n", who, strings.Join(tags, " · "), about)
		if ref != nil {
			branch := ref.Branch.Get()
			if !ref.Branch.Present {
				branch = m.Branch.Get()
			}
			fmt.Fprintf(w, "```\n%s\n```\n\n", r.excerpt(&ref.Location, branch, ref.Annotation))
		}
		fmt.Fprint(w, m.Body+"\n\n")
		if m.Suggestions != nil && len(*m.Suggestions) > 0 {
			fmt.Fprintf(w, "Suggested follow-ups: %s\n\n", strings.Join(*m.Suggestions, " | "))
		}
	}
	return nil
}

// Status prints comment counts per status and the unanswered chat count. With hook it prints a
// reminder only when something is waiting for the agent.
func (r *Repo) Status(w io.Writer, hook bool) error {
	st, err := r.Store.Load()
	if err != nil {
		return err
	}
	counts := map[string]int{}
	for _, c := range st.Comments {
		counts[c.Status]++
	}
	waiting := len(Unanswered(st.Chat))
	if hook {
		if counts["open"] > 0 {
			fmt.Fprintf(w, "[local-review] %d open review comment(s) in this worktree. Run `local-review list` to see them.\n", counts["open"])
		}
		if waiting > 0 {
			fmt.Fprintf(w, "[local-review] %d unanswered chat message(s) in this worktree. Run `local-review chat` to read them.\n", waiting)
		}
		return nil
	}
	var parts []string
	for _, k := range []string{"draft", "open", "replied", "addressed", "resolved"} {
		parts = append(parts, fmt.Sprintf("%s=%d", k, counts[k]))
	}
	fmt.Fprintf(w, "%s chat=%d\n", strings.Join(parts, " "), waiting)
	return nil
}
