package review

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/kouui/local-review/internal/testutil"
)

func TestSnapshotTreeAndFiles(t *testing.T) {
	f := setup(t)
	f.Write(".gitignore", "*.log\n")
	f.Write("debug.log", "ignored\n")
	f.Write("bin.dat", "a\x00b")
	os.Remove(filepath.Join(f.Dir, "Foo.kt")) // tracked but deleted: not listed

	tree := must[*Tree](t)(f.repo.SnapshotTree(""))
	if want := []string{".gitignore", "New File.md", "bin.dat"}; !reflect.DeepEqual(tree.Files, want) || tree.Commit != nil {
		t.Fatalf("working tree: %v", tree)
	}
	main := must[*Tree](t)(f.repo.SnapshotTree("main"))
	if want := []string{"Foo.kt", "Gone.txt"}; !reflect.DeepEqual(main.Files, want) || *main.Commit != f.Git("rev-parse", "main") {
		t.Fatalf("main: %+v", main)
	}
	for _, bad := range []string{"nope", "--all", "main:Foo.kt"} {
		if _, err := f.repo.SnapshotTree(bad); err == nil {
			t.Fatalf("rev %q accepted", bad)
		}
	}

	fc := must[*FileContent](t)(f.repo.SnapshotFile("Foo.kt", "main"))
	if fc.Text == nil || *fc.Text != testutil.FooV1 || fc.Binary || fc.TooLarge || fc.Size != int64(len(testutil.FooV1)) {
		t.Fatalf("Foo.kt at main: %+v", fc)
	}
	fc = must[*FileContent](t)(f.repo.SnapshotFile("New File.md", ""))
	if fc.Text == nil || *fc.Text != "untracked new\n" {
		t.Fatalf("untracked: %+v", fc)
	}
	fc = must[*FileContent](t)(f.repo.SnapshotFile("bin.dat", ""))
	if !fc.Binary || fc.Text != nil || fc.Size != 3 {
		t.Fatalf("binary: %+v", fc)
	}
	f.Write("big.txt", strings.Repeat("x", MaxFileSize+1))
	fc = must[*FileContent](t)(f.repo.SnapshotFile("big.txt", ""))
	if !fc.TooLarge || fc.Text != nil || fc.Size != MaxFileSize+1 {
		t.Fatalf("too large: %+v", fc)
	}
	f.Git("add", "big.txt")
	f.Git("commit", "-qm", "big")
	fc = must[*FileContent](t)(f.repo.SnapshotFile("big.txt", "HEAD"))
	if !fc.TooLarge || fc.Text != nil || fc.Size != MaxFileSize+1 {
		t.Fatalf("too large at HEAD: %+v", fc)
	}

	for _, c := range []struct{ path, rev string }{
		{"../secret", ""}, {"/etc/passwd", ""}, {"./Foo.kt", "main"}, {"a//b", "main"}, {"", "main"},
		{"Foo.kt", "nope"}, {"Foo.kt", "--output=x"}, {"Missing.kt", "main"}, {"Missing.kt", ""}, {"Gone.txt", ""},
	} {
		if fc, err := f.repo.SnapshotFile(c.path, c.rev); err == nil {
			t.Fatalf("SnapshotFile(%q, %q) = %+v; want an error", c.path, c.rev, fc)
		}
	}
}

func TestSnapshotRefusesSymlinksOutOfTheWorktree(t *testing.T) {
	f := setup(t)
	secret := filepath.Join(t.TempDir(), "id_rsa")
	os.WriteFile(secret, []byte("PRIVATE\n"), 0o600)
	if err := os.Symlink(secret, filepath.Join(f.Dir, "key")); err != nil {
		t.Skip(err)
	}
	if fc, err := f.repo.SnapshotFile("key", ""); err == nil {
		t.Fatalf("followed a link out of the worktree: %+v", fc)
	}
}

func TestRawFileRefusesGitAndIgnoredFilesThroughLinks(t *testing.T) {
	f := setup(t)
	f.Write(".gitignore", ".env\nsecrets/\n")
	f.Write(".env", "SECRET=1\n")
	f.Write("secrets/key.txt", "KEY\n")
	f.Write("site/page.html", "<p>hi</p>\n")
	for link, to := range map[string]string{
		"site/config.txt": "../.git/config", // tracked, like an alias committed to the repo
		"site/env.txt":    "../.env",
		"site/key.txt":    "../secrets/key.txt",
		"site/g":          "../.git", // a directory: site/g/HEAD
		"site/ok.html":    "page.html",
	} {
		if err := os.Symlink(to, filepath.Join(f.Dir, filepath.FromSlash(link))); err != nil {
			t.Skip(err)
		}
	}
	f.Git("add", ".gitignore", "site")
	for _, p := range []string{"site/config.txt", "site/env.txt", "site/key.txt", "site/g/HEAD", ".env", ".git/config"} {
		if data, err := f.repo.RawFile(p, Worktree); err == nil {
			t.Errorf("%s: served %q", p, data)
		}
	}
	if data, err := f.repo.RawFile("site/ok.html", Worktree); err != nil || string(data) != "<p>hi</p>\n" {
		t.Fatalf("a link to a served file: %q %v", data, err)
	}
}

func TestCompareView(t *testing.T) {
	f := setup(t)
	main := f.Git("rev-parse", "main")
	v := f.diff(DiffOptions{Mode: "compare", Rev: "main"})
	got := map[string]string{}
	for _, fd := range v.Files {
		got[*fd.Path] = fd.Status
	}
	if want := map[string]string{"Foo.kt": "modified", "Gone.txt": "deleted", "New File.md": "added"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("files: %v", got)
	}
	if v.OldRev != main || !strings.HasPrefix(v.Label, "main base → working tree") || len(v.Commits) != 0 {
		t.Fatalf("view: %+v", v)
	}
	for _, rev := range []string{"", "nope", "--all"} {
		if _, err := f.repo.ComputeDiff(DiffOptions{Mode: "compare", Rev: rev, Base: "main", Context: 3}); err == nil {
			t.Fatalf("rev %q accepted", rev)
		}
	}
}

func TestRecentRevs(t *testing.T) {
	f := setup(t)
	f.Git("tag", "v1", "main")
	revs := must[*Revs](t)(f.repo.RecentRevs())
	if !reflect.DeepEqual(revs.Branches, []string{"feature", "main"}) || !reflect.DeepEqual(revs.Tags, []string{"v1"}) ||
		len(revs.Commits) != 2 || revs.Commits[0].Subject != "feat" || revs.Branch != "feature" {
		t.Fatalf("revs: %+v", revs)
	}
}
