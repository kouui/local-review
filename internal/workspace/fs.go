package workspace

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// The file operations of the Snapshot view's working tree. Every path comes from a request, so
// each one is checked twice: lexically (Clean: relative, inside the root, nowhere in .git) and
// on disk, where the directory it is in has its symlinks resolved (EvalSymlinks) and must still
// be inside the root and outside .git. That directory is then opened one name at a time
// refusing symlinks (as reads do, see openNoLinks), and files are made and written through it
// with os.Root, so a link put in after the check can't send a write elsewhere. A symlink that is
// itself the entry operated on is never followed: deleting, renaming or moving one moves the
// link. os.Root can't rename before Go 1.25, so renames and moves go by the checked real paths.
//
// Every entry operated on also goes by the rule of which paths are shown (see visible.go), as
// named and where the folders on its way lead: never in .git or secret-looking (Denied), and
// whatever the operation's Check adds (hidden paths, unless they are shown).

var (
	// ErrInvalidPath is returned for a path that is empty, names the root itself, or has a NUL
	// byte or a backslash in it.
	ErrInvalidPath = errors.New("invalid path")
	// ErrGitDir is returned for a path in a .git directory (or one whose symlinks lead there).
	ErrGitDir = errors.New("the .git directory is off limits")
	// ErrPartlyMoved is returned by MoveOut and MoveIn when the entry was copied to another disk
	// in full but some of the original could not be removed: the copy is complete and is kept.
	ErrPartlyMoved = errors.New("moved, but some of the original could not be removed")
)

// Clean checks a slash-separated path from a request and returns it cleaned: relative, inside
// the root (once cleaned, so a/../b is b), and with no .git in it.
func Clean(rel string) (string, error) {
	switch {
	case strings.ContainsRune(rel, 0):
		return "", fmt.Errorf("%w: it has a NUL byte", ErrInvalidPath)
	case rel == "":
		return "", fmt.Errorf("%w: it is empty", ErrInvalidPath)
	case strings.Contains(rel, "\\"):
		return "", fmt.Errorf("%w: %s (use / to separate folders)", ErrInvalidPath, rel)
	case strings.HasPrefix(rel, "/") || filepath.IsAbs(rel) || filepath.VolumeName(rel) != "":
		return "", fmt.Errorf("%w: %s", ErrOutside, rel)
	}
	c := path.Clean(rel)
	switch {
	case c == ".":
		return "", fmt.Errorf("%w: %s is the root itself", ErrInvalidPath, rel)
	case c == ".." || strings.HasPrefix(c, "../"):
		return "", fmt.Errorf("%w: %s", ErrOutside, rel)
	case InGit(c):
		return "", fmt.Errorf("%w: %s", ErrGitDir, rel)
	}
	return c, nil
}

// InGit reports whether a slash-separated path is in a .git directory (or is one), in any
// letter case: on a case-insensitive disk .GIT is .git.
func InGit(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if strings.EqualFold(seg, ".git") {
			return true
		}
	}
	return false
}

// realRoot is the root with its symlinks resolved.
func (w *gitWorkspace) realRoot() (string, error) { return filepath.EvalSymlinks(w.repo.Root) }

// inside turns an absolute path with its symlinks resolved into one relative to the real root,
// slash-separated ("" for the root), refusing what is outside it or in .git.
func inside(rootReal, real string) (string, error) {
	r, err := filepath.Rel(rootReal, real)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", ErrOutside
	}
	r = filepath.ToSlash(r)
	if r == "." {
		r = ""
	}
	if InGit(r) {
		return "", ErrGitDir
	}
	return r, nil
}

// openDir opens a directory of the root by a path with no symlinks in it ("" for the root), one
// name at a time refusing links (see openNoLinks). The caller closes it.
func openDir(root *os.Root, real string) (*os.Root, error) {
	dir, err := root.OpenRoot(".")
	if err != nil || real == "" {
		return dir, err
	}
	for _, part := range strings.Split(real, "/") {
		sub, err := enter(dir, part)
		dir.Close()
		if err != nil {
			return nil, err
		}
		dir = sub
	}
	return dir, nil
}

// enter opens the directory dir has under name, which must not be a symlink.
func enter(dir *os.Root, name string) (*os.Root, error) {
	sub, err := dir.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	d, err := sub.Open(".")
	if err != nil {
		sub.Close()
		return nil, err
	}
	opened, err := d.Stat()
	d.Close()
	if err == nil {
		err = sameNoLink(dir, name, opened)
	}
	if err != nil {
		sub.Close()
		return nil, err
	}
	return sub, nil
}

// Entry is an entry of the root opened for an operation: the directory it is in (opened
// refusing links), its name there, and its path with the directory's symlinks resolved.
type entry struct {
	dir      *os.Root
	name     string
	real     string // slash-separated, relative to the real root
	rootReal string
}

func (e *entry) abs() string { return filepath.Join(e.rootReal, filepath.FromSlash(e.real)) }

// entry checks rel and opens the directory it is in. With mkdirs, missing directories on the
// way are made (inside the root only: the part that exists is resolved and checked first). rel,
// and its path with the folders' symlinks resolved, must pass Denied and check (if any) before
// anything is made.
func (w *gitWorkspace) entry(rel string, mkdirs bool, check Check) (*entry, error) {
	c, err := Clean(rel)
	if err != nil {
		return nil, err
	}
	if err := denied(c, "", check); err != nil {
		return nil, err
	}
	rootReal, err := w.realRoot()
	if err != nil {
		return nil, err
	}
	parent, name := path.Split(c)
	var parts []string
	if parent = strings.TrimSuffix(parent, "/"); parent != "" {
		parts = strings.Split(parent, "/")
	}
	// The longest part of the way that exists, with its symlinks resolved.
	n, real := len(parts), ""
	for ; ; n-- {
		r, err := filepath.EvalSymlinks(filepath.Join(w.repo.Root, filepath.FromSlash(strings.Join(parts[:n], "/"))))
		if err == nil {
			real = r
			break
		}
		if !mkdirs || n == 0 || !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	dirReal, err := inside(rootReal, real)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, rel)
	}
	if real := path.Join(append([]string{dirReal}, append(parts[n:], name)...)...); real != c {
		if err := denied(real, "", check); err != nil {
			return nil, err
		}
	}
	root, err := os.OpenRoot(rootReal)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := openDir(root, dirReal)
	if err != nil {
		return nil, err
	}
	for _, part := range parts[n:] {
		if err := dir.Mkdir(part, 0o777); err != nil && !errors.Is(err, fs.ErrExist) {
			dir.Close()
			return nil, err
		}
		sub, err := enter(dir, part)
		dir.Close()
		if err != nil {
			return nil, err
		}
		dir = sub
		dirReal = path.Join(dirReal, part)
	}
	return &entry{dir: dir, name: name, real: path.Join(dirReal, name), rootReal: rootReal}, nil
}

// Lstat describes the entry at rel without following a symlink at its end.
func (w *gitWorkspace) Lstat(rel string) (fs.FileInfo, error) {
	e, err := w.entry(rel, false, nil)
	if err != nil {
		return nil, err
	}
	defer e.dir.Close()
	return e.dir.Lstat(e.name)
}

// CreateFile makes a new file with data in it; it is an error (fs.ErrExist) if anything is at
// rel already. Missing directories on the way are made.
func (w *gitWorkspace) CreateFile(rel string, data []byte, check Check) error {
	e, err := w.entry(rel, true, check)
	if err != nil {
		return err
	}
	defer e.dir.Close()
	f, err := e.dir.OpenFile(e.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// WriteFile replaces the content of an existing regular file. A symlink at rel is followed when
// it leads to a file inside the root (as reads follow it); one that leads outside it, or to what
// rel itself would be refused as (into .git, to a secret-looking file, or to one check refuses),
// is refused.
func (w *gitWorkspace) WriteFile(rel string, data []byte, check Check) error {
	c, err := Clean(rel)
	if err != nil {
		return err
	}
	real, err := w.realPath(c)
	if err != nil {
		return err
	}
	if err := denied(c, real, check); err != nil {
		return err
	}
	e, err := w.entry(real, false, nil)
	if err != nil {
		return err
	}
	defer e.dir.Close()
	if li, err := e.dir.Lstat(e.name); err != nil {
		return err
	} else if !li.Mode().IsRegular() {
		return ErrNotFile
	}
	beforeWriteOpen()
	// Opened without O_TRUNC: os.Root follows a link put in after the check to anything in the
	// root (.git included), so nothing is changed until the descriptor is known to be the file.
	f, err := e.dir.OpenFile(e.name, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err == nil {
		err = sameNoLink(e.dir, e.name, fi)
	}
	if err == nil {
		err = f.Truncate(0)
	}
	if err == nil {
		_, err = f.Write(data)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Mkdir makes a directory, and any missing ones on the way. It is an error (fs.ErrExist) if
// anything is at rel already.
func (w *gitWorkspace) Mkdir(rel string, check Check) error {
	e, err := w.entry(rel, true, check)
	if err != nil {
		return err
	}
	defer e.dir.Close()
	return e.dir.Mkdir(e.name, 0o777)
}

// pair opens the entries at from (which must exist) and to (which must not, unless it is from
// itself in another letter case, as on a case-insensitive disk), refusing to put a folder
// inside itself. Both go by check.
func (w *gitWorkspace) pair(from, to string, check Check) (src, dst *entry, err error) {
	if src, err = w.entry(from, false, check); err != nil {
		return nil, nil, err
	}
	si, err := src.dir.Lstat(src.name)
	if err != nil {
		src.dir.Close()
		return nil, nil, err
	}
	if dst, err = w.entry(to, false, check); err != nil {
		src.dir.Close()
		return nil, nil, err
	}
	fail := func(err error) (*entry, *entry, error) {
		src.dir.Close()
		dst.dir.Close()
		return nil, nil, err
	}
	if di, err := dst.dir.Lstat(dst.name); err == nil {
		if !caseAlias(src, dst, si, di) {
			return fail(fmt.Errorf("%w: %s", fs.ErrExist, to))
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fail(err)
	}
	if strings.HasPrefix(dst.real+"/", src.real+"/") {
		return fail(fmt.Errorf("%w: %s can't go inside itself", ErrInvalidPath, from))
	}
	return src, dst, nil
}

// caseAlias says if dst, which exists, is src's own directory entry spelled in another letter
// case (as a case-insensitive disk finds it), not another name for the same file: a hard link
// is the same file too, and renaming one link onto another leaves both names in place.
func caseAlias(src, dst *entry, si, di fs.FileInfo) bool {
	if src.real == dst.real || !strings.EqualFold(src.real, dst.real) || !os.SameFile(si, di) {
		return false
	}
	// Found only by folding case: the directory has no entry spelled exactly so.
	d, err := dst.dir.Open(".")
	if err != nil {
		return false
	}
	defer d.Close()
	names, err := d.Readdirnames(-1)
	if err != nil {
		return false
	}
	for _, n := range names {
		if n == dst.name {
			return false
		}
	}
	return true
}

// Rename renames or moves an entry (a symlink is moved, not what it leads to). to must not
// exist, and the directory it goes in must. check goes for every entry moved (but .git entries
// and secret-looking ones, which are never shown), where it is and where it goes, all at once
// before the move, and for where each link moved leads, from where it is and, after the move,
// from where it went (a relative target means something else from another folder): a folder
// with an ignored file in it is moved only while ignored files are shown, as the file may not
// be ignored where it goes. A move refused after it is made is undone.
func (w *gitWorkspace) Rename(from, to string, check Check) error {
	src, dst, err := w.pair(from, to, check)
	if err != nil {
		return err
	}
	defer src.dir.Close()
	defer dst.dir.Close()
	var links []string
	if check != nil {
		var paths []string
		if err := moving(src.dir, src.name, src.abs(), "", src.real, dst.real, src.rootReal, &paths, &links); err != nil {
			return err
		}
		if len(paths) > 0 {
			if err := check(paths...); err != nil {
				return err
			}
		}
	}
	if err := os.Rename(src.abs(), dst.abs()); err != nil {
		return err
	}
	var leads []string
	for _, l := range links {
		to, err := leadsTo(src.rootReal, filepath.Join(dst.abs(), filepath.FromSlash(l)))
		if err == nil && to != nil {
			leads = append(leads, *to)
		}
		if err != nil {
			return undoMove(src, dst, err)
		}
	}
	if len(leads) > 0 {
		if err := check(leads...); err != nil {
			return undoMove(src, dst, err)
		}
	}
	return nil
}

// undoMove moves dst back to src, after the move was refused with err.
func undoMove(src, dst *entry, err error) error {
	if uerr := os.Rename(dst.abs(), src.abs()); uerr != nil {
		return errors.Join(err, fmt.Errorf("undoing the move: %w", uerr))
	}
	return err
}

// moving lists, for a move of the entry name in dir (rel inside what is moved, at abs) from
// under srel to under drel, the paths check goes for before the move: each entry in a folder
// (but .git entries and secret-looking ones, which aren't gone into) where it is and where it
// goes, and where each link leads from where it is; and the links, by rel.
func moving(dir *os.Root, name, abs, rel, srel, drel, rootReal string, paths, links *[]string) error {
	li, err := dir.Lstat(name)
	if err != nil {
		return err
	}
	switch {
	case li.Mode()&fs.ModeSymlink != 0:
		*links = append(*links, rel)
		to, err := leadsTo(rootReal, abs)
		if err != nil {
			return err
		}
		if to != nil {
			*paths = append(*paths, *to)
		}
	case li.IsDir():
		sub, err := enter(dir, name)
		if err != nil {
			return err
		}
		defer sub.Close()
		d, err := sub.Open(".")
		if err != nil {
			return err
		}
		names, err := d.Readdirnames(-1)
		d.Close()
		if err != nil {
			return err
		}
		for _, n := range names {
			if strings.EqualFold(n, ".git") || SecretName(n) {
				continue
			}
			r := path.Join(rel, n)
			*paths = append(*paths, path.Join(srel, r), path.Join(drel, r))
			if err := moving(sub, n, filepath.Join(abs, n), r, srel, drel, rootReal, paths, links); err != nil {
				return err
			}
		}
	}
	return nil
}

// leadsTo is where the link at abs leads, relative to the real root; nil if that is nowhere,
// outside the root (which a move leaves as it is) or the root itself (which is shown), and an
// error if it is in .git.
func leadsTo(rootReal, abs string) (*string, error) {
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, nil
	}
	to, err := inside(rootReal, real)
	if errors.Is(err, ErrOutside) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("%w: %s leads to %s", err, filepath.Base(abs), real)
	} else if to == "" {
		return nil, nil
	}
	return &to, nil
}

// Copy copies an entry to to, which must not exist; a directory is copied with everything in
// it but .git entries and secret-looking ones (see SecretName), which are never read. Symlinks
// are copied as links, and only ones that lead inside the root (and outside .git) both where
// they are and where they are copied to: a relative target means something else from another
// folder. check goes for every entry copied, where it is and where its copy goes, and for where
// each link leads from both: a folder with an ignored file in it is copied only while ignored
// files are shown, as the file's copy may not be ignored. A copy that is refused or fails part
// way is undone.
func (w *gitWorkspace) Copy(from, to string, check Check) error {
	src, dst, err := w.pair(from, to, check)
	if err != nil {
		return err
	}
	defer src.dir.Close()
	defer dst.dir.Close()
	var links []string
	m, err := copyEntry(src.dir, src.name, src.abs(), src.real, dst.dir, dst.name, dst.abs(), dst.real, src.rootReal, check, &links)
	// Even a copy that failed part way may have made links, so they are checked either way.
	if bad := checkCopiedLinks(src.rootReal, links, check); err == nil {
		err = bad
	}
	if err != nil && m != nil {
		if uerr := undo(dst.dir, m); uerr != nil {
			err = errors.Join(err, fmt.Errorf("undoing the copy: %w", uerr))
		}
	}
	return err
}

// made is an entry a copy made: its name, what it was when made, and for a directory the
// entries made in it.
type made struct {
	name string
	fi   fs.FileInfo
	kids []*made
}

// undo removes what a copy made in dir, entries before the directory they are in, through
// directories opened refusing links. An entry that is no longer the one made is left (and so is
// the directory it is in, which isn't empty), as is anything else put in a directory made.
func undo(dir *os.Root, m *made) error {
	fi, err := dir.Lstat(m.name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // a link checkCopiedLinks removed
	} else if err != nil {
		return err
	}
	if !os.SameFile(fi, m.fi) {
		return fmt.Errorf("%w: %s", ErrChanged, m.name)
	}
	if m.fi.IsDir() {
		sub, err := enter(dir, m.name)
		if err != nil {
			return err
		}
		var errs []error
		for i := len(m.kids) - 1; i >= 0; i-- {
			errs = append(errs, undo(sub, m.kids[i]))
		}
		sub.Close()
		if err := errors.Join(errs...); err != nil {
			return err
		}
	}
	return dir.Remove(m.name)
}

// checkCopiedLinks resolves the links a copy made, once all of it is there (a link may lead
// through another), and removes each that leads out of the root, into .git, nowhere, or where
// check (if any) refuses.
func checkCopiedLinks(rootReal string, links []string, check Check) error {
	var first error
	for _, l := range links {
		real, err := filepath.EvalSymlinks(l)
		if err == nil {
			var to string
			if to, err = inside(rootReal, real); err == nil && check != nil {
				err = check(to)
			}
		} else {
			err = fmt.Errorf("%w: a link that leads nowhere", ErrInvalidPath)
		}
		if err == nil {
			continue
		}
		if first == nil {
			rel, _ := filepath.Rel(rootReal, l)
			target, _ := os.Readlink(l)
			first = fmt.Errorf("%w: the copied link %s -> %s", err, filepath.ToSlash(rel), target)
		}
		if rerr := os.Remove(l); rerr != nil {
			first = errors.Join(first, rerr)
		}
	}
	return first
}

// copyEntry copies sname in sdir (srel from the real root) to dname in ddir (drel), and returns
// what it made, even when it fails part way (nil if it made nothing). The entries of a folder go
// by check (if any) before any is copied; so does where a link leads.
func copyEntry(sdir *os.Root, sname, sabs, srel string, ddir *os.Root, dname, dabs, drel, rootReal string, check Check, links *[]string) (*made, error) {
	li, err := sdir.Lstat(sname)
	if err != nil {
		return nil, err
	}
	// what describes dname, just made.
	what := func() (*made, error) {
		fi, err := ddir.Lstat(dname)
		if err != nil {
			return nil, err
		}
		return &made{name: dname, fi: fi}, nil
	}
	switch mode := li.Mode(); {
	case mode&fs.ModeSymlink != 0:
		real, err := filepath.EvalSymlinks(sabs)
		if err != nil {
			return nil, err
		}
		to, err := inside(rootReal, real)
		if err != nil {
			return nil, fmt.Errorf("%w: %s leads to %s", err, sname, real)
		}
		if check != nil {
			if err := check(to); err != nil {
				return nil, err
			}
		}
		target, err := os.Readlink(sabs)
		if err != nil {
			return nil, err
		}
		if err := os.Symlink(target, dabs); err != nil {
			return nil, err
		}
		*links = append(*links, dabs)
		return what()
	case mode.IsDir():
		if err := ddir.Mkdir(dname, mode.Perm()|0o700); err != nil {
			return nil, err
		}
		m, err := what()
		if err != nil {
			return nil, err
		}
		ssub, err := enter(sdir, sname)
		if err != nil {
			return m, err
		}
		defer ssub.Close()
		dsub, err := enter(ddir, dname)
		if err != nil {
			return m, err
		}
		defer dsub.Close()
		if fi, err := dsub.Stat("."); err != nil {
			return m, err
		} else if !os.SameFile(fi, m.fi) {
			return m, ErrChanged
		}
		d, err := ssub.Open(".")
		if err != nil {
			return m, err
		}
		names, err := d.Readdirnames(-1)
		d.Close()
		if err != nil {
			return m, err
		}
		kept, paths := names[:0], []string{}
		for _, n := range names {
			if !strings.EqualFold(n, ".git") && !SecretName(n) {
				kept = append(kept, n)
				paths = append(paths, path.Join(srel, n), path.Join(drel, n))
			}
		}
		if check != nil && len(paths) > 0 {
			if err := check(paths...); err != nil {
				return m, err
			}
		}
		for _, n := range kept {
			k, err := copyEntry(ssub, n, filepath.Join(sabs, n), path.Join(srel, n), dsub, n, filepath.Join(dabs, n), path.Join(drel, n), rootReal, check, links)
			if k != nil {
				m.kids = append(m.kids, k)
			}
			if err != nil {
				return m, err
			}
		}
		return m, nil
	case mode.IsRegular():
		in, err := sdir.Open(sname)
		if err != nil {
			return nil, err
		}
		defer in.Close()
		if fi, err := in.Stat(); err != nil {
			return nil, err
		} else if err := sameNoLink(sdir, sname, fi); err != nil {
			return nil, err
		}
		out, err := ddir.OpenFile(dname, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm())
		if err != nil {
			return nil, err
		}
		fi, err := out.Stat()
		if err != nil {
			out.Close()
			// Made with O_EXCL, so the entry is the file just made, unless it was swapped since.
			m, merr := what()
			return m, errors.Join(err, merr)
		}
		m := &made{name: dname, fi: fi}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return m, err
		}
		return m, out.Close()
	default:
		return nil, fmt.Errorf("%w: %s", ErrNotFile, sname)
	}
}

// MoveOut moves the entry at rel out of the root, to dst (an absolute path that must not exist):
// how a deleted entry goes to the trash. A symlink is moved, not what it leads to.
func (w *gitWorkspace) MoveOut(rel, dst string, check Check) error {
	e, err := w.entry(rel, false, check)
	if err != nil {
		return err
	}
	defer e.dir.Close()
	if _, err := e.dir.Lstat(e.name); err != nil {
		return err
	}
	return move(e.abs(), dst)
}

// MoveIn moves src (an absolute path outside the root) to rel, which must not exist: how an
// entry comes back from the trash. Missing directories on the way are made.
func (w *gitWorkspace) MoveIn(src, rel string, check Check) error {
	e, err := w.entry(rel, true, check)
	if err != nil {
		return err
	}
	defer e.dir.Close()
	if _, err := e.dir.Lstat(e.name); err == nil {
		return fmt.Errorf("%w: %s", fs.ErrExist, rel)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return move(src, e.abs())
}

// Stand-ins for tests, which can't put the two ends of a move on different disks.
var rename, removeAll = os.Rename, os.RemoveAll

// beforeWriteOpen runs in WriteFile between the check of the entry and its opening, for tests
// that swap the entry there.
var beforeWriteOpen = func() {}

// move renames src to dst, or copies and removes it when they are on different disks (the
// state directory of a linked worktree may be on another one). A copy that fails is removed; a
// complete copy is kept when removing src fails (ErrPartlyMoved), as src may be partly gone.
func move(src, dst string) error {
	err := rename(src, dst)
	if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	if err := copyAll(src, dst); err != nil {
		removeAll(dst)
		return err
	}
	if err := removeAll(src); err != nil {
		return fmt.Errorf("%w: %w", ErrPartlyMoved, err)
	}
	return nil
}

// copyAll copies a file, link or directory between two absolute paths, links as links.
func copyAll(src, dst string) error {
	li, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch mode := li.Mode(); {
	case mode&fs.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dst)
	case mode.IsDir():
		if err := os.Mkdir(dst, mode.Perm()|0o700); err != nil {
			return err
		}
		names, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, n := range names {
			if err := copyAll(filepath.Join(src, n.Name()), filepath.Join(dst, n.Name())); err != nil {
				return err
			}
		}
		return nil
	case mode.IsRegular():
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	default:
		return fmt.Errorf("%w: %s", ErrNotFile, src)
	}
}
