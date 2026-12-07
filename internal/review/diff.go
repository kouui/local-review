package review

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/kouui/local-review/internal/git"
	"github.com/kouui/local-review/internal/textutil"
	"github.com/kouui/local-review/internal/workspace"
)

// Phase is one branch of a stacked-PR series; its parent is the branch below it.
type Phase struct {
	Tier   string `json:"tier"`
	Branch string `json:"branch"`
	Title  string `json:"title"`
	Parent string `json:"parent"`
}

// Stack is a push-stack `stack.conf`.
type Stack struct {
	Trunk  string
	Phases []Phase
}

var inlineComment = regexp.MustCompile(`[\t\n\v\f\r \x1c-\x1f\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}]+#.*$`)

// LoadStack reads a push-stack `stack.conf` (default <root>/stack.conf): `key = value` settings
// plus `tier | branch | title` rows in stack order. Each branch's parent is the row above it;
// the first row's parent is `trunk`. It returns nil without a file or without rows.
func (r *Repo) LoadStack(path string) (*Stack, error) {
	if path == "" {
		path = filepath.Join(r.Root(), "stack.conf")
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	text := strings.ReplaceAll(strings.ReplaceAll(textutil.DecodeUTF8(data), "\r\n", "\n"), "\r", "\n")
	settings := map[string]string{}
	var rows []Phase
	for _, line := range strings.Split(text, "\n") {
		line = textutil.Strip(inlineComment.ReplaceAllString(line, ""))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line, "|") {
			parts := strings.SplitN(line, "|", 3)
			for i := range parts {
				parts[i] = textutil.Strip(parts[i])
			}
			if len(parts) == 3 && parts[1] != "" {
				rows = append(rows, Phase{Tier: parts[0], Branch: parts[1], Title: parts[2]})
			}
		} else if k, v, ok := strings.Cut(line, "="); ok {
			settings[textutil.Strip(k)] = textutil.Strip(v)
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	trunk := settings["trunk"]
	if trunk == "" {
		trunk = r.Git.DefaultBase()
	}
	parent := trunk
	for i := range rows {
		rows[i].Parent = parent
		parent = rows[i].Branch
	}
	return &Stack{Trunk: trunk, Phases: rows}, nil
}

func pyStr(s string) string {
	if s == "" {
		return "None"
	}
	return s
}

func stackPhase(stack *Stack, branch string) (Phase, error) {
	if stack != nil {
		for _, p := range stack.Phases {
			if p.Branch == branch {
				return p, nil
			}
		}
		return Phase{}, fmt.Errorf("%s is not in the stack", pyStr(branch))
	}
	return Phase{}, errors.New("no stack.conf found")
}

// resolveRef finds a ref, falling back to origin/<ref> so a branch that only exists on the
// remote (e.g. a merged-away trunk) still resolves. It returns the name and its commit.
func (r *Repo) resolveRef(ref string) (name, sha string, err error) {
	if sha := r.Git.Rev(ref); sha != "" {
		return ref, sha, nil
	}
	if sha := r.Git.Rev("origin/" + ref); sha != "" {
		return "origin/" + ref, sha, nil
	}
	return "", "", fmt.Errorf("unknown ref: %s", ref)
}

// Commit is one commit a branch adds to its base.
type Commit struct {
	SHA     string `json:"sha"`
	Short   string `json:"short"`
	Subject string `json:"subject"`
}

// CommitsOnBranch is the commits HEAD adds to base, oldest first.
func (r *Repo) CommitsOnBranch(base string) ([]Commit, error) {
	baseSHA := r.Git.Rev(base)
	if baseSHA == "" {
		return nil, fmt.Errorf("unknown base ref: %s", base)
	}
	fork, err := r.Git.Run("merge-base", baseSHA, "HEAD")
	if err != nil {
		return nil, err
	}
	log, err := r.Git.Run("log", "--reverse", "--format=%H%x00%h%x00%s", textutil.Strip(fork)+"..HEAD", "--")
	if err != nil {
		return nil, err
	}
	out := []Commit{}
	for _, ln := range strings.Split(log, "\n") {
		if ln == "" {
			continue
		}
		f := strings.SplitN(ln, "\x00", 3)
		if len(f) == 3 {
			out = append(out, Commit{SHA: f[0], Short: f[1], Subject: f[2]})
		}
	}
	return out, nil
}

func (r *Repo) run1(args ...string) (string, error) {
	out, err := r.Git.Run(args...)
	return textutil.Strip(out), err
}

// ResolveView returns the old revision, new tree and a description for a diff mode,
// snapshotting the working tree where the view includes it. newRev is what the new side shows as
// a comment target names it: the commit the tree was read from (one commit; a stack branch that
// isn't checked out), resolved once so it always matches the tree, or "worktree".
func (r *Repo) ResolveView(mode, base, branch string, stack *Stack, rev string) (oldRev, newTree, newRev, label string, err error) {
	switch mode {
	case "commit":
		if rev == "" {
			return "", "", "", "", errors.New("commit view needs a commit")
		}
		name, sha, err := r.resolveRef(rev)
		if err != nil {
			return "", "", "", "", err
		}
		old := r.Git.Object(sha + "^")
		if old == "" {
			old = git.EmptyTree
		}
		subject, err := r.run1("log", "-1", "--format=%s", sha, "--")
		if err != nil {
			return "", "", "", "", err
		}
		tree, err := r.run1("rev-parse", sha+"^{tree}")
		if err != nil {
			return "", "", "", "", err
		}
		return old, tree, sha, fmt.Sprintf("%s %s (committed)", textutil.Prefix(name, 8), subject), nil
	case "compare":
		// Any commit against the working tree as it is now, untracked files included.
		if rev == "" {
			return "", "", "", "", errors.New("compare view needs a commit")
		}
		name, sha, err := r.resolveRef(rev)
		if err != nil {
			return "", "", "", "", err
		}
		subject, err := r.run1("log", "-1", "--format=%s", sha, "--")
		if err != nil {
			return "", "", "", "", err
		}
		tree, err := r.Git.SnapshotTree()
		if err != nil {
			return "", "", "", "", err
		}
		return sha, tree, Worktree, fmt.Sprintf("%s %s → working tree", textutil.Prefix(name, 8), subject), nil
	case "stack":
		phase, err := stackPhase(stack, branch)
		if err != nil {
			return "", "", "", "", err
		}
		_, tip, err := r.resolveRef(branch)
		if err != nil {
			return "", "", "", "", err
		}
		_, parent, err := r.resolveRef(phase.Parent)
		if err != nil {
			return "", "", "", "", err
		}
		old, err := r.run1("merge-base", parent, tip)
		if err != nil {
			return "", "", "", "", err
		}
		tree, newRev, where := "", Worktree, "working tree"
		if branch == r.Git.Branch() {
			tree, err = r.Git.SnapshotTree()
		} else {
			tree, err = r.run1("rev-parse", tip+"^{tree}")
			newRev, where = tip, "committed"
		}
		if err != nil {
			return "", "", "", "", err
		}
		return old, tree, newRev, fmt.Sprintf("%s → %s (%s)", phase.Parent, branch, where), nil
	}
	tree, err := r.Git.SnapshotTree()
	if err != nil {
		return "", "", "", "", err
	}
	switch mode {
	case "branch":
		baseSHA := r.Git.Rev(base)
		if baseSHA == "" {
			return "", "", "", "", fmt.Errorf("unknown base ref: %s", base)
		}
		old, err := r.run1("merge-base", baseSHA, "HEAD")
		if err != nil {
			return "", "", "", "", err
		}
		return old, tree, Worktree, fmt.Sprintf("%s (merge-base %s) → working tree", base, textutil.Prefix(old, 8)), nil
	case "working":
		return r.Git.Head(), tree, Worktree, "HEAD → working tree (uncommitted, incl. untracked)", nil
	case "since":
		st, err := r.Store.Load()
		if err != nil {
			return "", "", "", "", err
		}
		if len(st.Reviews) == 0 {
			return "", "", "", "", errors.New("no submitted review yet")
		}
		last := st.Reviews[len(st.Reviews)-1]
		return last.Snapshot, tree, Worktree, fmt.Sprintf("last review (%s) → working tree", last.SubmittedAt), nil
	}
	return "", "", "", "", fmt.Errorf("unknown mode: %s", pyStr(mode))
}

// DiffView is a diff as the UI shows it.
type DiffView struct {
	Mode    string  `json:"mode"`
	Base    string  `json:"base"`
	Branch  *string `json:"branch"`
	OldRev  string  `json:"old_rev"`
	NewTree string  `json:"new_tree"`
	// NewRev is what the new side shows, as a comment target names it: "worktree" for the live
	// files, or the commit (one commit's view; a stack branch that isn't checked out).
	NewRev  string          `json:"new_rev"`
	Label   string          `json:"label"`
	Commits []string        `json:"commits"`
	Files   []*git.FileDiff `json:"files"`
}

// DiffOptions are the knobs of ComputeDiff.
type DiffOptions struct {
	Mode, Base, Branch, Rev string
	Stack                   *Stack
	Context                 int
	IgnoreWS                bool     // hide whitespace-only changes (git diff -w); line numbers are unaffected
	Paths                   []string // limit the diff to these files, for re-fetching one
	// Trees is an (old_rev, new_tree) pair from an earlier response. Re-fetching one file with it
	// skips snapshotting the working tree, which is slow in a big repo, and keeps the file
	// consistent with the rest of the view the reviewer is looking at.
	Trees *[2]string
	// NewRev goes with Trees: the new_rev of that earlier response, which a tree can't tell.
	NewRev string
}

// ComputeDiff computes the diff for a view.
func (r *Repo) ComputeDiff(o DiffOptions) (*DiffView, error) {
	var old, tree, newRev, label string
	var err error
	if o.Trees != nil {
		old, tree = r.Git.Object(o.Trees[0]), r.Git.Object(o.Trees[1])
		if old == "" || tree == "" {
			return nil, errors.New("unknown old_rev/new_tree")
		}
		// One file re-fetched into a view the client already has: it keeps that view's new_rev,
		// and so does this answer (the commit can't be read back from a tree).
		newRev = Worktree
		if o.NewRev != "" && o.NewRev != Worktree {
			if newRev = r.Git.Rev(o.NewRev); newRev == "" {
				return nil, errors.New("unknown new_rev")
			}
		}
	} else if old, tree, newRev, label, err = r.ResolveView(o.Mode, o.Base, o.Branch, o.Stack, o.Rev); err != nil {
		return nil, err
	}
	args := []string{"diff", "--no-color", "--no-ext-diff", "-M", "-U" + strconv.Itoa(o.Context), "--src-prefix=a/", "--dst-prefix=b/"}
	if o.IgnoreWS {
		args = append(args, "-w")
	}
	args = append(args, old, tree, "--")
	args = append(args, o.Paths...)
	text, err := r.Git.Run(args...)
	if err != nil {
		return nil, err
	}
	commits := []string{}
	if o.Mode == "branch" || o.Mode == "stack" {
		tip := "HEAD"
		if o.Mode == "stack" {
			if _, tip, err = r.resolveRef(o.Branch); err != nil {
				return nil, err
			}
		}
		log, err := r.Git.Run("log", "--format=%h %s", old+".."+tip, "--")
		if err != nil {
			return nil, err
		}
		for _, ln := range strings.Split(log, "\n") {
			if ln != "" {
				commits = append(commits, ln)
			}
		}
	}
	files := git.ParseDiff(text)
	kind := r.Classifier()
	for _, f := range files {
		p := ""
		if f.Path != nil {
			p = *f.Path
		}
		f.Kind = kind(p)
		f.Test = f.Kind == "tests"
		// A secret-looking file is never shown (see workspace/visible.go), but a change to one
		// must not slip past the review unseen: it is listed, with its line counts, without its
		// lines.
		for _, q := range []*string{f.OldPath, f.NewPath} {
			if q != nil && workspace.Secret(*q) {
				f.Secret, f.Hunks = true, []*git.Hunk{}
			}
		}
	}
	view := &DiffView{Mode: o.Mode, Base: o.Base, OldRev: old, NewTree: tree, NewRev: newRev, Label: label, Commits: commits, Files: files}
	if o.Mode == "stack" && o.Branch != "" {
		view.Branch = &o.Branch
	}
	return view, nil
}
