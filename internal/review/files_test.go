package review

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/kouui/local-review/internal/anchor"
	"github.com/kouui/local-review/internal/testutil"
	"github.com/kouui/local-review/internal/textutil"
	"github.com/kouui/local-review/internal/workspace"
)

type obj = map[string]any

func (f *fixture) read(p string) string {
	f.T.Helper()
	data, err := os.ReadFile(filepath.Join(f.Dir, filepath.FromSlash(p)))
	if err != nil {
		f.T.Fatal(err)
	}
	return string(data)
}

// comment is a comment as the page lists it: annotated.
func (f *fixture) comment(id string) *Comment {
	f.T.Helper()
	st := f.state()
	f.repo.AnnotateComments(st.Comments)
	c, err := FindComment(st, id)
	if err != nil {
		f.T.Fatal(err)
	}
	return c
}

func (f *fixture) hash(p string) string {
	f.T.Helper()
	return must[*FileContent](f.T.(*testing.T))(f.repo.SnapshotFile(p, "")).Hash
}

// intervening is a workspace where another writer (the agent) changes a file right after a save
// wrote it: the first read after a WriteFile finds the other writer's text.
type intervening struct {
	workspace.Workspace
	path, text string
	wrote      bool
}

func (w *intervening) WriteFile(rel string, data []byte, check workspace.Check) error {
	err := w.Workspace.WriteFile(rel, data, check)
	w.wrote = err == nil
	return err
}

func (w *intervening) ReadFileChecked(rel string, limit int64, check workspace.Check) ([]byte, int64, error) {
	if w.wrote {
		w.wrote = false
		if err := w.Workspace.WriteFile(w.path, []byte(w.text), nil); err != nil {
			return nil, 0, err
		}
	}
	return w.Workspace.ReadFileChecked(rel, limit, check)
}

func TestSaveFileAnswersWithWhatItWrote(t *testing.T) {
	f := setup(t)
	other := "// the agent's edit\n" + testutil.FooV2
	f.repo.WS = &intervening{Workspace: f.repo.WS, path: "Foo.kt", text: other}

	edited := "// mine\n" + testutil.FooV2
	fc := must[*FileContent](t)(f.repo.SaveFile("Foo.kt", f.hash("Foo.kt"), edited))
	// The answer is the saved text and its hash, not the other writer's file.
	eq(t, *fc.Text, edited)
	eq(t, fc.Hash, blobID([]byte(edited)))
	eq(t, fc.Size, int64(len(edited)))
	if !fc.Editable {
		t.Fatal("the saved file is not editable")
	}
	// So the editor's next save, from that hash, is a conflict: the agent's edit is kept.
	_, err := f.repo.SaveFile("Foo.kt", fc.Hash, edited+"// more\n")
	var conflict *ConflictError
	if !errors.As(err, &conflict) || conflict.Hash != blobID([]byte(other)) {
		t.Fatalf("save after another write: %v; want a conflict", err)
	}
	eq(t, f.read("Foo.kt"), other)
}

func TestSaveFileChecksTheHashAndMovesComments(t *testing.T) {
	f := setup(t)
	// Line 6 of Foo.kt is "    return 42 // magic"; a quote of "fun b"; and the same line at
	// main's commit, which must stay where it was made.
	line := f.add(Data{"target": obj{"path": "Foo.kt"}, "selector": obj{"type": "lines", "line": 6}, "body": "line"})
	quote := f.add(Data{"target": obj{"path": "Foo.kt"}, "selector": obj{"type": "text-quote", "exact": "fun b"}, "body": "quote"})
	pinned := f.add(Data{"target": obj{"path": "Foo.kt", "rev": "main"}, "selector": obj{"type": "lines", "line": 6}, "body": "pinned"})
	ref := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "about this", "ref": obj{"target": obj{"path": "Foo.kt"}, "selector": obj{"type": "lines", "line": 6}}}))

	opened := f.hash("Foo.kt")
	edited := "// one\n// two\n// three\n" + testutil.FooV2
	// A stale hash is a conflict, with the hash now; the file is left alone.
	_, err := f.repo.SaveFile("Foo.kt", "0000", edited)
	var conflict *ConflictError
	if !errors.As(err, &conflict) || conflict.Hash != opened {
		t.Fatalf("stale If-Match: %v; want a conflict with hash %s", err, opened)
	}
	eq(t, f.read("Foo.kt"), testutil.FooV2)
	if _, err := f.repo.SaveFile("Foo.kt", "", edited); err == nil {
		t.Fatal("a save without If-Match was allowed")
	}

	fc := must[*FileContent](t)(f.repo.SaveFile("Foo.kt", opened, edited))
	eq(t, f.read("Foo.kt"), edited)
	eq(t, fc.Hash, f.hash("Foo.kt"))
	// The stored anchors moved down three lines (not just found there when listed).
	c := f.comment(line.ID)
	eq(t, c.Selector.Anchor.Line, 9)
	eq(t, *c.CurrentLine, 9)
	eq(t, c.Selector.Anchor.Before, []string{"}", "", "fun b() {"})
	q := f.comment(quote.ID)
	eq(t, q.Selector.Quote.Position, strings.Index(edited, "fun b"))
	eq(t, *q.CurrentLine, 8)
	p := f.comment(pinned.ID)
	eq(t, p.Selector.Anchor.Line, 6)
	eq(t, f.state().Chat[0].Ref.Value.Selector.Anchor.Line, 9)
	_ = ref

	// The old hash no longer matches; * overwrites whatever is there.
	if _, err := f.repo.SaveFile("Foo.kt", opened, testutil.FooV2); !errors.As(err, &conflict) {
		t.Fatalf("an old hash after a save: %v; want a conflict", err)
	}
	must[*FileContent](t)(f.repo.SaveFile("Foo.kt", "*", testutil.FooV2))
	eq(t, f.read("Foo.kt"), testutil.FooV2)
	eq(t, f.comment(line.ID).Selector.Anchor.Line, 6)

	// An edit of the commented line itself leaves the comment outdated, its anchor as it was.
	must[*FileContent](t)(f.repo.SaveFile("Foo.kt", "*", strings.Replace(testutil.FooV2, "42 // magic", "7", 1)))
	c = f.comment(line.ID)
	eq(t, c.Outdated, true)
	eq(t, c.Selector.Anchor.LineText, "    return 42 // magic")

	// Missing, binary and too-large files aren't saved.
	if _, err := f.repo.SaveFile("nope.kt", "*", "x"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("saving a missing file: %v", err)
	}
	f.Write("bin.dat", "a\x00b")
	if _, err := f.repo.SaveFile("bin.dat", "*", "x"); !errors.Is(err, ErrNotEditable) {
		t.Errorf("saving a binary file: %v", err)
	}
	f.Write("big.txt", strings.Repeat("x", MaxFileSize+1))
	if _, err := f.repo.SaveFile("big.txt", "*", "x"); !errors.Is(err, ErrNotEditable) {
		t.Errorf("saving a too-large file: %v", err)
	}
	if _, err := f.repo.SaveFile("Foo.kt", "*", strings.Repeat("x", MaxFileSize+1)); !errors.Is(err, ErrNotEditable) {
		t.Errorf("saving too much text: %v", err)
	}
}

// A file the editor doesn't open is read-only to a save too, even one with If-Match: * (the
// conflict dialog's Overwrite, after the file changed on disk into one the editor can't open).
func TestEditable(t *testing.T) {
	f := setup(t)
	for name, want := range map[string]bool{"lf.txt": true, "crlf.txt": true, "mixed.txt": false, "cr.txt": false, "latin1.txt": false} {
		text := map[string]string{"lf.txt": "a\nb\n", "crlf.txt": "a\r\nb\r\n", "mixed.txt": "a\r\nb\n", "cr.txt": "a\rb", "latin1.txt": "caf\xe9\n"}[name]
		f.Write(name, text)
		fc := must[*FileContent](t)(f.repo.SnapshotFile(name, ""))
		eq(t, fc.Editable, want)
		_, err := f.repo.SaveFile(name, fc.Hash, "x\n")
		if errors.Is(err, ErrNotEditable) == want {
			t.Errorf("saving %s (editable %v): %v", name, want, err)
		}
		if !want {
			eq(t, f.read(name), text)
			if _, err := f.repo.SaveFile(name, "*", "x\n"); !errors.Is(err, ErrNotEditable) {
				t.Errorf("overwriting %s: %v", name, err)
			}
			// Opened before it changed into this: a conflict, which the editor offers to reload.
			var conflict *ConflictError
			if _, err := f.repo.SaveFile(name, blobID([]byte("a\n")), "x\n"); !errors.As(err, &conflict) || conflict.Hash != fc.Hash {
				t.Errorf("saving %s opened before it changed: %v", name, err)
			}
		}
	}
	eq(t, must[*FileContent](t)(f.repo.SnapshotFile("Foo.kt", "main")).Editable, false)
}

func TestRenameTakesCommentsAlong(t *testing.T) {
	f := setup(t)
	f.Write("pkg/x.txt", "one\ntwo\n")
	onFoo := f.add(Data{"file": "Foo.kt", "side": "new", "line": 6, "body": "foo"})
	onX := f.add(Data{"target": obj{"path": "pkg/x.txt"}, "selector": obj{"type": "file"}, "body": "x"})
	old := f.add(Data{"file": "Foo.kt", "side": "old", "line": 6, "old_rev": "main", "body": "old side"})
	must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "see", "ref": obj{"target": obj{"path": "pkg/x.txt"}, "selector": obj{"type": "lines", "line": 2}}}))
	must[*ReviewRecord](t)(f.repo.Submit(""))

	eq(t, must[string](t)(f.repo.Mkdir("src")), "src")
	eq(t, must[string](t)(f.repo.Rename("Foo.kt", "src/Bar.kt")), "src/Bar.kt")
	eq(t, f.comment(onFoo.ID).Target.Path, "src/Bar.kt")
	eq(t, f.comment(onFoo.ID).Outdated, false)
	eq(t, *f.comment(onFoo.ID).CurrentLine, 6)
	// The old side of a diff is main's file, still at the old path.
	eq(t, f.comment(old.ID).Target.Path, "Foo.kt")
	if out := f.list(ListOptions{}); !strings.Contains(out, "src/Bar.kt:6") {
		t.Errorf("list doesn't show the new path:\n%s", out)
	}

	// A folder takes what is in it along.
	must[string](t)(f.repo.Rename("pkg", "src/pkg2"))
	eq(t, f.comment(onX.ID).Target.Path, "src/pkg2/x.txt")
	eq(t, f.comment(onX.ID).Outdated, false)
	eq(t, f.state().Chat[0].Ref.Value.Target.Path, "src/pkg2/x.txt")

	// A refused rename changes no comment.
	f.Write("taken.kt", "x\n")
	if _, err := f.repo.Rename("src/Bar.kt", "taken.kt"); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("rename onto a file: %v", err)
	}
	eq(t, f.comment(onFoo.ID).Target.Path, "src/Bar.kt")
	if _, err := f.repo.Rename("src/Bar.kt", "../Bar.kt"); !errors.Is(err, workspace.ErrOutside) {
		t.Fatalf("rename out of the worktree: %v", err)
	}
	eq(t, f.comment(onFoo.ID).Target.Path, "src/Bar.kt")
}

// countBranchLookups puts a git on PATH that counts `git rev-parse --abbrev-ref HEAD` (what
// git.Repo.Branch runs) before running the real git, and returns the count so far.
func countBranchLookups(t *testing.T) func() int {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the counting git is a shell script")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "branch-lookups")
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" rev-parse --abbrev-ref HEAD \"*) echo >> '%s' ;; esac\nexec '%s' \"$@\"\n", log, real)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() int {
		data, err := os.ReadFile(log)
		if errors.Is(err, fs.ErrNotExist) {
			return 0
		}
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(data), "\n")
	}
}

func TestFileOperationsLookUpTheBranchOnce(t *testing.T) {
	f := setup(t)
	// Many comments and chat references on the checked-out branch (feature) and on another one.
	const n = 100
	if err := f.repo.Store.Modify(func(st *State) (bool, error) {
		for i := range n {
			for _, branch := range []string{"feature", "other"} {
				loc := Location{Target: &Target{Path: "Foo.kt", Rev: Worktree}, Selector: &anchor.Selector{Type: anchor.TypeFile}}
				st.Comments = append(st.Comments, &Comment{ID: fmt.Sprintf("%s-%d", branch, i), Status: "draft",
					Author: Reviewer, Body: "x", Replies: []Reply{}, Location: loc, Branch: textutil.Set(branch)})
				st.Chat = append(st.Chat, &ChatMessage{ID: fmt.Sprintf("chat-%s-%d", branch, i), Author: Reviewer,
					Body: "x", Branch: textutil.Set(branch), Ref: textutil.Set(Ref{Location: loc, Branch: textutil.Set(branch)})})
			}
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}

	lookups := countBranchLookups(t)
	must[*FileContent](t)(f.repo.SaveFile("Foo.kt", "*", "// edited\n"+testutil.FooV2))
	eq(t, lookups(), 1)
	must[string](t)(f.repo.Rename("Foo.kt", "Bar.kt"))
	eq(t, lookups(), 2)
	// Only the checked-out branch's comments and references went along.
	st := f.state()
	for _, c := range st.Comments {
		eq(t, c.Target.Path, map[string]string{"feature": "Bar.kt", "other": "Foo.kt"}[c.Branch.Get()])
	}
	for _, m := range st.Chat {
		eq(t, m.Ref.Value.Target.Path, map[string]string{"feature": "Bar.kt", "other": "Foo.kt"}[m.Ref.Value.Branch.Get()])
	}
}

func TestDeleteAndRestore(t *testing.T) {
	f := setup(t)
	f.Write("docs/a.md", "# A\n\nalpha\n")
	f.Write("docs/b.md", "# B\n")
	onLine := f.add(Data{"target": obj{"path": "docs/a.md"}, "selector": obj{"type": "lines", "line": 3}, "body": "line"})
	onFile := f.add(Data{"target": obj{"path": "New File.md"}, "selector": obj{"type": "file"}, "body": "file"})

	item := must[*TrashItem](t)(f.repo.Delete("New File.md"))
	eq(t, item.Path, "New File.md")
	eq(t, item.Dir, false)
	eq(t, f.comment(onFile.ID).Outdated, true)
	dir := must[*TrashItem](t)(f.repo.Delete("docs"))
	eq(t, dir.Dir, true)
	eq(t, f.comment(onLine.ID).Outdated, true)
	if _, err := os.Stat(filepath.Join(f.Dir, "docs")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("deleted folder is still there")
	}
	// The trash lists the latest first, from <state dir>/trash.
	trash := must[[]TrashItem](t)(f.repo.Trash())
	eq(t, []string{trash[0].ID, trash[1].ID}, []string{dir.ID, item.ID})
	if _, err := os.Stat(filepath.Join(f.repo.Store.Dir, "trash", dir.ID, "entry", "a.md")); err != nil {
		t.Fatal("the trash doesn't hold the folder")
	}

	must[*TrashItem](t)(f.repo.Restore(dir.ID))
	eq(t, f.read("docs/a.md"), "# A\n\nalpha\n")
	eq(t, f.comment(onLine.ID).Outdated, false)
	eq(t, *f.comment(onLine.ID).CurrentLine, 3)
	eq(t, len(must[[]TrashItem](t)(f.repo.Trash())), 1)

	// Something in its place: a conflict, and the item stays in the trash.
	f.Write("New File.md", "someone else's\n")
	if _, err := f.repo.Restore(item.ID); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("restore onto a taken path: %v", err)
	}
	eq(t, f.read("New File.md"), "someone else's\n")
	eq(t, len(must[[]TrashItem](t)(f.repo.Trash())), 1)
	os.Remove(filepath.Join(f.Dir, "New File.md"))
	must[*TrashItem](t)(f.repo.Restore(item.ID))
	eq(t, f.read("New File.md"), "untracked new\n")
	eq(t, f.comment(onFile.ID).Outdated, false)

	for _, bad := range []string{"../x", "..", "", item.ID} {
		if _, err := f.repo.Restore(bad); err == nil {
			t.Errorf("Restore(%q) was allowed", bad)
		}
	}
	if _, err := f.repo.Delete("nope"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("deleting a missing file: %v", err)
	}
	if _, err := f.repo.Delete(".git/config"); !errors.Is(err, workspace.ErrGitDir) {
		t.Errorf("deleting .git/config: %v", err)
	}

	// clean empties the trash (a dry run only counts it).
	must[*TrashItem](t)(f.repo.Delete("docs/b.md"))
	out := must[string](t)(f.repo.Clean(CleanOptions{DryRun: true}))
	contains(t, out, "Would empty the trash: 1 deleted file(s)")
	eq(t, len(must[[]TrashItem](t)(f.repo.Trash())), 1)
	out = must[string](t)(f.repo.Clean(CleanOptions{}))
	contains(t, out, "Emptied the trash: 1 deleted file(s)")
	eq(t, len(must[[]TrashItem](t)(f.repo.Trash())), 0)
	if out := must[string](t)(f.repo.Clean(CleanOptions{})); strings.Contains(out, "trash") {
		t.Errorf("clean mentions an empty trash: %q", out)
	}
}

// partlyMoved moves an entry out as a move to another disk does when removing the original fails
// partway: the copy is complete, but some of the original is still there.
type partlyMoved struct {
	workspace.Workspace
	left string
}

func (w partlyMoved) MoveOut(rel, dst string, check workspace.Check) error {
	if err := w.Workspace.MoveOut(rel, dst, check); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(w.left), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(w.left, []byte("# B\n"), 0o644); err != nil {
		return err
	}
	return fmt.Errorf("%w: unlinkat %s: permission denied", workspace.ErrPartlyMoved, w.left)
}

func TestDeleteKeepsACompleteCopyWhenTheOriginalIsPartlyLeft(t *testing.T) {
	f := setup(t)
	f.Write("docs/a.md", "# A\n")
	f.Write("docs/sub/b.md", "# B\n")
	f.repo.WS = partlyMoved{f.repo.WS, filepath.Join(f.Dir, "docs", "sub", "b.md")}
	if _, err := f.repo.Delete("docs"); !errors.Is(err, workspace.ErrPartlyMoved) {
		t.Fatalf("delete with the original partly left: %v", err)
	}
	// docs/a.md is gone from the worktree: the trash must still hold it.
	trash := must[[]TrashItem](t)(f.repo.Trash())
	if len(trash) != 1 {
		t.Fatalf("the trash lost the complete copy: %v", trash)
	}
	os.RemoveAll(filepath.Join(f.Dir, "docs"))
	must[*TrashItem](t)(f.repo.Restore(trash[0].ID))
	eq(t, f.read("docs/a.md"), "# A\n")
	eq(t, f.read("docs/sub/b.md"), "# B\n")
}

func TestCopyAndCreate(t *testing.T) {
	f := setup(t)
	eq(t, must[string](t)(f.repo.CreateFile("a/b/new.txt", "hello\n")), "a/b/new.txt")
	eq(t, f.read("a/b/new.txt"), "hello\n")
	if _, err := f.repo.CreateFile("a/b/new.txt", "again"); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("create over a file: %v", err)
	}
	if _, err := f.repo.Mkdir("a/b"); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("mkdir over a folder: %v", err)
	}

	// A taken name is a conflict, or with rename, a copy named after it.
	if _, err := f.repo.Copy("Foo.kt", "Foo.kt", false); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("copy onto itself: %v", err)
	}
	eq(t, must[string](t)(f.repo.Copy("Foo.kt", "Foo.kt", true)), "Foo (copy).kt")
	eq(t, must[string](t)(f.repo.Copy("Foo.kt", "Foo.kt", true)), "Foo (copy 2).kt")
	eq(t, f.read("Foo (copy 2).kt"), testutil.FooV2)
	eq(t, must[string](t)(f.repo.Copy("a", "a", true)), "a (copy)")
	eq(t, f.read("a (copy)/b/new.txt"), "hello\n")
	if _, err := f.repo.Copy("a", "c/a", false); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("copy into a missing folder: %v", err)
	}
	must[string](t)(f.repo.Mkdir("c"))
	eq(t, must[string](t)(f.repo.Copy("a", "c/a", false)), "c/a")
	eq(t, f.read("c/a/b/new.txt"), "hello\n")
	if _, err := f.repo.Copy("a", "a/b/a", true); !errors.Is(err, workspace.ErrInvalidPath) {
		t.Fatalf("copy a folder into itself: %v", err)
	}
}

func TestTreeListsEmptyFoldersAndAVersion(t *testing.T) {
	f := setup(t)
	before := must[*Tree](t)(f.repo.SnapshotTree(""))
	eq(t, before.Dirs, []string{})
	must[string](t)(f.repo.Mkdir("empty/inner"))
	must[string](t)(f.repo.Mkdir("full"))
	f.Write("full/x.txt", "x\n")
	f.Write(".gitignore", "*.log\n")
	f.Write("logs/a.log", "ignored\n")
	after := must[*Tree](t)(f.repo.SnapshotTree(""))
	eq(t, after.Dirs, []string{"empty", "empty/inner", "logs"})
	if after.Version == before.Version || after.Version == "" {
		t.Error("the tree's version didn't change")
	}
	eq(t, must[*Tree](t)(f.repo.SnapshotTree("")).Version, after.Version)
	eq(t, must[*Tree](t)(f.repo.SnapshotTree("main")).Dirs, []string{})
	// A file's version is its hash, "" once it is gone.
	eq(t, f.repo.FileVersion("full/x.txt"), f.hash("full/x.txt"))
	eq(t, f.repo.FileVersion("nope"), "")
	eq(t, f.repo.FileVersion(".git/config"), "")
}
