// Package workspace is the directory under review. Today that is always a git worktree; the
// interface leaves room for plain directories, where Git returns nil.
package workspace

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kouui/local-review/internal/git"
)

// Workspace is the tree a review looks at.
type Workspace interface {
	// Root is the absolute path of the top-level directory.
	Root() string
	// ReadFile reads a file by its slash-separated path relative to Root. Paths that leave the
	// root are refused, and so is anything but a regular file.
	ReadFile(rel string) ([]byte, error)
	// ReadFileLimit is ReadFile for a file that may be too big to load: it returns the file's
	// size, and its content only when the size is at most limit (nil otherwise).
	ReadFileLimit(rel string, limit int64) (data []byte, size int64, err error)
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

func (w *gitWorkspace) ReadFile(rel string) ([]byte, error) {
	data, _, err := w.ReadFileLimit(rel, -1)
	return data, err
}

// ReadFileLimit opens the file through an os.Root, so a symlink inside the worktree that points
// outside it (to ~/.ssh/id_rsa, say) is refused rather than followed; links that stay inside the
// worktree still work. Only regular files are read: opening a named pipe would block. A negative
// limit means no limit.
func (w *gitWorkspace) ReadFileLimit(rel string, limit int64) ([]byte, int64, error) {
	if _, err := Resolve(w.repo.Root, rel); err != nil {
		return nil, 0, err
	}
	root, err := os.OpenRoot(w.repo.Root)
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	name := filepath.FromSlash(rel)
	if fi, err := root.Stat(name); err != nil {
		return nil, 0, err
	} else if !fi.Mode().IsRegular() {
		return nil, 0, ErrNotFile
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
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
