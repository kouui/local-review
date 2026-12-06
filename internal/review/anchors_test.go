package review

import (
	"strings"
	"testing"

	"github.com/kouui/local-review/internal/testutil"
)

func anchorIDs(t *testing.T, f *fixture, path, rev string) map[string]*Annotation {
	t.Helper()
	a := must[*Anchors](t)(f.repo.Anchors(path, rev))
	out := map[string]*Annotation{}
	for _, x := range a.Comments {
		out[x.ID] = x.Annotation
	}
	return out
}

func TestAnchorsOfTheShownContent(t *testing.T) {
	f := setup(t)
	head, main := f.Git("rev-parse", "HEAD"), f.Git("rev-parse", "main")
	live := f.add(at("live", "Foo.kt", "", lines(6, 6)))
	diffNew := f.add(Data{"body": "from the diff", "file": "Foo.kt", "side": "new", "line": 5})
	onMain := f.add(at("on main", "Foo.kt", main, lines(6, 6)))
	onHead := f.add(at("on HEAD", "Foo.kt", "HEAD", fileSel))
	f.add(at("another file", "New File.md", "", fileSel))

	// The working tree: the live comments, and the one on HEAD, whose file is the same.
	got := anchorIDs(t, f, "Foo.kt", "")
	eq(t, len(got), 3)
	eq(t, *got[live.ID].CurrentLine, 6)
	eq(t, *got[diffNew.ID].CurrentLine, 5)
	if got[onHead.ID] == nil || got[onHead.ID].Outdated {
		t.Fatal("the HEAD comment belongs on the identical working tree file")
	}
	// HEAD's file is the working tree's: the same comments.
	eq(t, len(anchorIDs(t, f, "Foo.kt", "HEAD")), 3)
	// main's file is different: only the comment made on it.
	got = anchorIDs(t, f, "Foo.kt", "main")
	eq(t, len(got), 1)
	eq(t, *got[onMain.ID].CurrentLine, 6)

	// The agent edits the file: live comments follow it, HEAD's comment stays on HEAD.
	f.Write("Foo.kt", "// new\n"+strings.Replace(testutil.FooV2, "42 // magic", "ANSWER", 1))
	got = anchorIDs(t, f, "Foo.kt", "")
	eq(t, len(got), 2)
	eq(t, *got[diffNew.ID].CurrentLine, 6)
	if !got[live.ID].Outdated || got[live.ID].CurrentLine != nil {
		t.Fatal("the changed line is outdated")
	}
	got = anchorIDs(t, f, "Foo.kt", head)
	eq(t, len(got), 1)
	if got[onHead.ID] == nil {
		t.Fatal("HEAD's comment on HEAD")
	}

	a := must[*Anchors](t)(f.repo.Anchors("Foo.kt", ""))
	fc := must[*FileContent](t)(f.repo.SnapshotFile("Foo.kt", ""))
	if a.Hash == "" || a.Hash != fc.Hash || a.Commit != nil {
		t.Fatalf("hash %q vs %q", a.Hash, fc.Hash)
	}
	eq(t, fc.Hash, f.Git("hash-object", "Foo.kt"))
}

func TestStackCommentsAnchorToTheirBranchInTheSnapshot(t *testing.T) {
	f, _ := setupStack(t)
	c := f.add(Data{"file": "Foo.kt", "side": "new", "line": 9, "branch": "s1", "body": "why 3?"})
	// s2 is checked out and changed the line: s1's comment isn't on the working tree's file...
	if _, ok := anchorIDs(t, f, "Foo.kt", "")[c.ID]; ok {
		t.Fatal("s1's comment on s2's file")
	}
	// ...but is on s1's.
	got := anchorIDs(t, f, "Foo.kt", "s1")
	eq(t, *got[c.ID].CurrentLine, 9)
}

func TestDiffNamesTheRevisionOfItsNewSide(t *testing.T) {
	f := setup(t)
	eq(t, f.diff(DiffOptions{Mode: "branch"}).NewRev, Worktree)
	eq(t, f.diff(DiffOptions{Mode: "working"}).NewRev, Worktree)
	head := f.Git("rev-parse", "HEAD")
	eq(t, f.diff(DiffOptions{Mode: "commit", Rev: head[:7]}).NewRev, head)
	g, stack := setupStack(t)
	eq(t, g.diff(DiffOptions{Mode: "stack", Branch: "s1", Stack: stack}).NewRev, g.Git("rev-parse", "s1"))
	eq(t, g.diff(DiffOptions{Mode: "stack", Branch: "s2", Stack: stack}).NewRev, Worktree)

	// The commit is the one the tree was read from (resolved once, not again after the diff).
	cv, sv := f.diff(DiffOptions{Mode: "commit", Rev: "HEAD"}), g.diff(DiffOptions{Mode: "stack", Branch: "s1", Stack: stack})
	eq(t, cv.NewTree, strings.TrimSpace(f.Git("rev-parse", cv.NewRev+"^{tree}")))
	eq(t, sv.NewTree, strings.TrimSpace(g.Git("rev-parse", sv.NewRev+"^{tree}")))
	// Re-fetching one file into a view keeps that view's new_rev.
	v := f.diff(DiffOptions{Mode: "commit", Rev: "HEAD"})
	one := func(rev string) (*DiffView, error) {
		return f.repo.ComputeDiff(DiffOptions{Mode: "commit", Paths: []string{"Foo.kt"}, Trees: &[2]string{v.OldRev, v.NewTree}, NewRev: rev})
	}
	if got, err := one(v.NewRev); err != nil || got.NewRev != head {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := one(""); err != nil || got.NewRev != Worktree {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := one("nope"); err == nil {
		t.Fatal("accepted an unknown new_rev")
	}
}
