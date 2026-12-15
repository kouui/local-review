package review

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kouui/local-review/internal/anchor"
	"github.com/kouui/local-review/internal/workspace"
)

// The Snapshot view's file operations on the working tree, and what they do to the comments: a
// save moves the comments on the file to where their text is now, a rename or move takes them
// along to the new path, and a delete leaves them outdated until the file is restored from the
// trash. Paths are checked by the workspace (see workspace/fs.go), and by the rule of which paths
// are shown (workspace/visible.go): every path an operation reads, writes, makes, moves or deletes,
// as named and where its symlinks lead, must be one the Snapshot view shows (so a file git ignores
// only with ignored files shown; nothing in .git or secret-looking ever).

// ConflictError is returned by SaveFile when the file is not the one the editor opened: someone
// else (the agent) changed it since. Hash is the blob id of the file as it is now.
type ConflictError struct{ Hash string }

func (e *ConflictError) Error() string {
	return "the file changed on disk since it was opened"
}

// ErrNotEditable is returned by SaveFile for a file the editor doesn't open: too large, binary,
// not UTF-8, or with mixed line endings (see editableText).
var ErrNotEditable = errors.New("this file is read-only here: it is too large, not UTF-8 text, or has mixed line endings")

// liveLocations is every comment's and chat reference's location that follows the checked-out
// working tree's file: not a commit's file, not the old side of a diff, not another stack
// branch's live file. The checked-out branch is looked up once (it runs git), and only when a
// location is on a branch.
func (r *Repo) liveLocations(st *State) []*Location {
	current, looked := "", false
	live := func(l *Location, branch string) bool {
		if l.Target == nil || l.Pinned() || l.OldSide() {
			return false
		}
		if branch != "" && !looked {
			current, looked = r.Git.Branch(), true
		}
		return branch == "" || branch == current
	}
	var out []*Location
	for _, c := range st.Comments {
		if live(&c.Location, c.Branch.Get()) {
			out = append(out, &c.Location)
		}
	}
	for _, m := range st.Chat {
		if ref := m.Ref.Value; ref != nil && live(&ref.Location, ref.Branch.Get()) {
			out = append(out, &ref.Location)
		}
	}
	return out
}

// reanchor moves the line and quote selectors on path to where they are found in its new
// content, so the next edit starts from there. Ones not found are left as they were (outdated
// until their text is back). It reports whether any changed.
func (r *Repo) reanchor(st *State, p string, c *anchor.Content) bool {
	changed := false
	for _, l := range r.liveLocations(st) {
		if l.Path() != p || l.Selector == nil {
			continue
		}
		f, ok := anchor.Find(l.Selector, c)
		if !ok {
			continue
		}
		var sel *anchor.Selector
		switch l.Selector.Type {
		case anchor.TypeLines:
			sel, _ = anchor.Lines(c.Lines, true, p, f.Start, f.End)
		case anchor.TypeTextQuote:
			if q, err := anchor.QuoteAt(c.Text, l.Selector.Quote.Exact, utf8.RuneCountInString(c.Text[:f.From])); err == nil {
				sel = &anchor.Selector{Type: anchor.TypeTextQuote, Quote: q}
			}
		}
		if sel != nil && !reflect.DeepEqual(sel, l.Selector) {
			l.Selector = sel
			changed = true
		}
	}
	return changed
}

// SaveFile replaces a working-tree file's text, if the file is still the one the editor opened:
// ifMatch is the blob id it had then (FileContent.Hash), or "*" for whatever is there now.
// Comments on the file are re-anchored to the new text. It returns the content it wrote.
func (r *Repo) SaveFile(p, ifMatch, text string) (*FileContent, error) {
	p, err := workspace.Clean(p)
	if err != nil {
		return nil, err
	}
	if ifMatch == "" {
		return nil, errors.New("If-Match is required: the hash of the file as it was opened, or *")
	}
	if len(text) > MaxFileSize {
		return nil, fmt.Errorf("%w (the limit is %d bytes)", ErrNotEditable, MaxFileSize)
	}
	check := r.rule().Check
	err = r.Store.Modify(func(st *State) (bool, error) {
		data, size, err := r.WS.ReadFileChecked(p, MaxFileSize, check)
		if err != nil {
			return false, err
		}
		if data == nil && size > MaxFileSize {
			return false, ErrNotEditable
		}
		// A file changed since it was opened is a conflict first, even if it is now one the
		// editor doesn't open: the editor offers to reload it, and an overwrite is refused below.
		if now := blobID(data); ifMatch != "*" && now != ifMatch {
			return false, &ConflictError{Hash: now}
		}
		if !editableText(data) {
			return false, ErrNotEditable
		}
		if err := r.WS.WriteFile(p, []byte(text), check); err != nil {
			return false, err
		}
		return r.reanchor(st, p, anchor.NewContent(text)), nil
	})
	if err != nil {
		return nil, err
	}
	// What this save wrote, not a reread: another write may land once the lock is released, and
	// its hash paired with this text would let the editor's next save overwrite it unseen.
	return fileContent(p, "", []byte(text), int64(len(text))), nil
}

// CreateFile makes a new working-tree file (and the folders on the way) with text in it.
func (r *Repo) CreateFile(p, text string) (string, error) {
	p, err := workspace.Clean(p)
	if err != nil {
		return "", err
	}
	if len(text) > MaxFileSize {
		return "", fmt.Errorf("%w (the limit is %d bytes)", ErrNotEditable, MaxFileSize)
	}
	return p, r.WS.CreateFile(p, []byte(text), r.rule().Check)
}

// Mkdir makes a working-tree folder (and the folders on the way).
func (r *Repo) Mkdir(p string) (string, error) {
	p, err := workspace.Clean(p)
	if err != nil {
		return "", err
	}
	return p, r.WS.Mkdir(p, r.rule().Check)
}

// Rename renames or moves a file or folder, and takes the comments on it (on what is in it) to
// the new path.
func (r *Repo) Rename(from, to string) (string, error) {
	from, err := workspace.Clean(from)
	if err != nil {
		return "", err
	}
	if to, err = workspace.Clean(to); err != nil {
		return "", err
	}
	err = r.Store.Modify(func(st *State) (bool, error) {
		if err := r.WS.Rename(from, to, r.rule().Check); err != nil {
			return false, err
		}
		changed := false
		for _, l := range r.liveLocations(st) {
			if p := l.Path(); p == from || strings.HasPrefix(p, from+"/") {
				l.Target.Path = to + p[len(from):]
				changed = true
			}
		}
		return changed, nil
	})
	return to, err
}

// Copy copies a file or folder (with everything in it). With rename, a taken name is not an
// error: the copy is named "name (copy).ext", "name (copy 2).ext" and so on. It returns the
// copy's path.
func (r *Repo) Copy(from, to string, rename bool) (string, error) {
	from, err := workspace.Clean(from)
	if err != nil {
		return "", err
	}
	if to, err = workspace.Clean(to); err != nil {
		return "", err
	}
	check := r.rule().Check
	if !rename {
		return to, r.WS.Copy(from, to, check)
	}
	dir, name := path.Split(to)
	stem, ext := name, ""
	if fi, err := r.WS.Lstat(from); err == nil && !fi.IsDir() {
		if i := strings.LastIndex(name, "."); i > 0 {
			stem, ext = name[:i], name[i:]
		}
	}
	for n := 1; n <= 100; n++ {
		try := to
		switch {
		case n == 2:
			try = dir + stem + " (copy)" + ext
		case n > 2:
			try = dir + fmt.Sprintf("%s (copy %d)%s", stem, n-1, ext)
		}
		err := r.WS.Copy(from, try, check)
		if !errors.Is(err, fs.ErrExist) {
			return try, err
		}
	}
	return "", fmt.Errorf("%w: %s and 99 copies of it", fs.ErrExist, to)
}

// TrashItem is a deleted file or folder waiting in the trash (<state dir>/trash/<id>/, where
// meta.json is this and entry is what was deleted) until it is restored or clean empties it.
type TrashItem struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	Dir       bool   `json:"dir"`
	DeletedAt string `json:"deleted_at"`
}

var trashID = regexp.MustCompile(`^[0-9]{20}-[0-9a-f]{6}$`)

func (r *Repo) trashEntry(id string) string { return filepath.Join(r.Store.TrashDir(), id) }

// Delete moves a file or folder to the trash. A symlink is moved, never what it leads to. The
// comments on it are outdated while it is gone.
func (r *Repo) Delete(p string) (*TrashItem, error) {
	p, err := workspace.Clean(p)
	if err != nil {
		return nil, err
	}
	check := r.rule().Check
	if err := check(p); err != nil {
		return nil, err
	}
	fi, err := r.WS.Lstat(p)
	if err != nil {
		return nil, err
	}
	var b [3]byte
	rand.Read(b[:])
	item := &TrashItem{ID: fmt.Sprintf("%020d-%s", time.Now().UnixNano(), hex.EncodeToString(b[:])), Path: p, Dir: fi.IsDir(), DeletedAt: Now()}
	dir := r.trashEntry(item.ID)
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return nil, err
	}
	meta, err := json.MarshalIndent(item, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "meta.json"), meta, 0o666)
	}
	if err == nil {
		err = r.WS.MoveOut(p, filepath.Join(dir, "entry"), check)
	}
	if err != nil {
		// A complete copy whose original is partly removed stays in the trash, to be restored
		// once what is left of the original is out of the way.
		if !errors.Is(err, workspace.ErrPartlyMoved) {
			os.RemoveAll(dir)
		}
		return nil, err
	}
	return item, nil
}

func (r *Repo) readTrash(id string) (*TrashItem, error) {
	if !trashID.MatchString(id) {
		return nil, fmt.Errorf("%w: no trash item %q", workspace.ErrInvalidPath, id)
	}
	data, err := os.ReadFile(filepath.Join(r.trashEntry(id), "meta.json"))
	if err != nil {
		return nil, err
	}
	var item TrashItem
	if err := json.Unmarshal(data, &item); err != nil {
		return nil, fmt.Errorf("trash item %s: %v", id, err)
	}
	item.ID = id
	return &item, nil
}

// Restore puts a trashed file or folder back where it was (making the folders on the way). It is
// an error (fs.ErrExist) when something has taken its place since. Its comments come back with
// it.
func (r *Repo) Restore(id string) (*TrashItem, error) {
	item, err := r.readTrash(id)
	if err != nil {
		return nil, err
	}
	if err := r.WS.MoveIn(filepath.Join(r.trashEntry(id), "entry"), item.Path, r.rule().Check); err != nil {
		return nil, err
	}
	return item, os.RemoveAll(r.trashEntry(id))
}

// Trash lists the trash, the latest deleted first.
func (r *Repo) Trash() ([]TrashItem, error) {
	names, err := os.ReadDir(r.Store.TrashDir())
	if errors.Is(err, fs.ErrNotExist) {
		return []TrashItem{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []TrashItem{}
	for _, n := range names {
		if item, err := r.readTrash(n.Name()); err == nil {
			out = append(out, *item)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

// EmptyTrash deletes everything in the trash for good (with dryRun, only counts it) and returns
// how many items there were.
func (r *Repo) EmptyTrash(dryRun bool) (int, error) {
	names, err := os.ReadDir(r.Store.TrashDir())
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil || dryRun {
		return len(names), err
	}
	return len(names), os.RemoveAll(r.Store.TrashDir())
}

// FileVersion is what a working-tree file is now, for the page to tell that it changed on disk:
// its blob id (FileContent.Hash), its size when it is too large to read (over readLimit), ""
// when it can't be read (it is gone, or not shown).
func (r *Repo) FileVersion(p string) string {
	p, err := workspace.Clean(p)
	if err != nil {
		return ""
	}
	data, size, err := r.WS.ReadFileChecked(p, readLimit(p), r.rule().Check)
	switch {
	case err != nil:
		return ""
	case data == nil && size > readLimit(p):
		return fmt.Sprintf("size:%d", size)
	}
	return blobID(data)
}
