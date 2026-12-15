package review

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/kouui/local-review/internal/anchor"
	"github.com/kouui/local-review/internal/git"
	"github.com/kouui/local-review/internal/textutil"
	"github.com/kouui/local-review/internal/workspace"
)

// MaxFileSize is the largest file the snapshot viewer and the editor load; bigger ones are listed
// but their text isn't shown. An HTML page is rendered up to MaxRawSize (see readLimit).
const MaxFileSize = 2 << 20

// readLimit is the largest file p whose content the Snapshot view reads: an HTML page up to
// MaxRawSize, as the preview renders it, so that comments on its elements and text are placed in
// it (its source is shown only up to MaxFileSize); any other file up to MaxFileSize.
func readLimit(p string) int64 {
	if anchor.IsHTML(p) {
		return MaxRawSize
	}
	return MaxFileSize
}

// Tree is the file list of a snapshot: the working tree (Rev "") or a commit. The working tree's
// also lists its directories with no file in them (Dirs), which file operations make and the
// file list alone can't show, and a fingerprint of both (Version), which tells the page when
// files come and go on disk. With ignored files shown (Repo.ShowIgnored), it also lists the files
// git ignores (Ignored) and the folders git ignores as a whole (IgnoredDirs), without what is in
// them: ListDir lists one such folder when it is opened. Nothing in .git and nothing
// secret-looking is ever listed (see workspace/visible.go).
type Tree struct {
	Rev         string   `json:"rev"`
	Commit      *string  `json:"commit"` // the commit Rev resolved to; nil for the working tree
	Files       []string `json:"files"`
	Dirs        []string `json:"dirs"`
	Ignored     []string `json:"ignored,omitempty"`
	IgnoredDirs []string `json:"ignored_dirs,omitempty"`
	Version     string   `json:"version,omitempty"`
}

// allowed keeps the paths Denied lets through: nothing in .git, nothing secret-looking.
func allowed(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if workspace.Denied(p) == nil {
			out = append(out, p)
		}
	}
	return out
}

// SnapshotTree lists the files at rev, or in the working tree when rev is "".
func (r *Repo) SnapshotTree(rev string) (*Tree, error) {
	if rev == "" {
		files, err := r.Git.WorkingFiles()
		if err != nil {
			return nil, err
		}
		rule := r.rule()
		if files, err = rule.Listed(allowed(files)); err != nil {
			return nil, err
		}
		dirs, err := r.emptyDirs(files)
		if err != nil {
			return nil, err
		}
		t := &Tree{Files: files, Dirs: allowed(dirs)}
		lists := [][]string{t.Files, t.Dirs}
		if r.showIgnored {
			ignored, ignoredDirs, err := r.WS.HiddenEntries()
			if err != nil {
				return nil, err
			}
			if t.Ignored, err = rule.Listed(allowed(ignored)); err != nil {
				return nil, err
			}
			t.IgnoredDirs = allowed(ignoredDirs)
			lists = append(lists, t.Ignored, t.IgnoredDirs)
		}
		h := sha1.New()
		for _, list := range lists {
			for _, f := range list {
				h.Write([]byte(f))
				h.Write([]byte{0})
			}
			h.Write([]byte{0})
		}
		t.Version = hex.EncodeToString(h.Sum(nil))
		return t, nil
	}
	files, err := r.Git.TreeFiles(rev)
	if err != nil {
		return nil, err
	}
	sha := r.Git.Rev(rev)
	return &Tree{Rev: rev, Commit: &sha, Files: allowed(files), Dirs: []string{}}, nil
}

// MaxDirEntries is the most entries ListDir lists of one folder.
const MaxDirEntries = 2000

// DirListing is what one working-tree folder holds, for the Snapshot view's tree to show a folder
// git ignores as a whole when it is opened: its files and folders (full paths, sorted), and
// whether it has more entries than MaxDirEntries, of which only that many are listed.
type DirListing struct {
	Path      string   `json:"path"`
	Files     []string `json:"files"`
	Dirs      []string `json:"dirs"`
	Truncated bool     `json:"truncated"`
	Max       int      `json:"max"`
}

// ListDir lists one working-tree folder's entries, by the same rule as the tree: the folder and
// each entry must be shown (see workspace.Rule), so ignored ones only with ignored files shown.
// Only this one folder is read, and at most MaxDirEntries of its entries.
func (r *Repo) ListDir(p string) (*DirListing, error) {
	p, err := workspace.Clean(p)
	if err != nil {
		return nil, err
	}
	rule := r.rule()
	entries, more, err := r.WS.ReadDir(p, MaxDirEntries, rule.Check)
	if err != nil {
		return nil, err
	}
	out := &DirListing{Path: p, Files: []string{}, Dirs: []string{}, Truncated: more, Max: MaxDirEntries}
	var all []string
	isDir := map[string]bool{}
	for _, e := range entries {
		q := p + "/" + e.Name
		all = append(all, q)
		isDir[q] = e.Dir
	}
	shown, err := rule.Filter(all)
	if err == nil {
		shown, err = rule.Listed(shown)
	}
	if err != nil {
		return nil, err
	}
	for _, q := range shown {
		if isDir[q] {
			out.Dirs = append(out.Dirs, q)
		} else {
			out.Files = append(out.Files, q)
		}
	}
	return out, nil
}

// maxEmptyDirs caps how many directories emptyDirs lists, maxDirsRead how many it reads and
// maxDirDepth how deep it looks: an untracked folder can be big.
const (
	maxEmptyDirs = 1000
	maxDirsRead  = 20000
	maxDirDepth  = 16
)

// emptyDirs is the working tree's directories that hold no file the tree lists, so the tree can
// show a folder just made. They are in the directories git shows as untracked as a whole: those
// are walked a level at a time, leaving out what git ignores, and each directory with no listed
// file under it is one.
func (r *Repo) emptyDirs(files []string) ([]string, error) {
	level, err := r.Git.UntrackedDirs()
	if err != nil {
		return nil, err
	}
	hasFiles := func(d string) bool {
		i := sort.SearchStrings(files, d+"/")
		return i < len(files) && strings.HasPrefix(files[i], d+"/")
	}
	out := []string{}
	read := 0
	for depth := 0; len(level) > 0 && depth < maxDirDepth && read < maxDirsRead; depth++ {
		if depth > 0 {
			ignored, err := r.Git.IgnoredOf(level)
			if err != nil {
				return nil, err
			}
			kept := level[:0]
			for _, d := range level {
				if !ignored[d] {
					kept = append(kept, d)
				}
			}
			level = kept
		}
		var next []string
		for _, d := range level {
			if !hasFiles(d) {
				if out = append(out, d); len(out) >= maxEmptyDirs {
					sort.Strings(out)
					return out, nil
				}
			}
			if read++; read > maxDirsRead {
				break
			}
			entries, _ := os.ReadDir(filepath.Join(r.Root(), filepath.FromSlash(d)))
			for _, e := range entries {
				if e.IsDir() && !strings.EqualFold(e.Name(), ".git") {
					next = append(next, d+"/"+e.Name())
				}
			}
		}
		level = next
	}
	sort.Strings(out)
	return out, nil
}

// FileContent is one file of a snapshot. Text is nil for a binary file and for one bigger than
// MaxFileSize (TooLarge); a file that is read, as an HTML page is up to MaxRawSize, is Binary at
// any size. Hash is the git blob id of the content, which says whether comment anchors were worked
// out against this same content (see Anchors): "" when it is too large to read, which an HTML
// page is only over MaxRawSize (see readLimit).
type FileContent struct {
	Path     string  `json:"path"`
	Rev      string  `json:"rev"`
	Size     int64   `json:"size"`
	Binary   bool    `json:"binary"`
	TooLarge bool    `json:"too_large"`
	Text     *string `json:"text"`
	Hash     string  `json:"hash"`
	// Editable is set for a working-tree file the editor can open: text that is valid UTF-8,
	// with one kind of line ending (the editor writes back the one it read).
	Editable bool `json:"editable"`
}

// cleanPath accepts a slash-separated path relative to the repository root, as git lists it.
func cleanPath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") ||
		strings.ContainsRune(p, 0) || strings.Contains(p, "\\") {
		return fmt.Errorf("invalid path: %s", p)
	}
	return nil
}

// oneLineEnding reports whether a text's line endings are all \n or all \r\n, with no lone \r.
func oneLineEnding(data []byte) bool {
	cr := bytes.Count(data, []byte("\r"))
	if cr == 0 {
		return true
	}
	crlf := bytes.Count(data, []byte("\r\n"))
	return crlf == cr && crlf == bytes.Count(data, []byte("\n"))
}

// editableText reports whether the editor opens (and so may write back) a working-tree file with
// this content: text, not binary, that is valid UTF-8 with one kind of line ending (the editor
// writes back the one it read). SnapshotFile (FileContent.Editable) and SaveFile both go by it.
func editableText(data []byte) bool {
	return !IsBinary(data) && utf8.Valid(data) && oneLineEnding(data)
}

// IsBinary is git's heuristic: a NUL byte in the first 8000 bytes.
func IsBinary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0
}

// readAt reads a file at a commit (a sha), or from the working tree when rev is "". Working-tree
// reads go through the workspace, which refuses paths and symlinks that leave the worktree, and
// by the rule of which paths are shown (see workspace/visible.go): a file git ignores only with
// ignored files shown. Nothing in .git or secret-looking is read at any revision. Data is nil,
// with the size, for a file bigger than readLimit(p).
func (r *Repo) readAt(p, rev string) (data []byte, size int64, err error) {
	if err := cleanPath(p); err != nil {
		return nil, 0, err
	}
	if err := workspace.Denied(p); err != nil {
		return nil, 0, err
	}
	if rev == "" {
		data, size, err = r.WS.ReadFileChecked(p, readLimit(p), r.rule().Check)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, 0, fmt.Errorf("no such file: %s", p)
		}
		return data, size, err
	}
	data, size, ok, err := r.Git.RevFile(rev, p, readLimit(p))
	if err != nil {
		return nil, 0, err
	}
	if !ok {
		return nil, 0, fmt.Errorf("no such file at %s: %s", rev, p)
	}
	return data, size, nil
}

// MaxRawSize is the largest file the HTML preview serves.
const MaxRawSize = 64 << 20

// ErrNotServed is returned by RawFile for a file the preview doesn't serve.
var ErrNotServed = errors.New("not served")

// RawFile reads a file for the HTML preview: at a commit (rev, a sha) or in the working tree
// (rev Worktree). The preview serves what the Snapshot view lists, by the same rule (see
// workspace/visible.go): working-tree reads go through the workspace, which refuses paths and
// symlinks that leave the worktree; files git ignores are served only with ignored files shown
// (they may hold secrets of any name); nothing under .git and nothing secret-looking is ever
// served. All of it holds for where a symlink leads, too.
func (r *Repo) RawFile(p, rev string) ([]byte, error) {
	data, size, err := r.rawFile(p, rev)
	if err == nil && data == nil && size > MaxRawSize {
		return nil, fmt.Errorf("%s is too large to preview", p)
	}
	return data, err
}

// rawFile is RawFile's read: data is nil, with the size, for a file bigger than MaxRawSize.
func (r *Repo) rawFile(p, rev string) (data []byte, size int64, err error) {
	return r.rawFileIn(p, rev, nil)
}

// rawFileIn is rawFile, reading a commit's file from blobs (a batch of that commit) when given
// one, with the same checks. A failure of the batch itself is blobs.Err.
func (r *Repo) rawFileIn(p, rev string, blobs *git.Blobs) (data []byte, size int64, err error) {
	if err := cleanPath(p); err != nil {
		return nil, 0, err
	}
	if err := workspace.Denied(p); err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrNotServed, err)
	}
	if rev == Worktree {
		if data, size, err = r.WS.ReadFileChecked(p, MaxRawSize, r.rule().Check); err != nil {
			if errors.Is(err, workspace.ErrGitDir) || errors.Is(err, workspace.ErrSecret) || errors.Is(err, workspace.ErrHidden) {
				err = fmt.Errorf("%w: %w", ErrNotServed, err)
			}
			return nil, 0, err
		}
		return data, size, nil
	}
	var ok bool
	if blobs != nil {
		data, size, ok, err = blobs.File(p, MaxRawSize)
	} else {
		data, size, ok, err = r.Git.RevFile(rev, p, MaxRawSize)
	}
	if err != nil || !ok {
		return nil, 0, fs.ErrNotExist
	}
	return data, size, nil
}

// blobID is git's object id of a blob with this content.
func blobID(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// SnapshotFile reads a file at rev, or from the working tree when rev is "".
func (r *Repo) SnapshotFile(p, rev string) (*FileContent, error) {
	data, size, err := r.readAt(p, rev)
	if err != nil {
		return nil, err
	}
	return fileContent(p, rev, data, size), nil
}

// fileContent describes a file's content as read (data nil, with the size, when too large to read).
func fileContent(p, rev string, data []byte, size int64) *FileContent {
	out := &FileContent{Path: p, Rev: rev, Size: size}
	switch {
	case IsBinary(data): // at any size it is read to (an HTML page's is bigger, see readLimit)
		out.Binary = true
	case size > MaxFileSize:
		out.TooLarge = true
	default:
		text := textutil.DecodeUTF8(data)
		out.Text = &text
		out.Editable = rev == "" && editableText(data)
	}
	if data != nil || size == 0 {
		out.Hash = blobID(data)
	}
	return out
}

// Anchors is where the comments about one file sit in its content at a revision (or in the
// working tree), for the Snapshot view. Hash is the blob id of the content they were worked out
// against: the view uses them only while it shows that same content (FileContent.Hash).
type Anchors struct {
	Path     string     `json:"path"`
	Rev      string     `json:"rev"`
	Commit   *string    `json:"commit"`
	Hash     string     `json:"hash"`
	Comments []AnchorAt `json:"comments"`
}

// AnchorAt is one comment's place in the content. In an HTML file it also says where the comment
// is on the rendered page: its element as the file has it now (its CSS path, tag and text's
// fingerprint, which the annotation script finds on the page by the same rule as the server, see
// anchor/locate.go), or the text the page shows for its quote (or for an element found only by
// its text).
type AnchorAt struct {
	ID string `json:"id"`
	*Annotation
	Element *anchor.Element `json:"element,omitempty"`
	Text    *anchor.Quote   `json:"text,omitempty"`
}

// Anchors lists the comments that are about the file p at rev ("" for the working tree), with
// where each is in that content. A comment is about it when
//
//   - it was made on that same revision of the file, or on the live file of the checked-out
//     branch and the working tree is shown: it is found again in this content, or outdated; or
//   - the file it was made on (at its revision, or live) has exactly this content, wherever it was
//     made: a comment on the working tree shows on a commit whose file is the same, and the
//     other way round.
func (r *Repo) Anchors(p, rev string) (*Anchors, error) {
	out := &Anchors{Path: p, Rev: rev, Comments: []AnchorAt{}}
	sha := ""
	if rev != "" {
		if sha = r.Git.Rev(rev); sha == "" {
			return nil, fmt.Errorf("%w: %s", git.ErrUnknownRev, rev)
		}
		out.Commit = &sha
	}
	data, size, err := r.readAt(p, sha)
	if err != nil {
		return nil, err
	}
	limit := readLimit(p)
	readable := !(data == nil && size > limit)
	shown := &anchor.Content{} // a file too big to read is there, but no line or quote is found in it
	if readable {
		out.Hash = blobID(data)
		shown = anchor.NewContent(textutil.DecodeUTF8(data))
	}
	html := readable && anchor.IsHTML(p)
	branch := r.Git.Branch()
	// The content of each other place a comment can be about, read once: a commit's file (rev),
	// or the live file of a branch ("" for the checked-out one).
	type place struct{ branch, rev string }
	type file struct {
		data []byte
		ok   bool
	}
	other := map[place]file{}
	sameContent := func(pl place) bool {
		if !readable {
			return false
		}
		f, seen := other[pl]
		if !seen {
			var d []byte
			var sz int64
			var err error
			ok := true
			switch {
			case pl.rev != Worktree:
				d, sz, ok, err = r.Git.RevFile(pl.rev, p, limit)
			case pl.branch == "":
				d, sz, err = r.WS.ReadFileLimit(p, limit)
			default:
				d, sz, ok, err = r.Git.RevFile(pl.branch, p, limit)
			}
			f = file{d, ok && err == nil && sz <= limit}
			other[pl] = f
		}
		return f.ok && string(f.data) == string(data)
	}
	err = r.Store.Read(func(st *State) error {
		for _, c := range st.Comments {
			if c.Path() != p || c.Selector == nil {
				continue
			}
			live := !c.Pinned() && !c.OldSide()
			liveOn := c.Branch.Get() // the branch whose live file a live comment is about
			if liveOn == branch {
				liveOn = ""
			}
			switch {
			case c.Pinned() && sha != "" && c.Target.Rev == sha:
			case live && liveOn == "" && sha == "":
			case live && sameContent(place{liveOn, Worktree}):
			case c.Pinned() && sameContent(place{"", c.Target.Rev}):
			default:
				continue
			}
			f, ok := position(&c.Location, func() *anchor.Content { return shown })
			at := AnchorAt{ID: c.ID, Annotation: annotation(f, ok)}
			if ok && html {
				if f.CSS != "" {
					at.Element = &anchor.Element{CSS: f.CSS, Tag: f.Tag, Text: f.Text}
				} else if f.From < f.To {
					at.Text = anchor.ShownQuote(shown, f.From, f.To)
				}
			}
			out.Comments = append(out.Comments, at)
		}
		return nil
	})
	if err != nil {
		return nil, err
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
