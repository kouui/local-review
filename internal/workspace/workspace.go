// Package workspace is the directory under review. Today that is always a git worktree; the
// interface leaves room for plain directories, where Git returns nil.
package workspace

import (
	"errors"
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
	// root are refused.
	ReadFile(rel string) ([]byte, error)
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

func (w *gitWorkspace) ReadFile(rel string) ([]byte, error) {
	full, err := Resolve(w.repo.Root, rel)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(full)
}

// Resolve joins a relative path to root, refusing absolute paths and ones that climb out of it.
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
