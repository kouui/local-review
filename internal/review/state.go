package review

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/kouui/local-review/internal/anchor"
	"github.com/kouui/local-review/internal/textutil"
	"github.com/kouui/local-review/internal/workspace"
)

// Reviewer and Agent are the two authors.
const (
	Reviewer = "reviewer"
	Agent    = "agent"
)

// Reply is one message in a comment's thread.
type Reply struct {
	Author string `json:"author"`
	Body   string `json:"body"`
	At     string `json:"at"`
}

// Location is where a comment or chat reference points: a line (or range) of a file, on the
// new side (followed as the file changes) or the old side (fixed at OldRev).
type Location struct {
	File   *string        `json:"file"`
	Side   *string        `json:"side"`
	Anchor *anchor.Anchor `json:"anchor"`
	OldRev *string        `json:"old_rev"`
}

// Annotation is where an anchored line is now; it is computed for output, never stored.
type Annotation struct {
	CurrentLine  *int `json:"current_line"`
	CurrentStart *int `json:"current_start"`
	Outdated     bool `json:"outdated"`
}

// Comment is a review comment (a draft until its review is submitted) and its thread.
type Comment struct {
	ID          string                 `json:"id"`
	Status      string                 `json:"status"`
	ReviewID    *string                `json:"review_id"`
	CreatedAt   string                 `json:"created_at"`
	Author      string                 `json:"author"`
	Body        string                 `json:"body"`
	Replies     []Reply                `json:"replies"`
	Location                           // file, side, anchor, old_rev
	Head        string                 `json:"head"`
	Branch      textutil.Field[string] `json:"branch,omitzero"`
	SubmittedAt string                 `json:"submitted_at,omitempty"`
	ArchivedAt  string                 `json:"archived_at,omitempty"`
	*Annotation                        // current_line, current_start, outdated
}

// Ref is what a chat message is about: a line or range, anchored like a comment.
type Ref struct {
	Location
	Branch textutil.Field[string] `json:"branch,omitzero"`
	*Annotation
}

// ChatMessage is one chat message. Reviewer messages carry branch and ref; agent messages
// carry suggested follow-ups.
type ChatMessage struct {
	ID          string                 `json:"id"`
	Author      string                 `json:"author"`
	Body        string                 `json:"body"`
	At          string                 `json:"at"`
	Branch      textutil.Field[string] `json:"branch,omitzero"`
	Ref         textutil.Field[Ref]    `json:"ref,omitzero"`
	Suggestions *[]string              `json:"suggestions,omitempty"`
}

// ReviewRecord is a submitted review and the snapshot of the working tree it was made against.
type ReviewRecord struct {
	ID           string `json:"id"`
	SubmittedAt  string `json:"submitted_at"`
	Snapshot     string `json:"snapshot"`
	Head         string `json:"head"`
	CommentCount int    `json:"comment_count"`
}

// State is state.json, format version 1.
type State struct {
	Version     int            `json:"version"`
	Reviews     []ReviewRecord `json:"reviews"`
	Comments    []*Comment     `json:"comments"`
	Chat        []*ChatMessage `json:"chat"`
	ChatWorking *string        `json:"chat_working"` // when the agent picked up the chat, or null
}

func emptyState() *State {
	return &State{Version: 1, Reviews: []ReviewRecord{}, Comments: []*Comment{}, Chat: []*ChatMessage{}}
}

func (st *State) normalize() {
	if st.Reviews == nil {
		st.Reviews = []ReviewRecord{}
	}
	if st.Comments == nil {
		st.Comments = []*Comment{}
	}
	if st.Chat == nil {
		st.Chat = []*ChatMessage{}
	}
	for _, c := range st.Comments {
		if c.Replies == nil {
			c.Replies = []Reply{}
		}
	}
}

// Store is where a workspace's review state lives. For a git worktree that is
// <git-dir>/local-review/, so it is per worktree and never committed.
type Store struct {
	Dir string
}

// StoreFor picks (and creates) the state directory for a workspace.
func StoreFor(ws workspace.Workspace) (*Store, error) {
	g := ws.Git()
	if g == nil {
		return nil, errors.New("review state needs a git worktree")
	}
	s := &Store{Dir: filepath.Join(g.GitDir, "local-review")}
	if err := os.MkdirAll(s.Dir, 0o777); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) StatePath() string     { return filepath.Join(s.Dir, "state.json") }
func (s *Store) LockPath() string      { return filepath.Join(s.Dir, "state.lock") }
func (s *Store) HeartbeatPath() string { return filepath.Join(s.Dir, "watch.heartbeat") }
func (s *Store) ArchivePath() string   { return filepath.Join(s.Dir, "archive.json") }

// Load reads the state without locking (the file is replaced atomically).
func (s *Store) Load() (*State, error) {
	data, err := os.ReadFile(s.StatePath())
	if errors.Is(err, os.ErrNotExist) {
		return emptyState(), nil
	}
	if err != nil {
		return nil, err
	}
	st := emptyState()
	// Like Python's json.load, anything after the object makes the file unreadable, so a
	// corrupt file is reported instead of silently losing the tail on the next write.
	if err := textutil.DecodeOne(data, st, false); err != nil {
		return nil, fmt.Errorf("cannot read %s: %v", s.StatePath(), err)
	}
	st.normalize()
	return st, nil
}

// Save writes the state atomically. Call it only inside a write transaction.
func (s *Store) save(st *State) error {
	data, err := textutil.JSONIndent(st, "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.StatePath(), data)
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o666); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Read runs fn on the state under a shared lock.
func (s *Store) Read(fn func(*State) error) error { return s.txn(false, fn) }

// Update runs fn on the state under an exclusive lock and saves it unless fn fails.
func (s *Store) Update(fn func(*State) error) error { return s.txn(true, fn) }

func (s *Store) txn(write bool, fn func(*State) error) error {
	unlock, err := lockFile(s.LockPath(), write)
	if err != nil {
		return err
	}
	defer unlock()
	st, err := s.Load()
	if err != nil {
		return err
	}
	if err := fn(st); err != nil {
		return err
	}
	if write {
		return s.save(st)
	}
	return nil
}

// Version changes whenever the state is written (its mtime in nanoseconds; 0 without state).
func (s *Store) Version() int64 {
	fi, err := os.Stat(s.StatePath())
	if err != nil {
		return 0
	}
	return fi.ModTime().UnixNano()
}

// WatchStale is how old a watcher heartbeat can be before nobody counts as watching.
const WatchStale = 5 * time.Second

// Watching reports whether a `local-review watch` is running for this worktree.
func (s *Store) Watching() bool {
	fi, err := os.Stat(s.HeartbeatPath())
	if err != nil {
		return false
	}
	return time.Since(fi.ModTime()) < WatchStale
}

// Now is the current time as state.json records it.
func Now() string { return time.Now().UTC().Format("2006-01-02T15:04:05") + "+00:00" }
