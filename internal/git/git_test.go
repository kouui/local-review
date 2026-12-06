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

