package localreview

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"testing"
)

func TestAssetsAreTheFilesInTheRepo(t *testing.T) {
	for _, name := range []string{"ui.html", "vendor/highlight.min.js", "vendor/hljs-theme.css", "vendor/README"} {
		embedded, err := fs.ReadFile(Assets, name)
		if err != nil {
			t.Fatal(err)
		}
		onDisk, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(embedded, onDisk) {
			t.Fatalf("%s: embedded copy differs", name)
		}
	}
}

// The UI's own logic (syntax highlighting and side-by-side pairing of deleted and added lines)
// is tested by test_highlight.js against the same ui.html the binary embeds.
func TestUILogic(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	out, err := exec.Command(node, "test_highlight.js").CombinedOutput()
	if err != nil {
		t.Fatalf("test_highlight.js: %v\n%s", err, out)
	}
}
