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

func TestReadFileLimit(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	ws := &gitWorkspace{repo: &git.Repo{Root: root}}
	if data, size, err := ws.ReadFileLimit("big.txt", 10); err != nil || size != 10 || string(data) != "0123456789" {
		t.Fatalf("at the limit: %q %d %v", data, size, err)
	}
	if data, size, err := ws.ReadFileLimit("big.txt", 9); err != nil || size != 10 || data != nil {
		t.Fatalf("over the limit: %q %d %v", data, size, err)
	}
	if _, _, err := ws.ReadFileLimit("dir", 100); !errors.Is(err, ErrNotFile) {
		t.Fatalf("a directory: %v", err)
	}
	if _, err := ws.ReadFile("dir"); !errors.Is(err, ErrNotFile) {
		t.Fatalf("ReadFile of a directory: %v", err)
	}
	if _, _, err := ws.ReadFileLimit("../x", 100); !errors.Is(err, ErrOutside) {
		t.Fatalf("outside: %v", err)
	}
}

func TestReadFileCheckedChecksTheFileRead(t *testing.T) {
	root := t.TempDir()
	for name, data := range map[string]string{"a.txt": "a", "b.txt": "b", "secret/x.txt": "x"} {
		os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755)
		os.WriteFile(filepath.Join(root, name), []byte(data), 0o644)
	}
	if err := os.Symlink("secret", filepath.Join(root, "dir")); err != nil {
		t.Skip(err)
	}
	ws := &gitWorkspace{repo: &git.Repo{Root: root}}
	var saw []string
	record := func(real ...string) error { saw = append(saw, real...); return nil }
	if data, _, err := ws.ReadFileChecked("dir/x.txt", 10, record); err != nil || string(data) != "x" || saw[len(saw)-1] != "secret/x.txt" {
		t.Fatalf("through a link: %q %v %v", data, err, saw)
	}
	no := errors.New("no")
	if _, _, err := ws.ReadFileChecked("dir/x.txt", 10, func(...string) error { return no }); err != no {
		t.Fatalf("refused: %v", err)
	}
	// The link changes after the check: what is read is what was checked, not where it leads now.
	os.Symlink("a.txt", filepath.Join(root, "link"))
	swap := func(...string) error {
		os.Remove(filepath.Join(root, "link"))
		return os.Symlink("b.txt", filepath.Join(root, "link"))
	}
	saw = nil
	if data, _, err := ws.ReadFileChecked("link", 10, func(real ...string) error { saw = append(saw, real...); return swap() }); err != nil || string(data) != "a" || saw[len(saw)-1] != "a.txt" {
		t.Fatalf("a swapped link: %q %v %v", data, err, saw)
	}
	// The file checked becomes a link to a secret after the check: it isn't followed.
	os.WriteFile(filepath.Join(root, "public.txt"), []byte("public"), 0o644)
	toSecret := func(...string) error {
		os.Remove(filepath.Join(root, "public.txt"))
		return os.Symlink("secret/x.txt", filepath.Join(root, "public.txt"))
	}
	if data, _, err := ws.ReadFileChecked("public.txt", 10, toSecret); !errors.Is(err, ErrChanged) {
		t.Fatalf("a file swapped for a link: %q %v", data, err)
	}
	// So does a directory on the way: pub becomes a link to secret, which has a file of that name.
	os.Mkdir(filepath.Join(root, "pub"), 0o755)
	os.WriteFile(filepath.Join(root, "pub", "x.txt"), []byte("pub"), 0o644)
	dirToSecret := func(...string) error {
		os.Rename(filepath.Join(root, "pub"), filepath.Join(root, "pub.old"))
		return os.Symlink("secret", filepath.Join(root, "pub"))
	}
	if data, _, err := ws.ReadFileChecked("pub/x.txt", 10, dirToSecret); !errors.Is(err, ErrChanged) {
		t.Fatalf("a directory swapped for a link: %q %v", data, err)
	}
	// Unchanged, a file in a directory reads.
	os.Remove(filepath.Join(root, "pub"))
	os.Rename(filepath.Join(root, "pub.old"), filepath.Join(root, "pub"))
	if data, _, err := ws.ReadFileChecked("pub/x.txt", 10, record); err != nil || string(data) != "pub" {
		t.Fatalf("pub/x.txt: %q %v", data, err)
	}
	if _, _, err := ws.ReadFileChecked("pub", 10, record); !errors.Is(err, ErrNotFile) {
		t.Fatalf("a directory: %v", err)
	}
}
