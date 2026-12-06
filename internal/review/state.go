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

// Worktree is the rev of a target that follows the live files: the working tree, or for a
// comment on another stack branch, that branch's tip.
const Worktree = "worktree"

// Target is the file a comment or chat reference is about: its path, which version of it (Rev:
// Worktree, or the full sha of the commit it was made on, which never changes), and the diff side
// it was made on ("new" or "old"; null when it was made outside a diff, in the Snapshot view).
type Target struct {
	Path string  `json:"path"`
	Rev  string  `json:"rev"`
	Side *string `json:"side"`
}

// Location is where a comment or chat reference points: a part (selector) of a file (target).
// Both are null for a general comment.
type Location struct {
	Target   *Target          `json:"target"`
	Selector *anchor.Selector `json:"selector"`
}

// Path is the target's path, or "" for a general comment.
func (l *Location) Path() string {
	if l.Target == nil {
		return ""
	}
	return l.Target.Path
}

// Pinned reports whether the location is on a fixed revision rather than the live files.
func (l *Location) Pinned() bool { return l.Target != nil && l.Target.Rev != Worktree }

// OldSide reports whether it was made on the old side of a diff.
func (l *Location) OldSide() bool {
	return l.Target != nil && l.Target.Side != nil && *l.Target.Side == "old"
}

// Type is the selector's type, or "" for a general comment.
func (l *Location) Type() string {
	if l.Target == nil || l.Selector == nil {
		return ""
	}
	return l.Selector.Type
}

// Annotation is where an anchored line is now; it is computed for output, never stored.
type Annotation struct {
	CurrentLine  *int   `json:"current_line"`
	CurrentStart *int   `json:"current_start"`
	Outdated     bool   `json:"outdated"`
	css          string // an element's CSS path now
	byText       bool   // an element found only by the quote of its text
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
	Location                           // target, selector
	Head        string                 `json:"head"`
	Branch      textutil.Field[string] `json:"branch,omitzero"`
	SubmittedAt string                 `json:"submitted_at,omitempty"`
	ArchivedAt  string                 `json:"archived_at,omitempty"`
	*Annotation                        // current_line, current_start, outdated
}

// Ref is what a chat message is about, anchored like a comment.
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

// StateVersion is the format of state.json this version writes. Version 1 (the Python version's,
// and this one's before comments could anchor to more than lines) is migrated on the first write.
const StateVersion = 2

// State is state.json.
type State struct {
	Version     int            `json:"version"`
	Reviews     []ReviewRecord `json:"reviews"`
	Comments    []*Comment     `json:"comments"`
	Chat        []*ChatMessage `json:"chat"`
	ChatWorking *string        `json:"chat_working"` // when the agent picked up the chat, or null
}

func emptyState() *State {
	return &State{Version: StateVersion, Reviews: []ReviewRecord{}, Comments: []*Comment{}, Chat: []*ChatMessage{}}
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

// TrashDir is where deleted files wait to be restored (see files.go), until clean empties it.
func (s *Store) TrashDir() string { return filepath.Join(s.Dir, "trash") }

// BackupPath is where the first write after a migration keeps the state as it was.
func (s *Store) BackupPath() string { return filepath.Join(s.Dir, "state.v1.bak.json") }

// Load reads the state without locking (the file is replaced atomically). A version 1 state is
// migrated in memory; the file itself is only rewritten, after a backup, by the next write.
func (s *Store) Load() (*State, error) {
	st, _, _, err := s.load()
	return st, err
}

// load also returns the file's bytes and the version it was read as (0 without a file).
func (s *Store) load() (*State, []byte, int, error) {
	data, err := os.ReadFile(s.StatePath())
	if errors.Is(err, os.ErrNotExist) {
		return emptyState(), nil, 0, nil
	}
	if err != nil {
		return nil, nil, 0, err
	}
	st, from, err := decodeState(data)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("cannot read %s: %v", s.StatePath(), err)
	}
	return st, data, from, nil
}

// Save writes the state atomically. Call it only inside a write transaction.
func (s *Store) save(st *State) error {
	data, err := textutil.JSONIndent(st, "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.StatePath(), data)
}

// writeNew writes a file that must not exist yet (os.ErrExist if it does).
func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o666); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Read runs fn on the state under a shared lock.
func (s *Store) Read(fn func(*State) error) error {
	return s.txn(false, func(st *State) (bool, error) { return false, fn(st) })
}

// Update runs fn on the state under an exclusive lock and saves it unless fn fails.
func (s *Store) Update(fn func(*State) error) error {
	return s.txn(true, func(st *State) (bool, error) { return true, fn(st) })
}

// Modify is Update for a change that may leave the state as it was (a file saved with no
// comment on it): the state is saved only when fn reports it changed it.
func (s *Store) Modify(fn func(*State) (changed bool, err error)) error { return s.txn(true, fn) }

func (s *Store) txn(write bool, fn func(*State) (bool, error)) error {
	unlock, err := lockFile(s.LockPath(), write)
	if err != nil {
		return err
	}
	defer unlock()
	st, raw, from, err := s.load()
	if err != nil {
		return err
	}
	changed, err := fn(st)
	if err != nil {
		return err
	}
	if !write || !changed {
		return nil
	}
	if from == 1 {
		// Keep the version 1 file before replacing it, once: a backup that is already there is
		// the original, so it is never overwritten.
		if err := writeNew(s.BackupPath(), raw); err != nil && !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("cannot back up %s before migrating it: %v", s.StatePath(), err)
		}
	}
	return s.save(st)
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
