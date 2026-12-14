package review

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kouui/local-review/internal/git"
	"github.com/kouui/local-review/internal/workspace"
)

// The Snapshot view's downloads: a file of its tree as it is, or a folder as a zip of what the
// tree shows in it. Nothing is listed or read here by a rule of its own: a folder's entries are
// the tree's (SnapshotTree, and ListDir for the folders git ignores as a whole), so nothing in
// .git, nothing secret-looking, and files git ignores only with ignored files shown; each file
// is read as the HTML preview reads it (RawFile), with all its checks.

// MaxZipEntries is the most files and folders a folder's zip holds, and MaxZipSize the most
// bytes of content: a folder with more is refused before anything is sent, one whose files add
// up to more is cut short where they do (see WriteZip). Each file is at most MaxRawSize, as in
// the preview.
const (
	MaxZipEntries = 10000
	MaxZipSize    = 1 << 30
)

// ErrTooLarge is returned for a download over MaxRawSize (a file) or MaxZipSize (a zip).
var ErrTooLarge = errors.New("too large to download")

// Download is what downloading a file or folder of the Snapshot view's tree gives. For a file,
// its content (Data). For a folder (Folder), what the tree lists in it, for a zip: its files and
// the folders it lists on their own (Dirs: ones with nothing listed in them, and those git ignores
// as a whole), full paths, sorted. Name is the file's name, or the folder's with .zip (the
// worktree's own name for the top of the tree).
type Download struct {
	Name   string
	Data   []byte
	Folder bool
	// Base is the folder ("" for the top): paths in the zip are relative to it.
	Base  string
	Files []string
	Dirs  []string
	// Rev is where the files are read: Worktree, or the commit's sha.
	Rev string
}

// Download reads a file of the tree, or lists a folder's ("" for the top), at rev: a commit
// (branch, tag, sha) or the working tree when "". Paths are refused as /api/file refuses them.
func (r *Repo) Download(p, rev string) (*Download, error) {
	if p != "" {
		if err := cleanPath(p); err != nil {
			return nil, err
		}
		if err := workspace.Denied(p); err != nil {
			return nil, err
		}
	}
	d := &Download{Base: p, Rev: Worktree}
	if rev == "" {
		d.Folder = p == ""
		if !d.Folder {
			fi, err := r.WS.Lstat(p)
			if errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("no such file or folder: %s", p)
			}
			if err != nil {
				return nil, err
			}
			d.Folder = fi.IsDir()
			if fi.Mode()&fs.ModeSymlink != 0 {
				// A link is a file in the tree, but for a folder that became one while git
				// still lists files in it, which the tree shows as a folder.
				files, dirs, err := r.worktreeFolder(p)
				if err == nil && len(files)+len(dirs) > 0 {
					d.Folder, d.Files, d.Dirs = true, files, dirs
				}
			}
		}
		if d.Folder && d.Files == nil {
			var err error
			if d.Files, d.Dirs, err = r.worktreeFolder(p); err != nil {
				return nil, err
			}
		}
	} else {
		t, err := r.SnapshotTree(rev)
		if err != nil {
			return nil, err
		}
		d.Rev = *t.Commit
		if p == "" || !slices.Contains(t.Files, p) {
			d.Folder = true
			d.Files, d.Dirs = under(p, t.Files), []string{}
			if p != "" && len(d.Files) == 0 {
				return nil, fmt.Errorf("no such file or folder at %s: %s", rev, p)
			}
		}
	}
	if !d.Folder {
		data, size, err := r.rawFile(p, d.Rev)
		if err != nil {
			return nil, err
		}
		if data == nil && size > MaxRawSize {
			return nil, fmt.Errorf("%w: %s is over %d MB", ErrTooLarge, p, MaxRawSize>>20)
		}
		d.Name, d.Data = path.Base(p), data
		return d, nil
	}
	if n := len(d.Files) + len(d.Dirs); n > MaxZipEntries {
		return nil, fmt.Errorf("%w: %s has %d files and folders, more than %d", ErrTooLarge, d.zipName(r), n, MaxZipEntries)
	}
	d.Name = d.zipName(r)
	return d, nil
}

func (d *Download) zipName(r *Repo) string {
	if d.Base == "" {
		return path.Base(r.Root()) + ".zip"
	}
	return path.Base(d.Base) + ".zip"
}

// under is the paths in folder p ("" for the top), in their order.
func under(p string, paths []string) []string {
	out := []string{}
	for _, q := range paths {
		if p == "" || strings.HasPrefix(q, p+"/") {
			out = append(out, q)
		}
	}
	return out
}

// worktreeFolder is what the tree lists in a working-tree folder ("" for the top): the folder
// must be one ListDir lists (as named and where its links lead), and what is in it is the
// tree's, with the folders git ignores as a whole (when shown) read as ListDir reads them when
// opened, all the way down. A folder with more entries than ListDir lists is refused: the zip
// would leave some out.
func (r *Repo) worktreeFolder(p string) (files, dirs []string, err error) {
	if p != "" {
		if _, _, err := r.WS.ReadDir(p, 0, r.rule().Check); err != nil {
			return nil, nil, err
		}
	}
	t, err := r.SnapshotTree("")
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	add := func(list *[]string, paths []string) {
		for _, q := range paths {
			if !seen[q] && q != p {
				seen[q] = true
				*list = append(*list, q)
			}
		}
	}
	var lazy []string // the folders read with ListDir
	for _, d := range t.IgnoredDirs {
		if p == d || strings.HasPrefix(p, d+"/") {
			lazy = []string{p} // p is in one: all of it is read that way
			break
		}
	}
	if lazy == nil {
		add(&files, under(p, t.Files))
		add(&files, under(p, t.Ignored))
		add(&dirs, under(p, t.Dirs))
		lazy = under(p, t.IgnoredDirs)
		add(&dirs, lazy)
	}
	for len(lazy) > 0 {
		d := lazy[len(lazy)-1]
		lazy = lazy[:len(lazy)-1]
		l, err := r.ListDir(d)
		if err != nil {
			return nil, nil, err
		}
		if l.Truncated {
			return nil, nil, fmt.Errorf("%w: %s has more than %d entries, more than the tree lists", ErrTooLarge, d, MaxDirEntries)
		}
		add(&files, l.Files)
		add(&dirs, l.Dirs)
		lazy = append(lazy, l.Dirs...)
		if len(files)+len(dirs) > MaxZipEntries {
			return nil, nil, fmt.Errorf("%w: %s has more than %d files and folders", ErrTooLarge, p, MaxZipEntries)
		}
	}
	sort.Strings(files)
	sort.Strings(dirs)
	return files, dirs, nil
}

// WriteZip writes a folder's download as a zip: the folders it lists on their own, then its
// files, by their paths relative to the folder, each file read as RawFile reads it. A file that
// can't be read is left out, as the tree can't show it either: a link that leads out of the
// worktree, nowhere or to a folder, or a file gone since it was listed. A file over MaxRawSize,
// or files adding up to more than MaxZipSize, stop it part way with ErrTooLarge (what was
// written is not a whole zip), as does git failing to read a commit's files at all. A commit's
// files are read in one batch (git.Blobs), ended however the zip ends.
func (r *Repo) WriteZip(d *Download, w io.Writer) error {
	zw := zip.NewWriter(w)
	now := time.Now()
	rel := func(q string) string {
		if d.Base == "" {
			return q
		}
		return strings.TrimPrefix(q, d.Base+"/")
	}
	for _, q := range d.Dirs {
		if _, err := zw.CreateHeader(&zip.FileHeader{Name: rel(q) + "/", Modified: now}); err != nil {
			return err
		}
	}
	// A commit's files are read in one batch, not with a few git processes each.
	var blobs *git.Blobs
	if d.Rev != Worktree {
		var err error
		if blobs, err = r.Git.Blobs(d.Rev); err != nil {
			return err
		}
		defer blobs.Close()
	}
	var total int64
	for _, q := range d.Files {
		data, size, err := r.rawFileIn(q, d.Rev, blobs)
		if err != nil {
			if blobs != nil && blobs.Err() != nil {
				return blobs.Err()
			}
			continue
		}
		if data == nil && size > MaxRawSize {
			return fmt.Errorf("%w: %s is over %d MB", ErrTooLarge, q, MaxRawSize>>20)
		}
		if total += int64(len(data)); total > MaxZipSize {
			return fmt.Errorf("%w: the files add up to more than %d MB", ErrTooLarge, MaxZipSize>>20)
		}
		f, err := zw.CreateHeader(&zip.FileHeader{Name: rel(q), Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		if _, err := f.Write(data); err != nil {
			return err
		}
	}
	return zw.Close()
}
