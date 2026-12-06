package review

import (
	"errors"
	"fmt"

	"github.com/kouui/local-review/internal/anchor"
	"github.com/kouui/local-review/internal/textutil"
)

func strp(s string) *string { return &s }

// anchorAt is the location of a line (or start_line..line range) of a file, as comments and
// chat references store it, read from data's file, side, line, start_line and old_rev.
func (r *Repo) anchorAt(data Data, branch string) (Location, error) {
	path, ok := data["file"].(string)
	if !ok {
		return Location{}, errors.New("file must be a string")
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
	var lines []string
	var found bool
	var oldRev *string
	switch side {
	case "new":
		lines, found = r.BranchFileLines(branch, path)
	case "old":
		rev, err := data.Str("old_rev")
		if err != nil {
			return Location{}, err
		}
		if rev == "" {
			return Location{}, errors.New("old_rev required for old-side comments")
		}
		oldRev = &rev
		lines, found = r.Git.RevFileLines(rev, path)
	default:
		return Location{}, errors.New("side must be 'new' or 'old'")
	}
	a, err := anchor.At(lines, found, path, start, line)
	if err != nil {
		return Location{}, err
	}
	return Location{File: &path, Side: &side, Anchor: a, OldRev: oldRev}, nil
}

// AddComment saves a draft comment, on a line or range when data has a file.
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
	if Truthy(data["file"]) {
		if c.Location, err = r.anchorAt(data, branch); err != nil {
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

// span is how many lines a location covers.
func span(l *Location) int { return l.Anchor.Lines() }

// annotate works out where each anchored line is now (current_line, current_start) and
// whether it is gone (outdated). A range follows its last line.
func (r *Repo) annotate(items []anchored) {
	type key struct{ branch, file string }
	type entry struct {
		lines []string
		ok    bool
	}
	cache := map[key]entry{}
	for _, it := range items {
		ann := &Annotation{}
		it.annotate(ann)
		loc := it.location()
		if loc.File == nil || *loc.File == "" || loc.Anchor == nil {
			continue
		}
		line := 0
		if loc.Side != nil && *loc.Side == "old" {
			line = loc.Anchor.Line
		} else {
			k := key{it.branchName(), *loc.File}
			e, seen := cache[k]
			if !seen {
				e.lines, e.ok = r.BranchFileLines(k.branch, k.file)
				cache[k] = e
			}
			if e.ok {
				line = anchor.Locate(e.lines, loc.Anchor)
			}
			ann.Outdated = line == 0
		}
		if line != 0 {
			start := max(1, line-span(loc)+1)
			ann.CurrentLine, ann.CurrentStart = &line, &start
		}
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
