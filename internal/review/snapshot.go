package review

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/kouui/local-review/internal/textutil"
)

// MaxFileSize is the largest file the snapshot viewer loads; bigger ones are listed but not shown.
const MaxFileSize = 2 << 20

// Tree is the file list of a snapshot: the working tree (Rev "") or a commit.
type Tree struct {
	Rev    string   `json:"rev"`
	Commit *string  `json:"commit"` // the commit Rev resolved to; nil for the working tree
	Files  []string `json:"files"`
}

// SnapshotTree lists the files at rev, or in the working tree when rev is "".
func (r *Repo) SnapshotTree(rev string) (*Tree, error) {
	if rev == "" {
		files, err := r.Git.WorkingFiles()
		if err != nil {
			return nil, err
		}
		return &Tree{Files: files}, nil
	}
	files, err := r.Git.TreeFiles(rev)
	if err != nil {
		return nil, err
	}
	sha := r.Git.Rev(rev)
	return &Tree{Rev: rev, Commit: &sha, Files: files}, nil
}

// FileContent is one file of a snapshot. Text is nil for a binary file and for one bigger than
// MaxFileSize.
type FileContent struct {
	Path     string  `json:"path"`
	Rev      string  `json:"rev"`
	Size     int64   `json:"size"`
	Binary   bool    `json:"binary"`
	TooLarge bool    `json:"too_large"`
	Text     *string `json:"text"`
}

// cleanPath accepts a slash-separated path relative to the repository root, as git lists it.
func cleanPath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") ||
		strings.ContainsRune(p, 0) || strings.Contains(p, "\\") {
		return fmt.Errorf("invalid path: %s", p)
	}
	return nil
}

// IsBinary is git's heuristic: a NUL byte in the first 8000 bytes.
func IsBinary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0
}

// SnapshotFile reads a file at rev, or from the working tree when rev is "". Working-tree reads
// go through the workspace, which refuses paths and symlinks that leave the worktree.
func (r *Repo) SnapshotFile(p, rev string) (*FileContent, error) {
	if err := cleanPath(p); err != nil {
		return nil, err
	}
	var data []byte
	var size int64
	if rev == "" {
		var err error
		data, size, err = r.WS.ReadFileLimit(p, MaxFileSize)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("no such file: %s", p)
		}
		if err != nil {
			return nil, err
		}
	} else {
		var ok bool
		var err error
		data, size, ok, err = r.Git.RevFile(rev, p, MaxFileSize)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("no such file at %s: %s", rev, p)
		}
	}
	out := &FileContent{Path: p, Rev: rev, Size: size}
	switch {
	case data == nil && size > MaxFileSize:
		out.TooLarge = true
	case IsBinary(data):
		out.Binary = true
	default:
		text := textutil.DecodeUTF8(data)
		out.Text = &text
	}
	return out, nil
}

// Revs is what the UI offers when picking a revision: branches, tags and recent commits.
type Revs struct {
	Head     string   `json:"head"`
	Branch   string   `json:"branch"`
	Branches []string `json:"branches"`
	Tags     []string `json:"tags"`
	Commits  []Commit `json:"commits"`
}

// RecentRevs lists local and remote branches, tags (newest first) and the last 50 commits on HEAD.
func (r *Repo) RecentRevs() (*Revs, error) {
	out := &Revs{Head: r.Git.Head(), Branch: r.Git.Branch(), Branches: []string{}, Tags: []string{}, Commits: []Commit{}}
	for _, ln := range strings.Split(r.Git.Try("for-each-ref", "--format=%(refname:short)", "refs/heads", "refs/remotes"), "\n") {
		if ln != "" && !strings.HasSuffix(ln, "/HEAD") && ln != "origin" {
			out.Branches = append(out.Branches, ln)
		}
	}
	for _, ln := range strings.Split(r.Git.Try("for-each-ref", "--sort=-creatordate", "--count=100", "--format=%(refname:short)", "refs/tags"), "\n") {
		if ln != "" {
			out.Tags = append(out.Tags, ln)
		}
	}
	if out.Head == "" {
		return out, nil
	}
	log, err := r.Git.Run("log", "-50", "--format=%H%x00%h%x00%s", "HEAD", "--")
	if err != nil {
		return nil, err
	}
	for _, ln := range strings.Split(log, "\n") {
		if f := strings.SplitN(ln, "\x00", 3); len(f) == 3 {
			out.Commits = append(out.Commits, Commit{SHA: f[0], Short: f[1], Subject: f[2]})
		}
	}
	return out, nil
}
