package review

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kouui/local-review/internal/testutil"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/golden/* from the current output")

// golden compares out with testdata/golden/name (the worktree path replaced by <root>).
func golden(t *testing.T, root, name, out string) {
	t.Helper()
	out = strings.ReplaceAll(out, root, "<root>")
	path := filepath.Join("testdata", "golden", name)
	if *updateGolden {
		os.MkdirAll(filepath.Dir(path), 0o777)
		if err := os.WriteFile(path, []byte(out), 0o666); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != out {
		t.Fatalf("%s changed:\n--- want\n%s\n--- got\n%s", name, want, out)
	}
}

// The agent-facing text of list, chat and status for line comments is a contract: the goldens
// were written by the version before comments could anchor to anything but lines, from the
// Python-written v1 state, and must stay byte-identical.
func TestLineCommentOutputIsUnchanged(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	defer func() { time.Local = local }()
	f := setup(t)
	py, err := os.ReadFile("testdata/python-state-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f.repo.Store.StatePath(), py, 0o666)

	f.Write("Foo.kt", "// header\n\n"+testutil.FooV2)
	golden(t, f.Dir, "list-moved.txt", f.list(ListOptions{}))
	golden(t, f.Dir, "list-all-moved.txt", f.list(ListOptions{All: true}))
	golden(t, f.Dir, "chat-all-moved.txt", f.chat(ChatOptions{All: true}))
	golden(t, f.Dir, "status.txt", f.status(false)+f.status(true))

	f.Write("Foo.kt", "// header\n\n"+strings.Replace(testutil.FooV2, "42 // magic", "ANSWER", 1))
	golden(t, f.Dir, "list-all-outdated.txt", f.list(ListOptions{All: true}))
	golden(t, f.Dir, "chat-all-outdated.txt", f.chat(ChatOptions{All: true}))

	f.Write("Foo.kt", testutil.FooV2)
	golden(t, f.Dir, "chat-last-2.txt", f.chat(ChatOptions{Last: 2}))
}
