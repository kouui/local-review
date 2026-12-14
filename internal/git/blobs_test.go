package git

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/kouui/local-review/internal/testutil"
)

// Blobs reads each file as RevFile does, with one git process for the batch (and one to
// resolve the revision), however many files are read.
func TestBlobsReadAsRevFile(t *testing.T) {
	r := testutil.Init(t)
	bin := string([]byte{0, 0xff, '\n', 'x', 0x80, '\n'})
	files := map[string]string{
		"a.txt": "a\n", "with space.txt": "s\n", " lead and trail ": "edge\n", "数据/説明.md": "非 ASCII\n",
		"bin.dat": bin, "empty": "", "x blob 12": "header-like\n", "missing": "named missing\n",
		"cr\rin": "cr\n", "ends in cr\r": "cr at the end\n", "ends in cr": "not that one\n", "new\nline": "nl\n",
		"deep/er/f.txt": "deep\n", "big.txt": "0123456789abcdef\n",
	}
	for p, text := range files {
		r.Write(p, text)
	}
	if err := os.Symlink("a.txt", filepath.Join(r.Dir, "link")); err != nil {
		t.Fatal(err)
	}
	r.Git("add", "-A")
	r.Git("commit", "-qm", "files")
	repo, err := Open(r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{"link", "", "nope", "gone blob 1", "gone missing", "deep", "deep/er", "a.txt/x", "deep/er/nope", "big.txt", "a.txt"}
	for p := range files {
		paths = append(paths, p)
	}
	const limit = 10 // big.txt is over it
	type read struct {
		Data       []byte
		Size       int64
		OK, NilErr bool
	}
	want := map[string]read{}
	var alone int64 // git processes RevFile takes for the paths Blobs reads with it
	for _, p := range paths {
		n := Started()
		data, size, ok, err := repo.RevFile("main", p, limit)
		want[p] = read{data, size, ok, err == nil}
		if strings.ContainsAny(p, "\r\n") {
			alone += Started() - n
		}
	}
	if w := want["big.txt"]; !w.OK || w.Data != nil || w.Size != 17 {
		t.Fatalf("big.txt by RevFile: %+v", w)
	}
	if w := want["link"]; string(w.Data) != "a.txt" {
		t.Fatalf("link by RevFile: %+v", w)
	}

	before := Started()
	b, err := repo.Blobs("main")
	if err != nil {
		t.Fatal(err)
	}
	// Each path twice over, so what follows a folder or a file over the limit (left unread) is
	// read too.
	for range 2 {
		for _, p := range paths {
			data, size, ok, err := b.File(p, limit)
			got, w := read{data, size, ok, err == nil}, want[p]
			if !bytes.Equal(got.Data, w.Data) || got.Size != w.Size || got.OK != w.OK || !got.NilErr {
				t.Errorf("%q: %+v %v; RevFile has %+v", p, got, err, w)
			}
		}
	}
	if err := b.Err(); err != nil {
		t.Fatal(err)
	}
	b.Close()
	// A process each for the revision and the batch, and RevFile's for the paths with a line
	// break or carriage return, read twice.
	if n := Started() - before; alone == 0 || n != 2+2*alone {
		t.Errorf("%d git processes; want %d", n, 2+2*alone)
	}
	if _, _, _, err := b.File("a.txt", limit); err == nil || b.Err() != nil {
		t.Errorf("after Close: %v, Err %v", err, b.Err())
	}
	b.Close() // twice is fine

	if _, err := repo.Blobs("nope"); err == nil {
		t.Error("Blobs of an unknown revision")
	}
	if _, err := repo.Blobs("--all"); err == nil {
		t.Error("Blobs of an option-like revision")
	}
}

// Closing a batch ends its git process even when it is in the middle of writing an object
// nobody reads (one over the limit, left unread), and a batch whose process has died fails.
func TestBlobsClose(t *testing.T) {
	r := testutil.Init(t)
	r.Write("big.bin", string(make([]byte, 4<<20)))
	r.Write("a.txt", "a\n")
	r.Git("add", "-A")
	r.Git("commit", "-qm", "big")
	repo, err := Open(r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := repo.Blobs("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if data, size, ok, err := b.File("big.bin", 1<<10); data != nil || size != 4<<20 || !ok || err != nil {
		t.Fatalf("big.bin: %d %v %v", size, ok, err)
	}
	proc := b.cmd.Process
	b.Close()
	if err := proc.Signal(syscall.Signal(0)); !errors.Is(err, os.ErrProcessDone) {
		t.Errorf("the git process after Close: %v", err)
	}

	b, err = repo.Blobs("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.cmd.Process.Kill()
	_, _, _, err = b.File("a.txt", 100)
	if err == nil || b.Err() == nil {
		t.Fatalf("after the process died: %v, Err %v", err, b.Err())
	}
	if _, _, _, again := b.File("a.txt", 100); fmt.Sprint(again) != fmt.Sprint(err) {
		t.Fatalf("read again: %v; want %v", again, err)
	}
}
