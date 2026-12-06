package review

// Migration of state.json (and archive.json entries) from format version 1 to 2.
//
// Version 1 put a comment's place in four members: file, side ("new" or "old"), anchor (the
// line, its text and context) and old_rev (the revision of an old-side comment). Version 2 has
// target {path, rev, side} and selector {type, ...}. The conversion is lossless:
//
//	file             -> target.path
//	side             -> target.side
//	old_rev (old)    -> target.rev (the old side's revision; "worktree" on the new side)
//	anchor           -> selector {type: "lines", line, line_text, before, after, span, range_text}
//	no file          -> target and selector null (a general comment)
//
// and the same for each chat message's ref. Every other member is kept as it was. Load converts
// a version 1 file in memory; the next write saves version 2 after copying the original to
// state.v1.bak.json (never overwriting a backup that is already there). Migrating is idempotent:
// a version 2 file is read as it is.

import (
	"encoding/json"
	"fmt"

	"github.com/kouui/local-review/internal/anchor"
	"github.com/kouui/local-review/internal/textutil"
)

// v1Location is a version 1 comment's or ref's place.
type v1Location struct {
	File   *string        `json:"file"`
	Side   *string        `json:"side"`
	Anchor *anchor.Anchor `json:"anchor"`
	OldRev *string        `json:"old_rev"`
}

type v1Comment struct {
	ID          string                 `json:"id"`
	Status      string                 `json:"status"`
	ReviewID    *string                `json:"review_id"`
	CreatedAt   string                 `json:"created_at"`
	Author      string                 `json:"author"`
	Body        string                 `json:"body"`
	Replies     []Reply                `json:"replies"`
	v1Location                         // file, side, anchor, old_rev
	Head        string                 `json:"head"`
	Branch      textutil.Field[string] `json:"branch,omitzero"`
	SubmittedAt string                 `json:"submitted_at,omitempty"`
	ArchivedAt  string                 `json:"archived_at,omitempty"`
}

type v1Ref struct {
	v1Location
	Branch textutil.Field[string] `json:"branch,omitzero"`
}

type v1ChatMessage struct {
	ID          string                 `json:"id"`
	Author      string                 `json:"author"`
	Body        string                 `json:"body"`
	At          string                 `json:"at"`
	Branch      textutil.Field[string] `json:"branch,omitzero"`
	Ref         textutil.Field[v1Ref]  `json:"ref,omitzero"`
	Suggestions *[]string              `json:"suggestions,omitempty"`
}

type v1State struct {
	Version     int              `json:"version"`
	Reviews     []ReviewRecord   `json:"reviews"`
	Comments    []*v1Comment     `json:"comments"`
	Chat        []*v1ChatMessage `json:"chat"`
	ChatWorking *string          `json:"chat_working"`
}

// migrateLocation converts a version 1 place.
func migrateLocation(l v1Location) Location {
	if l.File == nil || *l.File == "" {
		return Location{}
	}
	t := &Target{Path: *l.File, Rev: Worktree, Side: l.Side}
	if l.Side != nil && *l.Side == "old" && l.OldRev != nil && *l.OldRev != "" {
		t.Rev = *l.OldRev
	}
	sel := anchor.File()
	if l.Anchor != nil {
		sel = &anchor.Selector{Type: anchor.TypeLines, Anchor: l.Anchor}
	}
	return Location{Target: t, Selector: sel}
}

func migrateComment(c *v1Comment) *Comment {
	return &Comment{ID: c.ID, Status: c.Status, ReviewID: c.ReviewID, CreatedAt: c.CreatedAt, Author: c.Author,
		Body: c.Body, Replies: c.Replies, Location: migrateLocation(c.v1Location), Head: c.Head, Branch: c.Branch,
		SubmittedAt: c.SubmittedAt, ArchivedAt: c.ArchivedAt}
}

func migrateV1(old *v1State) *State {
	st := &State{Version: StateVersion, Reviews: old.Reviews, ChatWorking: old.ChatWorking}
	for _, c := range old.Comments {
		st.Comments = append(st.Comments, migrateComment(c))
	}
	for _, m := range old.Chat {
		nm := &ChatMessage{ID: m.ID, Author: m.Author, Body: m.Body, At: m.At, Branch: m.Branch, Suggestions: m.Suggestions}
		switch {
		case !m.Ref.Present:
		case m.Ref.Value == nil:
			nm.Ref = textutil.Null[Ref]()
		default:
			nm.Ref = textutil.Set(Ref{Location: migrateLocation(m.Ref.Value.v1Location), Branch: m.Ref.Value.Branch})
		}
		st.Chat = append(st.Chat, nm)
	}
	return st
}

// decodeState reads state.json of either version and returns it as version 2, with the version
// the file had. Like Python's json.load, anything after the object makes the file unreadable,
// so a corrupt file is reported instead of silently losing the tail on the next write.
func decodeState(data []byte) (*State, int, error) {
	var head struct {
		Version *int `json:"version"`
	}
	if err := textutil.DecodeOne(data, &head, false); err != nil {
		return nil, 0, err
	}
	version := 1 // the oldest files had no version
	if head.Version != nil {
		version = *head.Version
	}
	var st *State
	switch version {
	case 1:
		old := &v1State{}
		if err := json.Unmarshal(data, old); err != nil {
			return nil, 0, err
		}
		st = migrateV1(old)
	case StateVersion:
		st = emptyState()
		if err := json.Unmarshal(data, st); err != nil {
			return nil, 0, err
		}
	default:
		return nil, 0, fmt.Errorf("it is format version %d, which this local-review can't read (it reads 1 and %d); update local-review",
			version, StateVersion)
	}
	st.Version = StateVersion
	st.normalize()
	return st, version, nil
}

// migrateArchived converts one archive.json entry to version 2. ok is false when it already is
// (it has a target) or isn't a comment.
func migrateArchived(raw json.RawMessage) (out json.RawMessage, ok bool, err error) {
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil {
		return raw, false, nil
	}
	if _, v2 := keys["target"]; v2 {
		return raw, false, nil
	}
	if _, v1 := keys["file"]; !v1 {
		return raw, false, nil
	}
	var c v1Comment
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, false, err
	}
	out, err = textutil.JSON(migrateComment(&c))
	return out, err == nil, err
}
