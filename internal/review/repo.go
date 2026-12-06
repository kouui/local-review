// Package review is the review itself: comments and their anchors, submitted reviews and their
// snapshots, the chat, the diff views, and the agent-facing CLI output.
package review

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/kouui/local-review/internal/git"
	"github.com/kouui/local-review/internal/kinds"
	"github.com/kouui/local-review/internal/textutil"
	"github.com/kouui/local-review/internal/workspace"
)

// Repo is a workspace under review together with its state store.
type Repo struct {
	WS    workspace.Workspace
	Git   *git.Repo
	Store *Store
}

// Open opens the worktree containing path.
func Open(path string) (*Repo, error) {
	ws, err := workspace.Open(path)
	if err != nil {
		return nil, err
	}
	return New(ws)
}

// New wraps an opened workspace.
func New(ws workspace.Workspace) (*Repo, error) {
	if ws.Git() == nil {
		return nil, errors.New("not a git worktree")
	}
	store, err := StoreFor(ws)
	if err != nil {
		return nil, err
	}
	return &Repo{WS: ws, Git: ws.Git(), Store: store}, nil
}

// Root is the worktree's top-level directory.
func (r *Repo) Root() string { return r.WS.Root() }

// WorkingFileLines is a file's current content in the working tree.
func (r *Repo) WorkingFileLines(path string) ([]string, bool) {
	data, err := r.WS.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return textutil.SplitLines(textutil.DecodeUTF8(data)), true
}

// BranchFileLines is a file as a review of branch sees it: the working tree when that branch is
// checked out (so uncommitted edits count), otherwise the branch's committed content.
func (r *Repo) BranchFileLines(branch, path string) ([]string, bool) {
	if branch == "" || branch == r.Git.Branch() {
		return r.WorkingFileLines(path)
	}
	return r.Git.RevFileLines(branch, path)
}

// Classifier reads the repo's kind overrides from git config.
func (r *Repo) Classifier() kinds.Classifier {
	return kinds.New(kinds.FromConfig(func(key string) string {
		return r.Git.Try("config", "--get-all", key)
	}))
}

func newID(st *State, prefix string) string {
	taken := map[string]bool{}
	for _, c := range st.Comments {
		taken[c.ID] = true
	}
	for _, rv := range st.Reviews {
		taken[rv.ID] = true
	}
	for _, m := range st.Chat {
		taken[m.ID] = true
	}
	for {
		var b [3]byte
		rand.Read(b[:])
		id := prefix + hex.EncodeToString(b[:])
		if !taken[id] {
			return id
		}
	}
}

// FindComment finds a comment by id or unique id prefix.
func FindComment(st *State, id string) (*Comment, error) {
	var found []*Comment
	for _, c := range st.Comments {
		if c.ID == id || strings.HasPrefix(c.ID, id) {
			found = append(found, c)
		}
	}
	switch {
	case len(found) == 0:
		return nil, fmt.Errorf("no comment with id %s", id)
	case len(found) > 1:
		return nil, fmt.Errorf("ambiguous comment id %s", id)
	}
	return found[0], nil
}
