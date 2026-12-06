package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kouui/local-review/internal/testutil"
)

// A same-size edit made in the same second as the last index write is still seen a second later.
// Git trusts a file's cached stat data only when the file is older than the index, so the
// snapshot's copy of the index must keep the index's mtime; a fresh copy (mtime "now") would make
// the edited file look clean. core.checkStat=minimal (whole seconds and size only) makes this
// deterministic.
func TestSnapshotSeesRacySameSizeEdits(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.checkStat")
	t.Setenv("GIT_CONFIG_VALUE_0", "minimal")
	r := testutil.Init(t)
	r.Write("a.txt", "value = 2500\n")
	r.Git("add", "-A")
	r.Git("commit", "-qm", "base")
	if err := os.WriteFile(filepath.Join(r.Dir, "a.txt"), []byte("value = 2501\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	repo, err := Open(r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := repo.SnapshotTree()
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Git("show", tree+":a.txt"); !strings.Contains(got, "2501") {
		t.Fatalf("the snapshot has the old content: %q", got)
	}
}

func TestTreeAndWorkingFiles(t *testing.T) {
	r := testutil.Standard(t)
	repo, err := Open(r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	files, err := repo.TreeFiles("main")
	if err != nil || strings.Join(files, ",") != "Foo.kt,Gone.txt" {
		t.Fatalf("TreeFiles: %v %v", files, err)
	}
	if _, err := repo.TreeFiles("-x"); err == nil {
		t.Fatal("an option-like revision was accepted")
	}
	files, err = repo.WorkingFiles()
	if err != nil || strings.Join(files, ",") != "Foo.kt,New File.md" {
		t.Fatalf("WorkingFiles: %v %v", files, err)
	}
	data, size, ok, err := repo.RevFile("main", "Foo.kt", 1<<20)
	if err != nil || !ok || size != int64(len(testutil.FooV1)) || string(data) != testutil.FooV1 {
		t.Fatalf("RevFile: %q %d %v %v", data, size, ok, err)
	}
	if data, size, ok, _ := repo.RevFile("main", "Foo.kt", 3); !ok || data != nil || size != int64(len(testutil.FooV1)) {
		t.Fatalf("RevFile over the limit: %q %d %v", data, size, ok)
	}
	for _, p := range []string{"Nope", "", "Foo.kt/x"} {
		if _, _, ok, err := repo.RevFile("main", p, 100); ok || err != nil {
			t.Fatalf("RevFile(%q): %v %v", p, ok, err)
		}
	}
}
