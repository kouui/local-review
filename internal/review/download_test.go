package review

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/kouui/local-review/internal/git"
	"github.com/kouui/local-review/internal/testutil"
)

// zipOf is a folder's zip at rev, written by WriteZip: each entry's content by its name.
func zipOf(t *testing.T, repo *Repo, p, rev string) map[string]string {
	t.Helper()
	d, err := repo.Download(p, rev)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := repo.WriteZip(d, &buf); err != nil {
		t.Fatal(err)
	}
	return readZip(t, buf.Bytes())
}

func readZip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(b)
	}
	return out
}

// A commit's folder is zipped with a constant number of git processes, however many files it
// has: they are read in one batch, not with a few processes each.
func TestZipAtACommitStartsAFewGitProcesses(t *testing.T) {
	fx := testutil.Init(t)
	for i := range 200 {
		fx.Write(fmt.Sprintf("big/f%03d.txt", i), fmt.Sprintf("file %d\n", i))
		if i < 10 {
			fx.Write(fmt.Sprintf("small/f%03d.txt", i), fmt.Sprintf("file %d\n", i))
		}
	}
	fx.Git("add", "-A")
	fx.Git("commit", "-qm", "files")
	repo, err := Open(fx.Dir)
	if err != nil {
		t.Fatal(err)
	}
	started := func(folder string, want int) int64 {
		d, err := repo.Download(folder, "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		before := git.Started()
		if err := repo.WriteZip(d, &buf); err != nil {
			t.Fatal(err)
		}
		n := git.Started() - before
		if got := len(readZip(t, buf.Bytes())); got != want {
			t.Fatalf("%s: %d files in the zip; want %d", folder, got, want)
		}
		return n
	}
	small, big := started("small", 10), started("big", 200)
	if big != small || big > 3 {
		t.Fatalf("git processes started: %d for 10 files, %d for 200; want the same few", small, big)
	}
}

// A commit's zip holds each file as git has it (git show <sha>:<path>), whatever its name or
// content, and leaves out or refuses what reading the file on its own (rawFile) does.
func TestZipAtACommitIsWhatGitHas(t *testing.T) {
	fx := testutil.Init(t)
	bin := string([]byte{0x89, 'P', 'N', 'G', 0, 0xff, 0xfe, 0, 1, 2, 3, '\n', 0x80})
	files := map[string]string{
		"top/a.txt":                   "a\n",
		"top/with space.txt":          "spaced\n",
		"top/ lead and trail ":        "edge spaces\n",
		"top/数据/説明 \"v1\".md":         "非 ASCII\n",
		"top/bin/logo.png":            bin,
		"top/deep/er/still/x.go":      "package x\n",
		"top/empty":                   "",
		"top/no newline":              "no newline at the end",
		"top/x blob 12":               "looks like a header\n",
		"top/missing":                 "a name git prints for missing objects\n",
		"top/.env":                    "SECRET=1\n",
		"top/key.pem":                 "-----BEGIN PRIVATE KEY-----\n",
		"top/cr\rin the middle":       "carriage return\n",
		"top/ends in cr\r":            "ends in a carriage return\n",
		"top/new\nline":               "newline\n",
		"top/ends in cr":              "not the one ending in a carriage return\n",
		"top/tab\there":               "tab\n",
		"top/" + string([]byte{0xe9}): "not UTF-8\n",
	}
	for p, text := range files {
		fx.Write(p, text)
	}
	if err := symlink("../top/a.txt", fx.Dir, "top/link"); err != nil {
		t.Fatal(err)
	}
	fx.Git("add", "-A")
	fx.Git("commit", "-qm", "files")
	sha := fx.Git("rev-parse", "HEAD")
	repo, err := Open(fx.Dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := repo.Download("top", sha)
	if err != nil {
		t.Fatal(err)
	}
	// What the old way, one file at a time, puts in the zip.
	want := map[string]string{}
	for _, q := range d.Files {
		data, _, err := repo.rawFile(q, d.Rev)
		if err == nil {
			want[q[len("top/"):]] = string(data)
		}
	}
	got := zipOf(t, repo, "top", sha)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("zip:\n%q\nwant (read one by one):\n%q", got, want)
	}
	for name, text := range got {
		if show := gitShow(t, fx.Dir, sha+":top/"+name); show != text {
			t.Errorf("%q is %q; git show has %q", name, text, show)
		}
	}
	for p, text := range files {
		// Secret-looking files are never read; a name that isn't UTF-8 isn't listed as git has it.
		name := p[len("top/"):]
		left := name == ".env" || name == "key.pem" || !utf8.ValidString(name)
		if _, ok := got[name]; ok == left {
			t.Errorf("%q in the zip: %v", name, ok)
		}
		if !left && got[name] != text {
			t.Errorf("%q is %q; want %q", name, got[name], text)
		}
	}
	if got["link"] != "../top/a.txt" {
		t.Errorf("the link is %q; want its target, as git has it", got["link"])
	}

	// Paths that aren't there at the commit, or aren't files there, are left out.
	d.Files = append(d.Files, "top/nope", "top/deep", "top/deep/er", "top/a.txt/x", "top/.git/config")
	var buf bytes.Buffer
	if err := repo.WriteZip(d, &buf); err != nil {
		t.Fatal(err)
	}
	if again := readZip(t, buf.Bytes()); fmt.Sprint(again) != fmt.Sprint(want) {
		t.Fatalf("with what isn't there: %q", again)
	}
}

// A file over MaxRawSize stops a commit's zip with ErrTooLarge, as before, wherever it is.
func TestZipAtACommitWithAFileTooLarge(t *testing.T) {
	fx := testutil.Init(t)
	fx.Write("top/a.txt", "a\n")
	fx.Write("top/z.txt", "z\n")
	fx.Write("top/m.bin", string(make([]byte, MaxRawSize+1)))
	fx.Git("add", "-A")
	fx.Git("commit", "-qm", "files")
	repo, err := Open(fx.Dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := repo.Download("top", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	for _, files := range [][]string{d.Files, {"top/m.bin"}, {"top/a.txt", "top/m.bin"}, {"top/m.bin", "top/a.txt"}} {
		d.Files = files
		if err := repo.WriteZip(d, io.Discard); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("%v: %v; want ErrTooLarge", files, err)
		}
	}
	// Exactly MaxRawSize is fine.
	fx.Write("top/m.bin", string(make([]byte, MaxRawSize)))
	fx.Git("commit", "-qam", "smaller")
	if got := zipOf(t, repo, "top", "HEAD"); len(got["m.bin"]) != MaxRawSize || got["z.txt"] != "z\n" {
		t.Fatalf("at MaxRawSize: %d bytes, z.txt %q", len(got["m.bin"]), got["z.txt"])
	}
}

func symlink(target, root, name string) error {
	return os.Symlink(target, filepath.Join(root, filepath.FromSlash(name)))
}

// gitShow is git show's output for spec, as bytes.
func gitShow(t *testing.T, dir, spec string) string {
	t.Helper()
	cmd := exec.Command("git", "show", spec)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git show %q: %v", spec, err)
	}
	return string(out)
}

// A commit's zip ends its batch's git process however it ends: done, cut off by a file too
// large, or by the writer failing (the browser gone).
func TestZipAtACommitLeavesNoGitRunning(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("no /proc to look for processes in")
	}
	fx := testutil.Init(t)
	for i := range 50 {
		// Random, so they don't deflate to next to nothing: the zip reaches the writer before
		// its end, past what archive/zip buffers.
		b := make([]byte, 1000)
		rand.NewChaCha8([32]byte{byte(i)}).Read(b)
		fx.Write(fmt.Sprintf("top/f%02d.bin", i), string(b))
	}
	fx.Write("top/zz.bin", string(make([]byte, MaxRawSize+1)))
	fx.Git("add", "-A")
	fx.Git("commit", "-qm", "files")
	repo, err := Open(fx.Dir)
	if err != nil {
		t.Fatal(err)
	}
	d, err := repo.Download("top", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	small := *d
	small.Files = slices.DeleteFunc(slices.Clone(d.Files), func(q string) bool { return q == "top/zz.bin" })
	if len(small.Files) != 50 {
		t.Fatalf("files: %q", d.Files)
	}
	running := func(name string) {
		t.Helper()
		if kids := children(t); len(kids) > 0 {
			t.Errorf("%s: still running: %v", name, kids)
		}
	}
	if err := repo.WriteZip(d, io.Discard); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("too large: %v; want ErrTooLarge", err)
	}
	running("too large")
	if err := repo.WriteZip(&small, &failingWriter{n: 2000}); !errors.Is(err, errGone) {
		t.Fatalf("writer failing: %v; want the writer's error", err)
	}
	running("writer failing")
	if err := repo.WriteZip(&small, io.Discard); err != nil {
		t.Fatal(err)
	}
	running("done")
}

var errGone = errors.New("gone")

// failingWriter fails once n bytes are written.
type failingWriter struct{ n int }

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.n -= len(p); w.n < 0 {
		return 0, errGone
	}
	return len(p), nil
}

// children lists this process's child processes, zombies (ended but not waited for) included,
// from /proc.
func children(t *testing.T) []string {
	t.Helper()
	stats, err := filepath.Glob("/proc/[0-9]*/stat")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range stats {
		b, err := os.ReadFile(p)
		if err != nil {
			continue // ended meanwhile
		}
		// pid (comm) state ppid ...: comm may have spaces, so after its last ')'.
		s := string(b)
		i := strings.LastIndexByte(s, ')')
		if i < 0 {
			continue
		}
		f := strings.Fields(s[i+1:])
		if len(f) > 1 && f[1] == fmt.Sprint(os.Getpid()) {
			out = append(out, s[:i+1]+" "+f[0])
		}
	}
	return out
}
