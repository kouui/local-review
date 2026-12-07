package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"

	"github.com/kouui/local-review/internal/git"
)

// fsFixture is a root with a few files and folders, a .git directory, a folder outside the root
// with a secret in it, and symlinks: one inside, two that lead out, one into .git.
func fsFixture(t *testing.T) (ws *gitWorkspace, root, outside string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(base, "repo")
	outside = filepath.Join(base, "secret")
	for p, s := range map[string]string{
		"repo/a.txt":           "alpha\n",
		"repo/dir/b.txt":       "beta\n",
		"repo/dir/sub/c.txt":   "gamma\n",
		"repo/dir/.git":        "gitdir: elsewhere\n",
		"repo/.git/config":     "[core]\n",
		"secret/id_rsa":        "PRIVATE\n",
		"repo/empty/.keep-dir": "",
	} {
		p = filepath.Join(base, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]string{
		"dir/link.txt": "b.txt",
		"key":          filepath.Join(outside, "id_rsa"),
		"out":          outside,
		"gitlink":      ".git",
	} {
		if err := os.Symlink(target, filepath.Join(root, filepath.FromSlash(name))); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	return &gitWorkspace{repo: &git.Repo{Root: root}}, root, outside
}

// snapshot is every entry under dir: its path, and its content or link target.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(p)
			out[rel] = "-> " + target
		case d.IsDir():
			out[rel] = "/"
		case !d.Type().IsRegular():
			out[rel] = d.Type().String() // reading a pipe would wait for a writer
		default:
			data, _ := os.ReadFile(p)
			out[rel] = string(data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameTree(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	var diff []string
	for k, v := range before {
		if after[k] != v {
			diff = append(diff, k)
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			diff = append(diff, k)
		}
	}
	sort.Strings(diff)
	if len(diff) > 0 {
		t.Errorf("%s changed the disk: %v", what, diff)
	}
}

func TestClean(t *testing.T) {
	for in, want := range map[string]string{"a.txt": "a.txt", "dir//b.txt": "dir/b.txt", "dir/./x/../b.txt": "dir/b.txt", "dir/": "dir"} {
		if got, err := Clean(in); err != nil || got != want {
			t.Errorf("Clean(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for in, want := range map[string]error{
		"": ErrInvalidPath, ".": ErrInvalidPath, "a/..": ErrInvalidPath, "a\x00b": ErrInvalidPath, `a\b`: ErrInvalidPath,
		"../x": ErrOutside, "a/../../x": ErrOutside, "/etc/passwd": ErrOutside, "..": ErrOutside,
		".git": ErrGitDir, ".git/config": ErrGitDir, "sub/.GIT/x": ErrGitDir, "a/.git": ErrGitDir,
	} {
		if _, err := Clean(in); !errors.Is(err, want) {
			t.Errorf("Clean(%q) = %v; want %v", in, err, want)
		}
	}
}

// Every operation refuses paths that leave the root, reach into .git (by name or through a
// link), or carry a NUL byte, and leaves the disk as it was.
func TestFileOperationsStayInsideTheRoot(t *testing.T) {
	ws, root, outside := fsFixture(t)
	base := filepath.Dir(root)
	bad := []string{"../x", "../secret/id_rsa", "/tmp/x", filepath.Join(outside, "x"), "out/x", "out/id_rsa", "key/x",
		".git/config", ".git/x", "dir/.git", "gitlink/config", "gitlink/x", "a\x00b", "", "."}
	before := snapshot(t, base)
	try := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Errorf("%s was allowed", what)
		} else if !errors.Is(err, ErrOutside) && !errors.Is(err, ErrGitDir) && !errors.Is(err, ErrInvalidPath) && !errors.Is(err, ErrSecret) {
			t.Errorf("%s: %v; want ErrOutside, ErrGitDir, ErrInvalidPath or ErrSecret (id_rsa)", what, err)
		}
	}
	for _, p := range bad {
		try("CreateFile "+p, ws.CreateFile(p, []byte("x"), nil))
		try("Mkdir "+p, ws.Mkdir(p, nil))
		try("Rename a.txt to "+p, ws.Rename("a.txt", p, nil))
		try("Copy a.txt to "+p, ws.Copy("a.txt", p, nil))
		try("Copy dir to "+p, ws.Copy("dir", p, nil))
		try("MoveIn to "+p, ws.MoveIn(filepath.Join(outside, "id_rsa"), p, nil))
		if p != "out/x" && p != "key/x" && p != ".git/x" && p != "gitlink/x" {
			try("Rename "+p, ws.Rename(p, "moved", nil))
			try("Copy "+p, ws.Copy(p, "copied", nil))
			try("MoveOut "+p, ws.MoveOut(p, filepath.Join(base, "trash"), nil))
		}
	}
	// Writing through a link that leads out, or into .git, is refused too.
	for _, p := range []string{"key", "out/id_rsa", "gitlink/config", ".git/config"} {
		try("WriteFile "+p, ws.WriteFile(p, []byte("pwned"), nil))
	}
	// A link that leads out isn't copied (its copy would lead out too).
	try("Copy key", ws.Copy("key", "key2", nil))
	sameTree(t, "a refused operation", before, snapshot(t, base))
}

// TestCopiedLinksAreCheckedWhereTheyGo copies links whose relative targets lead inside the root
// where they are, but out of it or into .git from where they are copied to: each copy is
// refused, and nothing is left behind, not even the rest of a folder copy.
func TestCopiedLinksAreCheckedWhereTheyGo(t *testing.T) {
	ws, root, _ := fsFixture(t)
	for p, s := range map[string]string{"secret/id_rsa": "decoy\n", "d/gitlink/config": "decoy\n", "x/e/ok.txt": "ok\n"} {
		p = filepath.Join(root, filepath.FromSlash(p))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	for name, target := range map[string]string{
		"d/peek":     "../secret/id_rsa", // repo/secret/id_rsa here; base/secret/id_rsa from the root
		"d/cfg":      "gitlink/config",   // d/gitlink/config here; .git/config through the root's gitlink
		"x/e/peek":   "../../secret/id_rsa",
		"x/e/inside": "ok.txt",
	} {
		if err := os.Symlink(target, filepath.Join(root, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	before := snapshot(t, root)
	if err := ws.Copy("d/peek", "peek", nil); !errors.Is(err, ErrOutside) {
		t.Errorf("copying a link that would lead out: %v; want ErrOutside", err)
	}
	if err := ws.Copy("d/cfg", "cfg", nil); !errors.Is(err, ErrGitDir) {
		t.Errorf("copying a link that would lead into .git: %v; want ErrGitDir", err)
	}
	sameTree(t, "a refused link copy", before, snapshot(t, root))

	// A folder: its links are checked once all of it is copied, and the whole copy is undone.
	if err := ws.Copy("x/e", "e", nil); !errors.Is(err, ErrOutside) {
		t.Errorf("copying a folder with a link that would lead out: %v; want ErrOutside", err)
	}
	sameTree(t, "a refused folder copy", before, snapshot(t, root))
}

// TestRefusedFolderCopyLeavesNothing copies folders that are refused part way (a link that leads
// out where it is, an entry that can't be copied) after some of their entries are copied: the
// copy is undone, and the disk is as it was.
func TestRefusedFolderCopyLeavesNothing(t *testing.T) {
	ws, root, outside := fsFixture(t)
	base := filepath.Dir(root)
	for _, p := range []string{"f/a.txt", "f/sub/b.txt", "f/sub/deeper/c.txt", "f/z.txt", "g/a.txt", "g/sub/b.txt"} {
		p = filepath.Join(root, filepath.FromSlash(p))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x\n"), 0o644)
	}
	if err := os.Symlink(filepath.Join(outside, "id_rsa"), filepath.Join(root, "f", "sub", "key")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(root, "g", "sub", "pipe"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, base)
	if err := ws.Copy("f", "f2", nil); !errors.Is(err, ErrOutside) {
		t.Errorf("copying a folder with a link that leads out: %v; want ErrOutside", err)
	}
	if err := ws.Copy("g", "g2", nil); !errors.Is(err, ErrNotFile) {
		t.Errorf("copying a folder with a pipe in it: %v; want ErrNotFile", err)
	}
	sameTree(t, "a refused folder copy", before, snapshot(t, base))
}

func TestFileOperations(t *testing.T) {
	ws, root, outside := fsFixture(t)
	read := func(p string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	gone := func(p string) {
		t.Helper()
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(p))); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s should be gone: %v", p, err)
		}
	}
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	exists := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, fs.ErrExist) {
			t.Errorf("%s: %v; want fs.ErrExist", what, err)
		}
	}

	// create, with the folders on the way; again is a conflict.
	must("create", ws.CreateFile("new/deep/n.txt", []byte("new\n"), nil))
	if read("new/deep/n.txt") != "new\n" {
		t.Error("created file has the wrong content")
	}
	exists("create over a file", ws.CreateFile("a.txt", []byte("x"), nil))
	exists("create over a folder", ws.CreateFile("dir", []byte("x"), nil))
	if read("a.txt") != "alpha\n" {
		t.Error("a failed create changed the file")
	}

	// write replaces content; through an inside link it writes where the link leads.
	must("write", ws.WriteFile("a.txt", []byte("ALPHA\n"), nil))
	must("write through a link", ws.WriteFile("dir/link.txt", []byte("BETA\n"), nil))
	if read("a.txt") != "ALPHA\n" || read("dir/b.txt") != "BETA\n" {
		t.Error("write didn't land")
	}
	if fi, _ := os.Lstat(filepath.Join(root, "dir/link.txt")); fi.Mode()&fs.ModeSymlink == 0 {
		t.Error("the link was replaced by a file")
	}
	if err := ws.WriteFile("missing.txt", []byte("x"), nil); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("write to a missing file: %v; want fs.ErrNotExist", err)
	}
	if err := ws.WriteFile("dir", []byte("x"), nil); err == nil {
		t.Error("write to a folder was allowed")
	}

	// mkdir, nested; again is a conflict.
	must("mkdir", ws.Mkdir("m1/m2", nil))
	if fi, err := os.Stat(filepath.Join(root, "m1/m2")); err != nil || !fi.IsDir() {
		t.Error("mkdir didn't make the folder")
	}
	exists("mkdir again", ws.Mkdir("m1/m2", nil))
	exists("mkdir over a file", ws.Mkdir("a.txt", nil))

	// rename a file, move it into a folder; a taken name is a conflict; a folder can't go inside itself.
	must("rename", ws.Rename("a.txt", "a2.txt", nil))
	gone("a.txt")
	must("move", ws.Rename("a2.txt", "m1/a2.txt", nil))
	if read("m1/a2.txt") != "ALPHA\n" {
		t.Error("moved file has the wrong content")
	}
	exists("rename onto a file", ws.Rename("m1/a2.txt", "dir/b.txt", nil))
	if read("m1/a2.txt") != "ALPHA\n" || read("dir/b.txt") != "BETA\n" {
		t.Error("a refused rename changed a file")
	}
	if err := ws.Rename("dir", "dir/sub/dir", nil); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("moving a folder into itself: %v; want ErrInvalidPath", err)
	}
	if err := ws.Rename("nope", "nope2", nil); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("renaming a missing entry: %v; want fs.ErrNotExist", err)
	}
	if err := ws.Rename("m1/a2.txt", "nowhere/a2.txt", nil); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("moving into a missing folder: %v; want fs.ErrNotExist", err)
	}
	// A symlink is renamed itself, even one that leads out.
	must("rename a link", ws.Rename("key", "key2", nil))
	if target, err := os.Readlink(filepath.Join(root, "key2")); err != nil || target != filepath.Join(outside, "id_rsa") {
		t.Errorf("the link moved wrongly: %q, %v", target, err)
	}

	// copy a folder, recursively: files, subfolders and inside links, but not .git.
	must("copy a folder", ws.Copy("dir", "dir2", nil))
	got := snapshot(t, filepath.Join(root, "dir2"))
	want := map[string]string{".": "/", "b.txt": "BETA\n", "sub": "/", "sub/c.txt": "gamma\n", "link.txt": "-> b.txt"}
	sameTree(t, "copying a folder", want, got)
	exists("copy onto a folder", ws.Copy("dir", "dir2", nil))
	if err := ws.Copy("dir", "dir/sub/dir", nil); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("copying a folder into itself: %v; want ErrInvalidPath", err)
	}
	must("copy a file", ws.Copy("dir/b.txt", "b-copy.txt", nil))
	if read("b-copy.txt") != "BETA\n" || read("dir/b.txt") != "BETA\n" {
		t.Error("copied file is wrong")
	}

	// delete moves out (a link is moved, not followed); restore moves back in; a taken path is a conflict.
	trash := t.TempDir()
	must("delete a folder", ws.MoveOut("dir2", filepath.Join(trash, "1"), nil))
	gone("dir2")
	must("delete a link", ws.MoveOut("key2", filepath.Join(trash, "2"), nil))
	if data, err := os.ReadFile(filepath.Join(outside, "id_rsa")); err != nil || string(data) != "PRIVATE\n" {
		t.Error("deleting a link touched what it leads to")
	}
	must("restore a folder", ws.MoveIn(filepath.Join(trash, "1"), "dir2", nil))
	if read("dir2/sub/c.txt") != "gamma\n" {
		t.Error("restored folder is wrong")
	}
	must("restore under a missing folder", ws.MoveIn(filepath.Join(trash, "2"), "back/key", nil))
	if _, err := os.Readlink(filepath.Join(root, "back/key")); err != nil {
		t.Error("restored link isn't a link")
	}
	must("delete again", ws.MoveOut("dir2", filepath.Join(trash, "3"), nil))
	must("make the path taken", ws.Mkdir("dir2", nil))
	exists("restore onto a taken path", ws.MoveIn(filepath.Join(trash, "3"), "dir2", nil))
	if _, err := os.Stat(filepath.Join(trash, "3", "sub", "c.txt")); err != nil {
		t.Error("a refused restore lost the trashed entry")
	}
	if err := ws.MoveOut("nope", filepath.Join(trash, "4"), nil); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("deleting a missing entry: %v; want fs.ErrNotExist", err)
	}
}

// Another hard link to the same file is a taken name, not the file under another spelling: on
// Unix, renaming one link onto another succeeds and leaves both names in place. Only a change
// of letter case on a case-insensitive disk renames onto what is there already.
func TestRenameOntoAHardLinkIsRefused(t *testing.T) {
	ws, root, _ := fsFixture(t)
	at := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
	if err := os.Link(at("a.txt"), at("dir/a-link.txt")); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	link := func(to string) {
		t.Helper()
		if err := os.Link(at("a.txt"), at(to)); err != nil {
			t.Fatal(err)
		}
	}
	link("b.txt")
	// The same name in another case is a second entry where the disk tells case apart.
	caseSensitive := true
	if _, err := os.Lstat(at("A.TXT")); err == nil {
		caseSensitive = false
	} else {
		link("A.txt")
	}
	for _, to := range []string{"b.txt", "dir/a-link.txt", "A.txt"} {
		if to == "A.txt" && !caseSensitive {
			continue
		}
		if err := ws.Rename("a.txt", to, nil); !errors.Is(err, fs.ErrExist) {
			t.Errorf("Rename(a.txt, %s) onto a hard link: %v; want fs.ErrExist", to, err)
		}
		if err := ws.Copy("a.txt", to, nil); !errors.Is(err, fs.ErrExist) {
			t.Errorf("Copy(a.txt, %s) onto a hard link: %v; want fs.ErrExist", to, err)
		}
		for _, p := range []string{"a.txt", to} {
			if _, err := os.Lstat(at(p)); err != nil {
				t.Errorf("after Rename(a.txt, %s): %s is gone: %v", to, p, err)
			}
		}
	}
	if caseSensitive {
		t.Log("case-sensitive disk: a rename that only changes case is not tried")
		return
	}
	if err := ws.Rename("dir/sub/c.txt", "dir/sub/C.txt", nil); err != nil {
		t.Fatalf("a rename that only changes case: %v", err)
	}
	if names := entries(t, at("dir/sub")); len(names) != 1 || names[0] != "C.txt" {
		t.Errorf("after the case-only rename dir/sub has %v; want [C.txt]", names)
	}
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range des {
		names = append(names, d.Name())
	}
	return names
}

func TestCopyAllAcrossDisks(t *testing.T) {
	// move's fallback for another disk: copy (links as links), then remove.
	src := filepath.Join(t.TempDir(), "src")
	for p, s := range map[string]string{"x.txt": "x", "d/y.txt": "y"} {
		p = filepath.Join(src, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	if err := os.Symlink("x.txt", filepath.Join(src, "l")); err != nil {
		t.Skip(err)
	}
	dst := filepath.Join(t.TempDir(), "dst")
	if err := copyAll(src, dst); err != nil {
		t.Fatal(err)
	}
	got := snapshot(t, dst)
	if got["x.txt"] != "x" || got["d/y.txt"] != "y" || got["l"] != "-> x.txt" || len(got) != 5 {
		t.Errorf("copyAll: %v", got)
	}
	if strings.Contains(got["l"], src) {
		t.Error("a relative link became absolute")
	}
}

func TestMoveAcrossDisksKeepsACompleteCopy(t *testing.T) {
	// Removing the original after the copy fails partway (a folder in it can't be written): the
	// copy is all that is left of the removed part, so it is kept and the error says so.
	t.Cleanup(func() { rename, removeAll = os.Rename, os.RemoveAll })
	rename = func(src, dst string) error {
		return &os.LinkError{Op: "rename", Old: src, New: dst, Err: syscall.EXDEV}
	}
	removeAll = func(p string) error {
		if strings.HasSuffix(p, "src") {
			os.Remove(filepath.Join(p, "x.txt"))
			return &fs.PathError{Op: "unlinkat", Path: filepath.Join(p, "d"), Err: syscall.EACCES}
		}
		return os.RemoveAll(p)
	}
	src := filepath.Join(t.TempDir(), "src")
	for p, s := range map[string]string{"x.txt": "x", "d/y.txt": "y"} {
		p = filepath.Join(src, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	dst := filepath.Join(t.TempDir(), "dst")
	if err := move(src, dst); !errors.Is(err, ErrPartlyMoved) || !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("move with the original partly left: %v", err)
	}
	if got := snapshot(t, dst); got["x.txt"] != "x" || got["d/y.txt"] != "y" {
		t.Errorf("the copy wasn't kept: %v", got)
	}
}

func TestWriteFileSwappedForALinkChangesNothing(t *testing.T) {
	// A file replaced with a link into .git after WriteFile checked it: os.Root lets the open
	// follow the link, so the write must not touch what it leads to before it is refused.
	ws, root, _ := fsFixture(t)
	t.Cleanup(func() { beforeWriteOpen = func() {} })
	beforeWriteOpen = func() {
		p := filepath.Join(root, "a.txt")
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(".git/config", p); err != nil {
			t.Fatal(err)
		}
	}
	if err := ws.WriteFile("a.txt", []byte("new\n"), nil); !errors.Is(err, ErrChanged) {
		t.Errorf("writing a file swapped for a link: %v; want ErrChanged", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, ".git", "config")); err != nil || string(data) != "[core]\n" {
		t.Errorf(".git/config is now %q (%v)", data, err)
	}
}
