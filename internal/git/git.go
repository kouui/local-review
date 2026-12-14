// Package git runs git for a worktree: revisions, working-tree snapshots and file contents.
package git

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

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

// started counts the git processes run, for Started.
var started atomic.Int64

// Started is how many git processes this program has started so far: tests use it to check
// how many a piece of work takes.
func Started() int64 { return started.Load() }

// command is `git -c core.quotePath=false <args>`, to run in dir. Every git process is started
// from one, so Started counts them all.
func command(dir string, args ...string) *exec.Cmd {
	started.Add(1)
	cmd := exec.Command("git", append([]string{"-c", "core.quotePath=false"}, args...)...)
	cmd.Dir = dir
	return cmd
}

func run(dir string, env []string, args ...string) (string, []byte, error) {
	cmd := command(dir, args...)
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

// RevFileText is a file's content at a revision, decoded as UTF-8, or ok=false when it doesn't
// exist there. The revision is verified first, so a caller can pass one straight from a request.
func (r *Repo) RevFileText(rev, path string) (text string, ok bool) {
	tree := r.Object(rev + "^{tree}")
	if tree == "" {
		return "", false
	}
	out, _, err := run(r.Root, nil, "show", tree+":"+path)
	if err != nil {
		return "", false
	}
	return out, true
}

// runBytes runs git in the worktree root and returns its raw stdout.
func (r *Repo) runBytes(args ...string) ([]byte, error) {
	cmd := command(r.Root, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s failed: %s", strings.Join(args, " "), textutil.Strip(textutil.DecodeUTF8(stderr.Bytes())))
	}
	return stdout.Bytes(), nil
}

func splitZ(out []byte) []string {
	var names []string
	for _, b := range bytes.Split(out, []byte{0}) {
		if len(b) > 0 {
			names = append(names, textutil.DecodeUTF8(b))
		}
	}
	return names
}

// ErrUnknownRev is returned for a revision that names no commit.
var ErrUnknownRev = errors.New("unknown revision")

// TreeFiles lists the files (blobs and symlinks, not submodules) in a commit's tree, in git's
// order. The revision is verified first, so a caller can pass one straight from a request.
func (r *Repo) TreeFiles(rev string) ([]string, error) {
	sha := r.Rev(rev)
	if sha == "" {
		return nil, fmt.Errorf("%w: %s", ErrUnknownRev, rev)
	}
	out, err := r.runBytes("ls-tree", "-r", "-z", "--full-tree", sha)
	if err != nil {
		return nil, err
	}
	files := []string{}
	for _, entry := range splitZ(out) {
		meta, name, ok := strings.Cut(entry, "\t")
		if f := strings.Fields(meta); ok && len(f) == 3 && f[1] == "blob" {
			files = append(files, name)
		}
	}
	return files, nil
}

// WorkingFiles lists the working tree's files the way a snapshot sees them: tracked and
// untracked, minus ignored ones (git ls-files -co --exclude-standard), sorted, without files
// deleted from disk and without submodule directories.
func (r *Repo) WorkingFiles() ([]string, error) {
	out, err := r.runBytes("ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	names := splitZ(out)
	sort.Strings(names)
	files := []string{}
	for i, name := range names {
		if i > 0 && names[i-1] == name {
			continue // a conflicted file has one index entry per stage
		}
		if fi, err := os.Lstat(filepath.Join(r.Root, filepath.FromSlash(name))); err != nil || fi.IsDir() {
			continue
		}
		files = append(files, name)
	}
	return files, nil
}

// RevFile reads a file at a revision. It returns the blob's size, and its content only when the
// size is at most limit (nil otherwise); ok is false when the revision has no such file. The
// revision is verified first, so a caller can pass one straight from a request.
func (r *Repo) RevFile(rev, path string, limit int64) (data []byte, size int64, ok bool, err error) {
	sha := r.Rev(rev)
	if sha == "" {
		return nil, 0, false, fmt.Errorf("%w: %s", ErrUnknownRev, rev)
	}
	spec := sha + ":" + path
	if textutil.Strip(r.Try("cat-file", "-t", spec)) != "blob" {
		return nil, 0, false, nil
	}
	s, err := r.Run("cat-file", "-s", spec)
	if err != nil {
		return nil, 0, false, err
	}
	if size, err = strconv.ParseInt(textutil.Strip(s), 10, 64); err != nil {
		return nil, 0, false, err
	}
	if size > limit {
		return nil, size, true, nil
	}
	data, err = r.runBytes("cat-file", "blob", spec)
	return data, size, err == nil, err
}

// Ignored reports whether git ignores a working-tree path (a tracked file never is).
func (r *Repo) Ignored(path string) bool {
	_, _, err := run(r.Root, nil, "check-ignore", "-q", "--", path)
	return err == nil
}

// UntrackedDirs lists the directories git shows as untracked as a whole (git ls-files -o
// --directory --exclude-standard), without their trailing slash: new directories, empty ones
// among them, which WorkingFiles can't show as it lists files only.
func (r *Repo) UntrackedDirs() ([]string, error) {
	out, err := r.runBytes("ls-files", "-z", "--others", "--directory", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	dirs := []string{}
	for _, name := range splitZ(out) {
		if strings.HasSuffix(name, "/") {
			dirs = append(dirs, strings.TrimSuffix(name, "/"))
		}
	}
	sort.Strings(dirs)
	return dirs, nil
}

// IgnoredOf is which of paths git ignores (git check-ignore --stdin), in one run.
func (r *Repo) IgnoredOf(paths []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(paths) == 0 {
		return out, nil
	}
	cmd := command(r.Root, "check-ignore", "-z", "--stdin")
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\x00") + "\x00")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		// Exit status 1 is "none of them is ignored".
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
			return nil, fmt.Errorf("git check-ignore failed: %s", textutil.Strip(textutil.DecodeUTF8(stderr.Bytes())))
		}
	}
	for _, p := range splitZ(stdout.Bytes()) {
		out[p] = true
	}
	return out, nil
}

// IgnoredEntries lists what git ignores in the working tree (git status --ignored=matching): each
// ignored file, and each folder an ignore rule matches as a whole, once and without what is in
// it, so a folder like node_modules costs one entry. Both are sorted, folders without their
// trailing slash.
func (r *Repo) IgnoredEntries() (files, dirs []string, err error) {
	// No optional locks: status would otherwise refresh the index, and its lock could make a git
	// command run meanwhile (by the agent) fail.
	out, err := r.runBytes("--no-optional-locks", "status", "--porcelain=v1", "-z", "--ignored=matching", "--untracked-files=all",
		"--no-renames", "--ignore-submodules=all")
	if err != nil {
		return nil, nil, err
	}
	files, dirs = []string{}, []string{}
	for _, entry := range splitZ(out) {
		name, ok := strings.CutPrefix(entry, "!! ")
		if !ok {
			continue
		}
		if d, ok := strings.CutSuffix(name, "/"); ok {
			dirs = append(dirs, d)
		} else {
			files = append(files, name)
		}
	}
	sort.Strings(files)
	sort.Strings(dirs)
	return files, dirs, nil
}
