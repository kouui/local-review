package localreview

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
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
