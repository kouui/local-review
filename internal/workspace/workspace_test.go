package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/kouui/local-review/internal/git"
)

func TestReadFileStaysInsideTheWorktree(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	outside := filepath.Join(base, "secret")
	for _, d := range []string{filepath.Join(root, "src"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "src", "a.txt"), "inside\n")
	write(filepath.Join(outside, "id_rsa"), "PRIVATE\n")
	link := func(target, name string) {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	link(filepath.Join("src", "a.txt"), "inner-link.txt")
	link(filepath.Join(outside, "id_rsa"), "key")
	link(outside, "secretdir")
	link(filepath.Join("..", "secret", "id_rsa"), "relkey")

	ws := &gitWorkspace{repo: &git.Repo{Root: root}}
	for _, ok := range []string{"src/a.txt", "inner-link.txt"} {
		data, err := ws.ReadFile(ok)
		if err != nil || string(data) != "inside\n" {
			t.Errorf("ReadFile(%q) = %q, %v; want the file", ok, data, err)
		}
	}
	for _, bad := range []string{"key", "secretdir/id_rsa", "relkey", "../secret/id_rsa", "/etc/passwd", ""} {
		data, err := ws.ReadFile(bad)
		if err == nil {
			t.Errorf("ReadFile(%q) = %q; want it refused", bad, data)
		}
	}
	if _, err := ws.ReadFile("../secret/id_rsa"); !errors.Is(err, ErrOutside) {
		t.Errorf("a path that climbs out should be ErrOutside, got %v", err)
	}
}
