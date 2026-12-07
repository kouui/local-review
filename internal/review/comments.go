package review

import (
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/kouui/local-review/internal/anchor"
	"github.com/kouui/local-review/internal/textutil"
	"github.com/kouui/local-review/internal/workspace"
)

func strp(s string) *string { return &s }

// fileContent is a file's content where a location's target looks: at a commit (rev, a full
// sha), or with rev Worktree the live content of branch: the working tree when that branch is
// checked out (so uncommitted edits count), otherwise the branch's committed content. It is nil
// when the file doesn't exist there, and for what is never read (in .git, secret-looking; see
// workspace/visible.go). Whether git ignores it doesn't matter: a comment made while ignored files
// were shown stays in place, and in the agent's list, when they are not.
func (r *Repo) fileContent(branch, rev, path string) *anchor.Content {
	if workspace.Denied(path) != nil {
		return nil
	}
	var text string
	var ok bool
	switch {
	case rev != Worktree:
		text, ok = r.Git.RevFileText(rev, path)
	case branch == "" || branch == r.Git.Branch():
		data, err := r.WS.ReadFile(path)
		text, ok = textutil.DecodeUTF8(data), err == nil
	default:
		text, ok = r.Git.RevFileText(branch, path)
	}
	if !ok {
		return nil
	}
	return anchor.NewContent(text)
}

// fileExists reports whether a file is there, without reading it (it may be big or binary). What
// is never read is never there (see fileContent).
func (r *Repo) fileExists(branch, rev, path string) bool {
	if workspace.Denied(path) != nil {
		return false
	}
	switch {
	case rev != Worktree:
		_, _, ok, err := r.Git.RevFile(rev, path, 0)
		return ok && err == nil
	case branch == "" || branch == r.Git.Branch():
		_, _, err := r.WS.ReadFileLimit(path, 0)
		return err == nil
	default:
		_, _, ok, err := r.Git.RevFile(branch, path, 0)
		return ok && err == nil
	}
}

// locationFrom reads where a new comment or chat reference goes from a request. It takes
// version 2's {target: {path, rev, side}, selector: {type, ...}} (see locationV2) and version
// 1's {file, side, line[, start_line, old_rev]}: a line or range on one side of a diff.
func (r *Repo) locationFrom(data Data, branch string) (Location, error) {
	if _, ok := data["target"]; ok {
		return r.locationV2(data, branch)
	}
	if _, ok := data["selector"]; ok {
		return r.locationV2(data, branch)
	}
	path, ok := data["file"].(string)
	if !ok {
		return Location{}, errors.New("file must be a string")
	}
	if err := workspace.Denied(path); err != nil {
		return Location{}, err
	}
	line, err := PyInt(data["line"])
	if err != nil {
		return Location{}, err
	}
	start := line
	if Truthy(data["start_line"]) {
		if start, err = PyInt(data["start_line"]); err != nil {
			return Location{}, err
		}
	}
	side, _ := data["side"].(string)
	t := &Target{Path: path, Rev: Worktree, Side: &side}
	switch side {
	case "new":
	case "old":
		rev, err := data.Str("old_rev")
		if err != nil {
			return Location{}, err
		}
		if rev == "" {
			return Location{}, errors.New("old_rev required for old-side comments")
		}
		if t.Rev = r.Git.Rev(rev); t.Rev == "" {
			return Location{}, fmt.Errorf("%s:%d does not exist", path, line)
		}
	default:
		return Location{}, errors.New("side must be 'new' or 'old'")
	}
	sel, err := r.linesSelector(t, branch, start, line)
	if err != nil {
		return Location{}, err
	}
	return Location{Target: t, Selector: sel}, nil
}

// htmlContent is an HTML file's content, for selectors made on its rendered page.
func (r *Repo) htmlContent(branch, rev, path string) (*anchor.Content, error) {
	if !anchor.IsHTML(path) {
		return nil, fmt.Errorf("%s is not an HTML file", path)
	}
	c := r.fileContent(branch, rev, path)
	if c == nil {
		return nil, fmt.Errorf("no such file: %s", path)
	}
	return c, nil
}

func (r *Repo) linesSelector(t *Target, branch string, start, line int) (*anchor.Selector, error) {
	c := r.fileContent(branch, t.Rev, t.Path)
	var lines []string
	if c != nil {
		lines = c.Lines
	}
	return anchor.Lines(lines, c != nil, t.Path, start, line)
}

// locationV2 reads a version 2 location:
//
//	target:   {path, rev: "worktree" (the default) or any revision, side: "new" | "old" | null}
//	selector: {type: "lines", line, start_line?}
//	          {type: "file"}
//	          {type: "text-quote", exact, position?}  (the occurrence nearest position, a
//	                                                  character offset; the first without it)
//	          {type: "text-quote", exact, prefix, suffix, rendered: true}  (in an HTML file: text
//	                                                  as the rendered page shows it)
//	          {type: "html-element", css}  (an element of an HTML file, by a CSS path as the
//	                                       preview makes it; see anchor.ElementAt)
//	          {type: "html-element", css, tag, text, picked: true}  (an element picked on the
//	                                       rendered page, found in the file by its tag and
//	                                       text; see anchor.ElementPicked)
//	          {type: "html-element", css, tag, text, fallback?}  (a stored element, found as
//	                                       the file is now; see anchor.ElementNow)
//
// A revision is stored as the full sha of its commit. The selector is completed from the file:
// a line's text and context, a quote's prefix and suffix.
func (r *Repo) locationV2(data Data, branch string) (Location, error) {
	td, err := data.Obj("target")
	if err != nil {
		return Location{}, err
	}
	sd, err := data.Obj("selector")
	if err != nil {
		return Location{}, err
	}
	if td == nil || sd == nil {
		return Location{}, errors.New("target and selector are both required")
	}
	path, ok := td["path"].(string)
	if !ok {
		return Location{}, errors.New("target.path must be a string")
	}
	if err := cleanPath(path); err != nil {
		return Location{}, err
	}
	if err := workspace.Denied(path); err != nil {
		return Location{}, err
	}
	t := &Target{Path: path, Rev: Worktree}
	rev, err := td.Str("rev")
	if err != nil {
		return Location{}, errors.New("target.rev must be a string")
	}
	if rev != "" && rev != Worktree {
		if t.Rev = r.Git.Rev(rev); t.Rev == "" {
			return Location{}, fmt.Errorf("unknown revision: %s", rev)
		}
	}
	switch side := td["side"].(type) {
	case nil:
	case string:
		if side != "new" && side != "old" {
			return Location{}, errors.New("target.side must be 'new', 'old' or null")
		}
		t.Side = &side
	default:
		return Location{}, errors.New("target.side must be 'new', 'old' or null")
	}
	if t.Side != nil && *t.Side == "old" && t.Rev == Worktree {
		return Location{}, errors.New("an old-side target needs a revision")
	}
	typ, _ := sd["type"].(string)
	var sel *anchor.Selector
	switch typ {
	case anchor.TypeLines:
		line, err := PyInt(sd["line"])
		if err != nil {
			return Location{}, err
		}
		start := line
		if Truthy(sd["start_line"]) {
			if start, err = PyInt(sd["start_line"]); err != nil {
				return Location{}, err
			}
		}
		if sel, err = r.linesSelector(t, branch, start, line); err != nil {
			return Location{}, err
		}
	case anchor.TypeFile:
		if !r.fileExists(branch, t.Rev, path) {
			return Location{}, fmt.Errorf("no such file: %s", path)
		}
		sel = anchor.File()
	case anchor.TypeTextQuote:
		exact, ok := sd["exact"].(string)
		if !ok {
			return Location{}, errors.New("selector.exact must be a string")
		}
		position := -1
		if v, ok := sd["position"]; ok && v != nil {
			if position, err = PyInt(v); err != nil {
				return Location{}, err
			}
		}
		prefix, err1 := sd.Str("prefix")
		suffix, err2 := sd.Str("suffix")
		if err1 != nil || err2 != nil {
			return Location{}, errors.New("selector.prefix and selector.suffix must be strings")
		}
		if Truthy(sd["rendered"]) {
			// Text selected on the rendered page: quote its source.
			c, err := r.htmlContent(branch, t.Rev, path)
			if err != nil {
				return Location{}, err
			}
			q, err := anchor.PageQuote(c.Text, &anchor.Quote{Exact: exact, Prefix: prefix, Suffix: suffix, Position: max(position, 0)})
			if err != nil {
				return Location{}, err
			}
			sel = &anchor.Selector{Type: anchor.TypeTextQuote, Quote: q}
			break
		}
		c := r.fileContent(branch, t.Rev, path)
		if c == nil {
			return Location{}, fmt.Errorf("no such file: %s", path)
		}
		// A quote made from an existing one (a chat reference turned into a comment) brings the
		// context around it: find the occurrence it identifies first, as the file may have moved
		// since its position was recorded.
		if exact != "" && (prefix != "" || suffix != "") {
			if from, _, ok := anchor.FindQuote(c.Text, &anchor.Quote{Exact: exact, Prefix: prefix, Suffix: suffix, Position: position}); ok {
				position = utf8.RuneCountInString(c.Text[:from])
			}
		}
		q, err := anchor.QuoteAt(c.Text, exact, position)
		if err != nil {
			return Location{}, err
		}
		sel = &anchor.Selector{Type: anchor.TypeTextQuote, Quote: q}
	case anchor.TypeHTMLElement:
		css, ok := sd["css"].(string)
		if !ok || css == "" {
			return Location{}, errors.New("selector.css must be a CSS path")
		}
		c, err := r.htmlContent(branch, t.Rev, path)
		if err != nil {
			return Location{}, err
		}
		var e *anchor.Element
		tag, _ := sd["tag"].(string)
		switch {
		case tag != "" && Truthy(sd["picked"]):
			// Picked on the rendered page: the element with what the page showed, wherever the
			// page's scripts or an edit since have put it.
			text, _ := sd["text"].(string)
			e, err = anchor.ElementPicked(c.Text, css, tag, text)
		case tag != "":
			// A selector made from an existing one (a chat reference turned into a comment): find
			// its element as the file is now, as its comment would; another element may have its
			// old path.
			text, _ := sd["text"].(string)
			stored := &anchor.Element{CSS: css, Tag: tag, Text: text}
			if fd, err := sd.Obj("fallback"); err == nil && fd != nil {
				stored.Fallback = &anchor.Quote{}
				stored.Fallback.Exact, _ = fd["exact"].(string)
				stored.Fallback.Prefix, _ = fd["prefix"].(string)
				stored.Fallback.Suffix, _ = fd["suffix"].(string)
				if v, ok := fd["position"]; ok && v != nil {
					stored.Fallback.Position, _ = PyInt(v)
				}
			}
			e, err = anchor.ElementNow(c.Text, stored)
		default:
			e, err = anchor.ElementAt(c.Text, css)
		}
		if err != nil {
			return Location{}, err
		}
		sel = &anchor.Selector{Type: anchor.TypeHTMLElement, Element: e}
	default:
		return Location{}, fmt.Errorf("unknown selector type: %s", textutil.Repr(typ))
	}
	return Location{Target: t, Selector: sel}, nil
}

// AddComment saves a draft comment: about a part of a file when data has a location (see
// locationFrom), otherwise a general one.
func (r *Repo) AddComment(data Data) (*Comment, error) {
	body, err := data.Str("body")
	if err != nil {
		return nil, err
	}
	body = textutil.Strip(body)
	if body == "" {
		return nil, errors.New("comment body is empty")
	}
	branch, err := data.Str("branch")
	if err != nil {
		return nil, err
	}
	c := &Comment{Status: "draft", CreatedAt: Now(), Author: Reviewer, Body: body, Replies: []Reply{},
		Head: r.Git.Head(), Branch: optString(branch)}
	// Either field asks for a location: a selector without a target is an error (locationV2 says
	// both are needed), not a general comment that silently drops the requested place.
	_, hasTarget := data["target"]
	_, hasSelector := data["selector"]
	if hasTarget || hasSelector || Truthy(data["file"]) {
		if c.Location, err = r.locationFrom(data, branch); err != nil {
			return nil, err
		}
	}
	err = r.Store.Update(func(st *State) error {
		c.ID = newID(st, "c")
		st.Comments = append(st.Comments, c)
		return nil
	})
	return c, err
}

func optString(s string) textutil.Field[string] {
	if s == "" {
		return textutil.Null[string]()
	}
	return textutil.Set(s)
}

// ErrNothingToSubmit is returned by Submit when there are no drafts and no summary.
var ErrNothingToSubmit = errors.New("nothing to submit: no draft comments and no summary")

// Submit publishes every draft (plus the summary, as a general comment) as one review, and
// pins a snapshot of the working tree so "since last review" can diff against it.
func (r *Repo) Submit(summary string) (*ReviewRecord, error) {
	tree, err := r.Git.SnapshotTree()
	if err != nil {
		return nil, err
	}
	snapshot, err := r.Git.PinSnapshot(tree, "tmp")
	defer r.Git.Try("update-ref", "-d", "refs/local-review/tmp")
	if err != nil {
		return nil, err
	}
	var review *ReviewRecord
	err = r.Store.Update(func(st *State) error {
		summary := textutil.Strip(summary)
		drafts := 0
		for _, c := range st.Comments {
			if c.Status == "draft" {
				drafts++
			}
		}
		if drafts == 0 && summary == "" {
			return ErrNothingToSubmit
		}
		rid := newID(st, "r")
		if _, err := r.Git.Run("update-ref", "refs/local-review/"+rid, snapshot); err != nil {
			return err
		}
		review = &ReviewRecord{ID: rid, SubmittedAt: Now(), Snapshot: snapshot, Head: r.Git.Head()}
		if summary != "" {
			st.Comments = append(st.Comments, &Comment{ID: newID(st, "c"), Status: "draft", CreatedAt: Now(),
				Author: Reviewer, Body: summary, Replies: []Reply{}, Head: review.Head})
		}
		for _, c := range st.Comments {
			if c.Status == "draft" {
				c.Status = "open"
				c.ReviewID = strp(rid)
				c.SubmittedAt = review.SubmittedAt
				review.CommentCount++
			}
		}
		st.Reviews = append(st.Reviews, *review)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return review, nil
}

// UpdateComment applies a reviewer action to a comment: edit or delete a draft, reply to a
// submitted thread, or set its status to open or resolved.
func (r *Repo) UpdateComment(id, action string, data Data) (*Comment, error) {
	var out *Comment
	err := r.Store.Update(func(st *State) error {
		c, err := FindComment(st, id)
		if err != nil {
			return err
		}
		out = c
		switch action {
		case "edit":
			if c.Status != "draft" {
				return errors.New("only drafts can be edited")
			}
			body, err := data.Str("body")
			if err != nil {
				return err
			}
			if body = textutil.Strip(body); body == "" {
				return errors.New("comment body is empty")
			}
			c.Body = body
		case "delete":
			if c.Status != "draft" {
				return errors.New("only drafts can be deleted")
			}
			for i, x := range st.Comments {
				if x == c {
					st.Comments = append(st.Comments[:i], st.Comments[i+1:]...)
					break
				}
			}
		case "reply":
			if c.Status == "draft" {
				return errors.New("submit the review before replying")
			}
			body, err := data.Str("body")
			if err != nil {
				return err
			}
			if body = textutil.Strip(body); body == "" {
				return errors.New("reply is empty")
			}
			c.Replies = append(c.Replies, Reply{Author: Reviewer, Body: body, At: Now()})
			c.Status = "open" // a reviewer reply always puts the ball back in the agent's court
		case "status":
			status, _ := data["status"].(string)
			if (status != "open" && status != "resolved") || c.Status == "draft" {
				return errors.New("invalid status change")
			}
			c.Status = status
		default:
			return fmt.Errorf("unknown action %s", action)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type anchored interface {
	location() *Location
	branchName() string
	annotate(*Annotation)
}

func (c *Comment) location() *Location    { return &c.Location }
func (c *Comment) branchName() string     { return c.Branch.Get() }
func (c *Comment) annotate(a *Annotation) { c.Annotation = a }
func (f *Ref) location() *Location        { return &f.Location }
func (f *Ref) branchName() string         { return f.Branch.Get() }
func (f *Ref) annotate(a *Annotation)     { f.Annotation = a }

// fixed reports whether a location's content can't change: a commit's (or the old side of a
// diff's) file is what it was when the comment was made.
func (l *Location) fixed() bool { return l.Pinned() || l.OldSide() }

// position is where a location is in content. Lines and files at a fixed revision are where they
// were made without reading anything.
func position(l *Location, c func() *anchor.Content) (anchor.Found, bool) {
	if l.fixed() {
		switch l.Selector.Type {
		case anchor.TypeLines:
			if a := l.Selector.Anchor; a != nil {
				return anchor.Found{Start: max(1, a.Line-a.Lines()+1), End: a.Line}, true
			}
		case anchor.TypeFile:
			return anchor.Found{}, true
		}
	}
	return anchor.Find(l.Selector, c())
}

func annotation(f anchor.Found, ok bool) *Annotation {
	ann := &Annotation{Outdated: !ok}
	if ok && f.End != 0 {
		ann.CurrentLine, ann.CurrentStart = &f.End, &f.Start
		ann.css, ann.byText = f.CSS, f.ByText
	}
	return ann
}

// contentCache reads each (branch, rev, path) once, and asks whether a file exists without
// reading it when that is all a location needs.
type contentCache struct {
	r      *Repo
	files  map[[3]string]*anchor.Content
	exists map[[3]string]bool
}

func cacheKey(branch, rev, path string) [3]string {
	if rev != Worktree {
		branch = ""
	}
	return [3]string{branch, rev, path}
}

func (cc *contentCache) get(branch, rev, path string) *anchor.Content {
	k := cacheKey(branch, rev, path)
	c, seen := cc.files[k]
	if !seen {
		c = cc.r.fileContent(k[0], rev, path)
		cc.files[k] = c
	}
	return c
}

func (cc *contentCache) has(branch, rev, path string) bool {
	k := cacheKey(branch, rev, path)
	if c, seen := cc.files[k]; seen {
		return c != nil
	}
	ok, seen := cc.exists[k]
	if !seen {
		ok = cc.r.fileExists(k[0], rev, path)
		cc.exists[k] = ok
	}
	return ok
}

// redact leaves out what a location keeps of its file's text (a line's text and context, a
// quote, an element's text) when the file is never shown (in .git, secret-looking; see
// workspace/visible.go): a comment made on one before it was refused keeps where it was, but
// shows none of its lines. For output only: a state redacted is never saved.
func (l *Location) redact() {
	if l.Type() == "" || workspace.Denied(l.Target.Path) == nil {
		return
	}
	s := &anchor.Selector{Type: l.Selector.Type}
	if a := l.Selector.Anchor; a != nil {
		s.Anchor = &anchor.Anchor{Line: a.Line, Before: []string{}, After: []string{}, Span: a.Span}
	}
	if q := l.Selector.Quote; q != nil {
		s.Quote = &anchor.Quote{Position: q.Position}
	}
	if e := l.Selector.Element; e != nil {
		s.Element = &anchor.Element{CSS: e.CSS, Tag: e.Tag}
	}
	l.Selector = s
}

// annotate works out where each location is now in its own target (current_line, current_start)
// and whether it is gone (outdated): a range follows its last line, a quote its text; a file is
// there while the file exists. Locations on a fixed revision stay where they were made. What a
// location keeps of a file that is never shown is left out (see redact).
func (r *Repo) annotate(items []anchored) {
	cache := &contentCache{r: r, files: map[[3]string]*anchor.Content{}, exists: map[[3]string]bool{}}
	for _, it := range items {
		loc := it.location()
		loc.redact()
		if loc.Type() == "" {
			it.annotate(&Annotation{})
			continue
		}
		t := loc.Target
		if loc.Type() == anchor.TypeFile && !loc.fixed() {
			// A whole-file comment is there while the file is: don't load a file that may be big.
			it.annotate(annotation(anchor.Found{}, cache.has(it.branchName(), t.Rev, t.Path)))
			continue
		}
		it.annotate(annotation(position(loc, func() *anchor.Content { return cache.get(it.branchName(), t.Rev, t.Path) })))
	}
}

// AnnotateComments annotates comments in place and returns them.
func (r *Repo) AnnotateComments(comments []*Comment) []*Comment {
	items := make([]anchored, len(comments))
	for i, c := range comments {
		items[i] = c
	}
	r.annotate(items)
	return comments
}

// AnnotateChat annotates each chat message's reference in place and returns the chat.
func (r *Repo) AnnotateChat(chat []*ChatMessage) []*ChatMessage {
	var items []anchored
	for _, m := range chat {
		if m.Ref.Value != nil {
			items = append(items, m.Ref.Value)
		}
	}
	r.annotate(items)
	return chat
}
