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
	"github.com/kouui/local-review/internal/workspace"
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

// quoteLabel is a quote as list shows it: on one line, cut to 40 characters, in double quotes.
func quoteLabel(exact string) string {
	q := strings.Join(textutil.Fields(exact), " ")
	if r := []rune(q); len(r) > 40 {
		q = textutil.Rstrip(string(r[:40])) + "…"
	}
	return `"` + q + `"`
}

// describe is where a comment or chat reference points, for the agent: "Foo.kt:7-9", "Foo.kt
// (file)", `Foo.kt "a quote…"`, `index.html body > p.lead "its text…"` (an element of a page,
// by its CSS path now), with "@<rev>" for a commit's file and the original lines of a
// line comment whose code changed. Line comments read exactly as they did before comments could
// point at anything else.
func describe(loc *Location, branch string, ann *Annotation) string {
	prefix := ""
	if branch != "" {
		prefix = "[" + branch + "] "
	}
	if loc.Type() == "" {
		return prefix + "(general review comment)"
	}
	if ann == nil {
		ann = &Annotation{}
	}
	file := loc.Target.Path
	at := ""
	if loc.Pinned() {
		at = " @" + textutil.Prefix(loc.Target.Rev, 8)
	}
	sel := loc.Selector
	switch sel.Type {
	case anchor.TypeFile:
		if ann.Outdated {
			return prefix + fmt.Sprintf("%s (file; OUTDATED: the file has since been deleted)", file)
		}
		return prefix + fmt.Sprintf("%s (file)%s", file, at)
	case anchor.TypeTextQuote:
		q := quoteLabel(sel.Quote.Exact)
		if ann.Outdated {
			return prefix + fmt.Sprintf("%s %s (OUTDATED: that text has since changed)", file, q)
		}
		return prefix + fmt.Sprintf("%s %s%s", file, q, at)
	case anchor.TypeHTMLElement:
		e := sel.Element
		css := e.CSS
		if ann.css != "" {
			css = ann.css // where it is now
		}
		what := file + " " + css
		if e.Text != "" {
			what += " " + quoteLabel(e.Text)
		}
		switch {
		case ann.Outdated:
			return prefix + what + " (OUTDATED: that element has since changed or been removed)"
		case ann.byText:
			return prefix + what + " (the element has changed; found by its text)" + at
		}
		return prefix + what + at
	case anchor.TypeLines:
	default:
		return prefix + fmt.Sprintf("%s (%s)%s", file, sel.Type, at)
	}
	a := sel.Anchor
	original := linesLabel(ip(a.Line-a.Lines()+1), ip(a.Line))
	if loc.OldSide() {
		rev := ""
		if loc.Pinned() {
			rev = textutil.Prefix(loc.Target.Rev, 8)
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
	return prefix + fmt.Sprintf("%s:%s%s", file, linesLabel(ann.CurrentStart, ann.CurrentLine), at)
}

// Location describes a comment's position for the agent, e.g. "[s1] Foo.kt:7-9".
func (c *Comment) Describe() string { return describe(&c.Location, c.Branch.Get(), c.Annotation) }

type excerptRow struct {
	n int
	s string
}

// numbered prints rows with their line numbers, marking lines at-n+1..at.
func numbered(rows []excerptRow, at, n int) string {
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

// around is lines start..end of a file with ContextLines either side.
func around(lines []string, start, end int) []excerptRow {
	var rows []excerptRow
	for i := max(1, start-anchor.ContextLines); i <= min(len(lines), end+anchor.ContextLines); i++ {
		rows = append(rows, excerptRow{i, lines[i-1]})
	}
	return rows
}

// maxElementLines is how many lines of an element list shows.
const maxElementLines = 10

// excerpt is the code around a location, with line numbers and a marker on each line it covers;
// "" for a whole file, and for a file that is never shown (see redact).
func (r *Repo) excerpt(loc *Location, branch string, ann *Annotation) string {
	if workspace.Denied(loc.Path()) != nil {
		return ""
	}
	found := ann != nil && !ann.Outdated && ann.CurrentLine != nil && *ann.CurrentLine != 0
	switch loc.Type() {
	case anchor.TypeLines:
	case anchor.TypeTextQuote, anchor.TypeHTMLElement:
		if !found {
			text := ""
			if q := loc.Selector.Quote; q != nil {
				text = q.Exact
			} else {
				text = loc.Selector.Element.Text
			}
			out := []string{}
			for _, l := range strings.Split(text, "\n") {
				out = append(out, "> "+l)
			}
			return strings.Join(out, "\n")
		}
		c := r.fileContent(branch, loc.Target.Rev, loc.Target.Path)
		if c == nil {
			return ""
		}
		end := *ann.CurrentLine
		start := end
		if ann.CurrentStart != nil {
			start = *ann.CurrentStart
		}
		if loc.Type() == anchor.TypeHTMLElement && end-start >= maxElementLines {
			// A big element (a whole section, say): its first lines are enough to find it.
			end = start + maxElementLines - 1
		}
		return numbered(around(c.Lines, start, end), end, end-start+1)
	default:
		return ""
	}
	a := loc.Selector.Anchor
	n := a.Lines()
	var rows []excerptRow
	var at int
	// The file itself where it can change, or where it is at a commit; the stored context on the
	// old side of a diff (as list always showed it).
	if found && !loc.OldSide() {
		var lines []string
		if c := r.fileContent(branch, loc.Target.Rev, loc.Target.Path); c != nil {
			lines = c.Lines
		}
		at = *ann.CurrentLine
		rows = around(lines, at-n+1, at)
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
			rows = append(rows, excerptRow{first + k, s})
		}
	}
	return numbered(rows, at, n)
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
		af, bf := a.Target != nil, b.Target != nil
		if af != bf {
			return !af
		}
		if x, y := a.Path(), b.Path(); x != y {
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
		kind := labels[kindOf(c.Path())]
		fmt.Fprintf(w, "## %s · %s · %s%s\n\n", c.ID, c.Status, c.Describe(), kind)
		if ex := r.excerpt(&c.Location, c.Branch.Get(), c.Annotation); ex != "" {
			fmt.Fprintf(w, "```\n%s\n```\n\n", ex)
		}
		fmt.Fprintf(w, "**%s:** %s\n\n", c.Author, c.Body)
		for _, rp := range c.Replies {
			fmt.Fprintf(w, "**%s:** %s\n\n", rp.Author, rp.Body)
		}
	}
	return nil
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
			if ex := r.excerpt(&ref.Location, branch, ref.Annotation); ex != "" {
				fmt.Fprintf(w, "```\n%s\n```\n\n", ex)
			}
		}
		fmt.Fprint(w, m.Body+"\n\n")
		if m.Suggestions != nil && len(*m.Suggestions) > 0 {
			fmt.Fprintf(w, "Suggested follow-ups: %s\n\n", strings.Join(*m.Suggestions, " | "))
		}
	}
	return nil
}

// Waiting counts what is waiting for the agent: open comments (submitted and not answered yet,
// or reopened by a reviewer reply; drafts are still the reviewer's) and unanswered chat
// messages. `status --hook` and `watch` both go by it, so they agree on when the agent has work.
func Waiting(st *State) (open, chat int) {
	for _, c := range st.Comments {
		if c.Status == "open" {
			open++
		}
	}
	return open, len(Unanswered(st.Chat))
}

// Status prints comment counts per status and the unanswered chat count. With hook it prints a
// reminder only when something is waiting for the agent.
func (r *Repo) Status(w io.Writer, hook bool) error {
	st, err := r.Store.Load()
	if err != nil {
		return err
	}
	open, waiting := Waiting(st)
	if hook {
		if open > 0 {
			fmt.Fprintf(w, "[local-review] %d open review comment(s) in this worktree. Run `local-review list` to see them.\n", open)
		}
		if waiting > 0 {
			fmt.Fprintf(w, "[local-review] %d unanswered chat message(s) in this worktree. Run `local-review chat` to read them.\n", waiting)
		}
		return nil
	}
	counts := map[string]int{}
	for _, c := range st.Comments {
		counts[c.Status]++
	}
	var parts []string
	for _, k := range []string{"draft", "open", "replied", "addressed", "resolved"} {
		parts = append(parts, fmt.Sprintf("%s=%d", k, counts[k]))
	}
	fmt.Fprintf(w, "%s chat=%d\n", strings.Join(parts, " "), waiting)
	return nil
}
