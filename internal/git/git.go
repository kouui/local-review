// Package git runs git for a worktree: revisions, working-tree snapshots and file contents.
package git

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/kouui/local-review/internal/textutil"
)

// EmptyTree is the object id of git's empty tree, the "before" of a root commit.
const EmptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// Run runs `git -c core.quotePath=false <args>` in dir and returns its stdout. A non-zero exit
// is an error carrying git's stderr.
func Run(dir string, env []string, args ...string) (string, error) {
	out, stderr, err := run(dir, env, args...)
	if err != nil {
		msg := textutil.Strip(textutil.DecodeUTF8(stderr))
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			msg = err.Error()
		}
		return out, fmt.Errorf("git %s failed: %s", strings.Join(args, " "), msg)
	}
	return out, nil
}

func run(dir string, env []string, args ...string) (string, []byte, error) {
	cmd := exec.Command("git", append([]string{"-c", "core.quotePath=false"}, args...)...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return textutil.DecodeUTF8(stdout.Bytes()), stderr.Bytes(), err
}

// Repo is a git worktree.
type Repo struct {
	Root   string // top level of the worktree
	GitDir string // absolute git dir of the worktree (per worktree, not the common dir)
}

// Open finds the worktree containing path.
func Open(path string) (*Repo, error) {
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("not a directory: %s", path)
	}
	root, err := Run(path, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	r := &Repo{Root: textutil.Strip(root)}
	gitDir, err := r.Run("rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	r.GitDir = textutil.Strip(gitDir)
	return r, nil
}

// Run runs git in the worktree root; a failure is an error.
func (r *Repo) Run(args ...string) (string, error) { return Run(r.Root, nil, args...) }

// Try runs git in the worktree root and returns its stdout whether or not it succeeded.
func (r *Repo) Try(args ...string) string {
	out, _, _ := run(r.Root, nil, args...)
	return out
}

// Rev resolves ref to a commit id, or "" when it doesn't name a commit.
func (r *Repo) Rev(ref string) string {
	if strings.HasPrefix(ref, "-") {
		return ""
	}
	return textutil.Strip(r.Try("rev-parse", "--verify", "--quiet", ref+"^{commit}"))
}

// Object resolves a user-supplied revision to a full object id, or "" when it names nothing.
// Revisions that look like options are refused.
func (r *Repo) Object(rev string) string {
	if rev == "" || strings.HasPrefix(rev, "-") {
		return ""
	}
	return textutil.Strip(r.Try("rev-parse", "--verify", "--quiet", rev))
}

// Head is the commit checked out, or "" on an unborn branch.
func (r *Repo) Head() string { return r.Rev("HEAD") }

// Branch is the checked-out branch's short name ("HEAD" when detached).
func (r *Repo) Branch() string { return textutil.Strip(r.Try("rev-parse", "--abbrev-ref", "HEAD")) }

// DefaultBase guesses the branch a review compares against.
func (r *Repo) DefaultBase() string {
	if ref := textutil.Strip(r.Try("symbolic-ref", "--short", "refs/remotes/origin/HEAD")); ref != "" {
		return ref
	}
	for _, cand := range []string{"origin/develop", "origin/main", "origin/master", "develop", "main", "master"} {
		if r.Rev(cand) != "" {
			return cand
		}
	}
	return "HEAD"
}

// SnapshotTree writes the working tree as it is right now, untracked (non-ignored) files
// included, as a tree object. It uses a throwaway copy of the index, so the real index, stash
// and refs are untouched.
func (r *Repo) SnapshotTree() (string, error) {
	index, err := r.Run("rev-parse", "--git-path", "index")
	if err != nil {
		return "", err
	}
	index = textutil.Strip(index)
	if !filepath.IsAbs(index) {
		index = filepath.Join(r.Root, index)
	}
	tmp, err := os.CreateTemp("", "local-review-index-")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)
	if data, err := os.ReadFile(index); err == nil {
		if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
			return "", err
		}
		// Keep the index's own mtime: git trusts the cached stat data of a file that is older
		// than the index, so a fresh copy would hide a same-size edit made in the same second
		// as the last index write ("racy git").
		if fi, err := os.Stat(index); err == nil {
			os.Chtimes(tmpPath, fi.ModTime(), fi.ModTime())
		}
	} else {
		os.Remove(tmpPath)
	}
	env := []string{"GIT_INDEX_FILE=" + tmpPath}
	if _, err := Run(r.Root, env, "add", "-A"); err != nil {
		return "", err
	}
	tree, err := Run(r.Root, env, "write-tree")
	return textutil.Strip(tree), err
}

// PinSnapshot wraps a snapshot tree in a commit under refs/local-review/<name> so gc keeps it.
func (r *Repo) PinSnapshot(tree, name string) (string, error) {
	args := []string{"commit-tree", tree}
	if head := r.Head(); head != "" {
		args = append(args, "-p", head)
	}
	args = append(args, "-m", "local-review snapshot")
	commit, err := r.Run(args...)
	if err != nil {
		return "", err
	}
	commit = textutil.Strip(commit)
	if _, err := r.Run("update-ref", "refs/local-review/"+name, commit); err != nil {
		return "", err
	}
	return commit, nil
}

// RevFileLines is a file's lines at a revision, or ok=false when it doesn't exist there. The
// revision is verified first, so a caller can pass one straight from a request.
func (r *Repo) RevFileLines(rev, path string) (lines []string, ok bool) {
	tree := r.Object(rev + "^{tree}")
	if tree == "" {
		return nil, false
	}
	out, _, err := run(r.Root, nil, "show", tree+":"+path)
	if err != nil {
		return nil, false
	}
	return textutil.SplitLines(out), true
}
