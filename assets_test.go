package localreview

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The binary serves exactly what is in web/dist, and index.html only loads files that exist there
// from the fixed /assets/ path (so the page works at /w/<id>/ and /w/<id> alike).
func TestAssetsAreWebDist(t *testing.T) {
	n := 0
	err := filepath.WalkDir("web/dist", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel("web/dist", p)
		embedded, err := fs.ReadFile(Assets, filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		onDisk, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !bytes.Equal(embedded, onDisk) {
			t.Errorf("%s: embedded copy differs", rel)
		}
		n++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	index, err := fs.ReadFile(Assets, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	refs := regexp.MustCompile(`(?:src|href)="([^"]+)"`).FindAllStringSubmatch(string(index), -1)
	if len(refs) < 2 {
		t.Fatalf("index.html loads %d files: %s", len(refs), index)
	}
	for _, m := range refs {
		ref := m[1]
		if !regexp.MustCompile(`^/assets/[\w.-]+$`).MatchString(ref) {
			t.Errorf("index.html loads %q, not a file under /assets/", ref)
			continue
		}
		if _, err := fs.Stat(Assets, ref[1:]); err != nil {
			t.Errorf("index.html loads %s, which is not in web/dist: %v", ref, err)
		}
	}
	t.Logf("%d files in web/dist", n)
}

// The annotation script of the HTML preview runs in the page as one of its scripts: all it declares
// stays in a function of its own (web/vite.config.ts wraps it), so that it adds nothing to the
// page's global scope, where a page's own `const x` would clash with one of its names.
func TestAnnotateScriptKeepsToItself(t *testing.T) {
	js, err := fs.ReadFile(Assets, "assets/annotate.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(bytes.TrimSpace(js))
	if !strings.HasPrefix(s, "(()=>{") || !strings.HasSuffix(s, "})();") {
		t.Fatalf("annotate.js is not one function called at once: %.40s ... %s", s, s[max(0, len(s)-40):])
	}
}
