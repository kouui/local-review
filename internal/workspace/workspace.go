// Package workspace is the directory under review. Today that is always a git worktree; the
// interface leaves room for plain directories, where Git returns nil.
package workspace

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kouui/local-review/internal/git"
)

// Workspace is the tree a review looks at.
type Workspace interface {
	// Root is the absolute path of the top-level directory.
	Root() string
	// ReadFile reads a file by its slash-separated path relative to Root. Paths that leave the
	// root are refused, and so is anything but a regular file, and what Denied refuses (in .git,
	// secret-looking), as named or where its symlinks lead.
	ReadFile(rel string) ([]byte, error)
	// ReadFileLimit is ReadFile for a file that may be too big to load: it returns the file's
	// size, and its content only when the size is at most limit (nil otherwise).
	ReadFileLimit(rel string, limit int64) (data []byte, size int64, err error)
	// ReadFileChecked is ReadFileLimit for a file that must pass check first. check gets rel, and
	// the path of the file that is opened, relative to Root with symlinks resolved, when the
	// links in rel lead elsewhere. An error from check refuses the read.
	ReadFileChecked(rel string, limit int64, check Check) (data []byte, size int64, err error)
	// ReadDir lists the entries of a folder (rel, "" for the root), at most limit of them (more
	// says the folder has more), leaving out what Denied refuses. The folder, as named and where
	// its links lead, must pass check. Symlinks are listed as files, as git lists them.
	ReadDir(rel string, limit int, check Check) (entries []DirEntry, more bool, err error)

	// Hidden and HiddenEntries are what the workspace hides unless hidden paths are shown (see
	// visible.go): which of paths it hides, and all hidden files and the folders hidden as a
	// whole (without what is in them).
	Hidden(paths []string) (map[string]bool, error)
	HiddenEntries() (files, dirs []string, err error)
	// RealPath is rel with its symlinks resolved, relative to Root; ErrOutside when it leads out.
	RealPath(rel string) (string, error)

	// The file operations (see fs.go). Paths are checked by Clean and on disk: they are refused
	// with ErrInvalidPath, ErrOutside, ErrGitDir or ErrSecret, by check (nil for none) as named
	// and where the folders on their way lead, fs.ErrExist when what they would make is there
	// already, and fs.ErrNotExist when what they work on is not.

	// Lstat describes the entry at rel, not following a symlink at its end.
	Lstat(rel string) (fs.FileInfo, error)
	// CreateFile makes a new file (and missing directories on the way).
	CreateFile(rel string, data []byte, check Check) error
	// WriteFile replaces an existing file's content.
	WriteFile(rel string, data []byte, check Check) error
	// Mkdir makes a directory (and missing ones on the way).
	Mkdir(rel string, check Check) error
	// Rename renames or moves an entry; Copy copies one (a directory with what is in it).
	Rename(from, to string, check Check) error
	Copy(from, to string, check Check) error
	// MoveOut moves an entry out to an absolute path (to the trash); MoveIn moves one back.
	MoveOut(rel, dst string, check Check) error
	MoveIn(src, rel string, check Check) error

	// Git is the worktree's git capability, or nil for a directory without git.
	Git() *git.Repo
}

// ErrOutside is returned for a path that would leave the workspace root.
var ErrOutside = errors.New("path is outside the workspace")

// Open opens the workspace containing path. Only git worktrees are supported for now.
func Open(path string) (Workspace, error) {
	repo, err := git.Open(path)
	if err != nil {
		return nil, err
	}
	return &gitWorkspace{repo: repo}, nil
}

type gitWorkspace struct{ repo *git.Repo }

func (w *gitWorkspace) Root() string   { return w.repo.Root }
func (w *gitWorkspace) Git() *git.Repo { return w.repo }

// ErrNotFile is returned for a path that names a directory, device, pipe or socket.
var ErrNotFile = errors.New("not a regular file")

// ErrChanged is returned by ReadFileChecked when the file checked is not the file opened: a link
// on the way to it changed in between.
var ErrChanged = errors.New("the file changed while it was read")

func (w *gitWorkspace) ReadFile(rel string) ([]byte, error) {
	data, _, err := w.ReadFileLimit(rel, -1)
	return data, err
}

// ReadFileLimit opens the file through an os.Root, so a symlink inside the worktree that points
// outside it (to ~/.ssh/id_rsa, say) is refused rather than followed; links that stay inside the
// worktree still work. Only regular files are read: opening a named pipe would block. A negative
// limit means no limit.
func (w *gitWorkspace) ReadFileLimit(rel string, limit int64) ([]byte, int64, error) {
	return w.ReadFileChecked(rel, limit, nil)
}

// ReadFileChecked resolves rel's symlinks and checks where they lead (Denied, then check), then
// opens that resolved path refusing any symlink on the way (openNoLinks): a link put in after the
// check, at the file or at a directory above it, can't make it check one file and read another.
func (w *gitWorkspace) ReadFileChecked(rel string, limit int64, check Check) ([]byte, int64, error) {
	if _, err := Resolve(w.repo.Root, rel); err != nil {
		return nil, 0, err
	}
	if err := Denied(rel); err != nil {
		return nil, 0, err
	}
	root, err := os.OpenRoot(w.repo.Root)
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	// Through the root first: a link that leads out is refused as such, before resolving it
	// could tell whether something is there.
	if _, err := root.Stat(filepath.FromSlash(rel)); err != nil {
		return nil, 0, err
	}
	real, err := w.realPath(rel)
	if err != nil {
		return nil, 0, err
	}
	if err := denied(rel, real, check); err != nil {
		return nil, 0, err
	}
	f, fi, err := openNoLinks(root, real)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	if !fi.Mode().IsRegular() {
		return nil, 0, ErrNotFile
	}
	if limit >= 0 && fi.Size() > limit {
		return nil, fi.Size(), nil
	}
	var r io.Reader = f
	if limit >= 0 {
		// The file may have grown since the Stat: never read more than limit+1 bytes.
		r = io.LimitReader(f, limit+1)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, 0, err
	}
	if limit >= 0 && int64(len(data)) > limit {
		return nil, int64(len(data)), nil
	}
	return data, int64(len(data)), nil
}

// DirEntry is an entry of a folder: its name, and whether it is a folder (a symlink is not).
type DirEntry struct {
	Name string
	Dir  bool
}

// ReadDir resolves the folder's symlinks and checks where they lead, then opens it refusing
// links on the way (as reads do) and reads at most limit+1 names: a folder like node_modules is
// never read whole.
func (w *gitWorkspace) ReadDir(rel string, limit int, check Check) ([]DirEntry, bool, error) {
	rootReal, err := w.realRoot()
	if err != nil {
		return nil, false, err
	}
	root, err := os.OpenRoot(rootReal)
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	real := ""
	if rel != "" {
		c, err := Clean(rel)
		if err != nil {
			return nil, false, err
		}
		// Through the root first, as ReadFileChecked does.
		if _, err := root.Stat(filepath.FromSlash(c)); err != nil {
			return nil, false, err
		}
		if real, err = w.realPath(c); err != nil {
			return nil, false, err
		}
		if err := denied(c, real, check); err != nil {
			return nil, false, err
		}
		rel = c
	}
	dir, err := openDir(root, real)
	if err != nil {
		return nil, false, err
	}
	defer dir.Close()
	d, err := dir.Open(".")
	if err != nil {
		return nil, false, err
	}
	defer d.Close()
	list, err := d.ReadDir(limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, err
	}
	more := len(list) > limit
	out := []DirEntry{}
	for _, e := range list[:min(len(list), limit)] {
		if Denied(childPath(rel, e.Name())) != nil {
			continue
		}
		switch t := e.Type(); {
		case t.IsDir():
			out = append(out, DirEntry{Name: e.Name(), Dir: true})
		case t.IsRegular() || t&fs.ModeSymlink != 0:
			out = append(out, DirEntry{Name: e.Name()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, more, nil
}

// openNoLinks opens a regular file by a path with no symlinks in it, from the root, one name at
// a time: each directory is opened as a root of its own, and each name opened must be what the
// directory it is in has under that name (os.Root.Lstat, which doesn't follow it) and not a
// link. Each step goes from a directory already checked, so a link put in anywhere on the way,
// before or after the open, is refused (ErrChanged) rather than followed. Only os.Root is
// needed, so it works wherever os.Root does.
func openNoLinks(root *os.Root, real string) (*os.File, os.FileInfo, error) {
	parts := strings.Split(real, "/")
	dir := root
	defer func() {
		if dir != root {
			dir.Close()
		}
	}()
	for _, part := range parts[:len(parts)-1] {
		sub, err := dir.OpenRoot(part)
		if err != nil {
			return nil, nil, err
		}
		d, err := sub.Open(".")
		if err != nil {
			sub.Close()
			return nil, nil, err
		}
		opened, err := d.Stat()
		d.Close()
		if err == nil {
			err = sameNoLink(dir, part, opened)
		}
		if err != nil {
			sub.Close()
			return nil, nil, err
		}
		if dir != root {
			dir.Close()
		}
		dir = sub
	}
	last := parts[len(parts)-1]
	// Not a named pipe or a device: opening one could block.
	if li, err := dir.Lstat(last); err != nil {
		return nil, nil, err
	} else if li.Mode()&os.ModeSymlink == 0 && !li.Mode().IsRegular() {
		return nil, nil, ErrNotFile
	}
	f, err := dir.Open(last)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err == nil {
		err = sameNoLink(dir, last, fi)
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, fi, nil
}

// sameNoLink checks that what dir has under name is not a symlink, and is the file opened.
func sameNoLink(dir *os.Root, name string, opened os.FileInfo) error {
	li, err := dir.Lstat(name)
	if err != nil {
		return err
	}
	if li.Mode()&os.ModeSymlink != 0 || !os.SameFile(li, opened) {
		return ErrChanged
	}
	return nil
}

func (w *gitWorkspace) RealPath(rel string) (string, error) { return w.realPath(rel) }

// realPath is rel with its symlinks resolved, relative to the root and slash-separated.
func (w *gitWorkspace) realPath(rel string) (string, error) {
	root, err := filepath.EvalSymlinks(w.repo.Root)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(filepath.Join(w.repo.Root, filepath.FromSlash(rel)))
	if err != nil {
		return "", err
	}
	r, err := filepath.Rel(root, real)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", ErrOutside
	}
	return filepath.ToSlash(r), nil
}

// Resolve joins a relative path to root, refusing absolute paths and ones that climb out of it.
// The check is lexical only: it does not see symlinks, so reads go through ReadFile.
func Resolve(root, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") {
		return "", ErrOutside
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", ErrOutside
	}
	return filepath.Join(root, clean), nil
}
