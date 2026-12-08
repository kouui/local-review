package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/kouui/local-review/internal/review"
	"github.com/kouui/local-review/internal/testutil"
)

// Downloads from the Snapshot view's tree: /api/download takes path, rev and ignored as
// /api/file does, and answers a file as it is or a folder as a zip of what the tree lists in it.

// download asks for one, with the query given, and returns the status, body and headers.
func (e *env) download(query string) (int, []byte, map[string]string) {
	e.t.Helper()
	code, body, h := e.do("GET", "/api/download?"+query, "", nil)
	hs := map[string]string{}
	for _, k := range []string{"Content-Type", "Content-Disposition", "X-Content-Type-Options", "Cache-Control", "Content-Length"} {
		hs[k] = h.Get(k)
	}
	return code, []byte(body), hs
}

// unzip reads a zip: each entry's content by its name (folders end in /).
func unzip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("not a zip (%d bytes): %v %q", len(data), err, data[:min(len(data), 200)])
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

func names(m map[string]string) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func q(params ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(params); i += 2 {
		v.Set(params[i], params[i+1])
	}
	return v.Encode()
}

// binary is content with NUL bytes and bytes that are not UTF-8.
var binary = string([]byte{0x89, 'P', 'N', 'G', 0, 0xff, 0xfe, 0, 1, 2, 3, '\n', 0x80})

func TestDownloadAFile(t *testing.T) {
	e := start(t)
	fx := &testutil.Repo{T: t, Dir: e.repo.Root()}
	fx.Write("数据 \"v1\".bin", binary)
	fx.Git("add", "-A")
	fx.Git("commit", "-qm", "binary")
	fx.Write("数据 \"v1\".bin", binary+"changed")
	// The working tree's file, as it is on disk.
	code, body, h := e.download(q("path", "数据 \"v1\".bin"))
	if code != 200 || string(body) != binary+"changed" {
		t.Fatalf("worktree: %d %q", code, body)
	}
	want := map[string]string{
		"Content-Type": "application/octet-stream", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store",
		"Content-Length": fmt.Sprint(len(binary) + 7),
		// ASCII stand-in for old clients, then the name itself, percent-encoded UTF-8.
		"Content-Disposition": `attachment; filename="__ _v1_.bin"; filename*=UTF-8''%E6%95%B0%E6%8D%AE%20%22v1%22.bin`,
	}
	if !reflect.DeepEqual(h, want) {
		t.Fatalf("headers: %v; want %v", h, want)
	}
	// A commit's, as in its git object: by name or sha.
	for _, rev := range []string{"HEAD", fx.Git("rev-parse", "HEAD")} {
		if code, body, _ := e.download(q("path", "数据 \"v1\".bin", "rev", rev)); code != 200 || string(body) != binary {
			t.Fatalf("at %s: %d %q", rev, code, body)
		}
	}
	if code, body, h := e.download(q("path", "Foo.kt", "rev", "main")); code != 200 || string(body) != testutil.FooV1 ||
		h["Content-Disposition"] != `attachment; filename="Foo.kt"; filename*=UTF-8''Foo.kt` {
		t.Fatalf("Foo.kt at main: %d %q %v", code, body, h)
	}
	if code, body, _ := e.download(q("path", "Foo.kt")); code != 200 || string(body) != testutil.FooV2 {
		t.Fatalf("Foo.kt: %d %q", code, body)
	}
	// What isn't there, at a revision or at all, is an error, not a file.
	for _, query := range []string{q("path", "Gone.txt"), q("path", "Gone.txt", "rev", "HEAD"), q("path", "Foo.kt", "rev", "nope"),
		q("path", "Foo.kt/x")} {
		if code, body, h := e.download(query); code == 200 || h["Content-Disposition"] != "" || !strings.Contains(string(body), `"error"`) {
			t.Errorf("%s: %d %s %v", query, code, body, h)
		}
	}
	// Only on loopback names, like the rest of the API.
	if code, _, _ := e.do("GET", "/api/download?path=Foo.kt", "", map[string]string{"Host": "evil.example"}); code != 403 {
		t.Fatalf("evil host: %d", code)
	}
}

func TestDownloadAFolderAsAZip(t *testing.T) {
	e := start(t)
	fx := &testutil.Repo{T: t, Dir: e.repo.Root()}
	fx.Write("app/main.go", "package main\n")
	fx.Write("app/assets/logo.png", binary)
	fx.Write("app/assets/deep/x.txt", "x\n")
	fx.Git("add", "-A")
	fx.Git("commit", "-qm", "app")
	head := fx.Git("rev-parse", "HEAD")
	fx.Write("app/main.go", "package main // edited\n")
	fx.Write("app/notes 説明.md", "untracked\n")
	os.MkdirAll(filepath.Join(fx.Dir, "app/empty/inner"), 0o755)

	// The working tree: what the tree lists in it, by paths relative to the folder, folders with
	// nothing in them included.
	code, body, h := e.download(q("path", "app"))
	if code != 200 || h["Content-Type"] != "application/zip" || h["X-Content-Type-Options"] != "nosniff" || h["Cache-Control"] != "no-store" ||
		h["Content-Disposition"] != `attachment; filename="app.zip"; filename*=UTF-8''app.zip` {
		t.Fatalf("worktree: %d %v %q", code, h, body[:min(len(body), 200)])
	}
	got := unzip(t, body)
	want := map[string]string{"main.go": "package main // edited\n", "notes 説明.md": "untracked\n", "assets/logo.png": binary,
		"assets/deep/x.txt": "x\n", "empty/": "", "empty/inner/": ""}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("worktree zip: %v; want %v", got, want)
	}
	// The same files as the tree lists.
	_, tree := e.get("/api/tree")
	var listed []string
	for _, f := range strs(tree["files"]) {
		if strings.HasPrefix(f, "app/") {
			listed = append(listed, strings.TrimPrefix(f, "app/"))
		}
	}
	for _, d := range strs(tree["dirs"]) {
		if strings.HasPrefix(d, "app/") {
			listed = append(listed, strings.TrimPrefix(d, "app/")+"/")
		}
	}
	sort.Strings(listed)
	if !reflect.DeepEqual(names(got), listed) {
		t.Fatalf("zip %v; tree %v", names(got), listed)
	}
	// A folder in it, and a commit's folder: its files in git.
	if _, body, _ := e.download(q("path", "app/assets")); !reflect.DeepEqual(unzip(t, body), map[string]string{"logo.png": binary, "deep/x.txt": "x\n"}) {
		t.Fatalf("app/assets: %v", unzip(t, body))
	}
	for _, rev := range []string{"HEAD", head} {
		code, body, h := e.download(q("path", "app", "rev", rev))
		want := map[string]string{"main.go": "package main\n", "assets/logo.png": binary, "assets/deep/x.txt": "x\n"}
		if code != 200 || h["Content-Disposition"] != `attachment; filename="app.zip"; filename*=UTF-8''app.zip` || !reflect.DeepEqual(unzip(t, body), want) {
			t.Fatalf("at %s: %d %v %v", rev, code, h, unzip(t, body))
		}
	}
	// The top of the tree, no path: named after the worktree.
	name := filepath.Base(fx.Dir)
	code, body, h = e.download("")
	if code != 200 || h["Content-Disposition"] != fmt.Sprintf(`attachment; filename="%s.zip"; filename*=UTF-8''%s.zip`, name, name) {
		t.Fatalf("top: %d %v", code, h)
	}
	top := names(unzip(t, body))
	wantTop := []string{"Foo.kt", "New File.md", "app/assets/deep/x.txt", "app/assets/logo.png", "app/empty/", "app/empty/inner/", "app/main.go", "app/notes 説明.md"}
	if !reflect.DeepEqual(top, wantTop) {
		t.Fatalf("top: %v", top)
	}
	if _, body, _ := e.download(q("rev", "main")); !reflect.DeepEqual(unzip(t, body), map[string]string{"Foo.kt": testutil.FooV1, "Gone.txt": "old stuff\n"}) {
		t.Fatalf("top at main: %v", unzip(t, body))
	}
	// A folder that isn't there at that revision.
	if code, body, _ := e.download(q("path", "app", "rev", "main")); code != 400 || !strings.Contains(string(body), "no such file or folder") {
		t.Fatalf("app at main: %d %s", code, body)
	}
}

func TestDownloadsFollowShowIgnored(t *testing.T) {
	e := withIgnored(t)
	// Off: none of what git ignores, in the top's zip or asked for by name.
	_, body, _ := e.download("")
	off := names(unzip(t, body))
	for _, n := range off {
		if strings.HasSuffix(n, ".log") || strings.HasPrefix(n, "node_modules/") || strings.HasPrefix(n, "build/") || n == "log-link" {
			t.Errorf("off: the zip has %s", n)
		}
	}
	for _, p := range []string{"debug.log", "node_modules", "node_modules/pkg", "node_modules/top.js", "build", "src/trace.log", "log-link"} {
		if code, v := e.get("/api/download?" + q("path", p)); code != 403 || v["reason"] != "ignored" {
			t.Errorf("%s off: %d %v", p, code, v)
		}
	}
	// On: all of it, the folders git ignores as a whole with what is in them, as the tree lists
	// them when opened.
	_, body, _ = e.download(q("ignored", "1"))
	on := unzip(t, body)
	for n, text := range map[string]string{"debug.log": "ignored\n", "src/trace.log": "ignored too\n", "node_modules/top.js": "top\n",
		"node_modules/pkg/index.js": "pkg\n", "build/out.html": "<p>built</p>\n", "log-link": "ignored\n"} {
		if on[n] != text {
			t.Errorf("on: %s is %q; want %q", n, on[n], text)
		}
	}
	if code, body, _ := e.download(q("path", "node_modules", "ignored", "1")); code != 200 ||
		!reflect.DeepEqual(unzip(t, body), map[string]string{"top.js": "top\n", "pkg/": "", "pkg/index.js": "pkg\n"}) {
		t.Fatalf("node_modules on: %d %v", code, unzip(t, body))
	}
	if code, body, _ := e.download(q("path", "node_modules/pkg", "ignored", "1")); code != 200 || !reflect.DeepEqual(unzip(t, body), map[string]string{"index.js": "pkg\n"}) {
		t.Fatalf("node_modules/pkg on: %d %v", code, unzip(t, body))
	}
	if code, body, _ := e.download(q("path", "debug.log", "ignored", "1")); code != 200 || string(body) != "ignored\n" {
		t.Fatalf("debug.log on: %d %q", code, body)
	}
	// Without ignored files, the zip is what the tree lists then.
	_, tree := e.get("/api/tree")
	want := strs(tree["files"])
	sort.Strings(want)
	var gotFiles []string
	for _, n := range off {
		if !strings.HasSuffix(n, "/") {
			gotFiles = append(gotFiles, n)
		}
	}
	// nm-link is listed (a link to a folder) but has no content to put in a zip.
	want = without(want, "nm-link", "certs-link")
	if !reflect.DeepEqual(gotFiles, want) {
		t.Fatalf("off: zip %v; tree %v", gotFiles, want)
	}
	// A folder git ignores with more in it than the tree lists is refused, not cut short.
	many := filepath.Join(e.repo.Root(), "node_modules", "many")
	os.MkdirAll(many, 0o755)
	for i := range review.MaxDirEntries + 1 {
		os.WriteFile(filepath.Join(many, fmt.Sprintf("f%05d.js", i)), nil, 0o644)
	}
	if code, v := e.get("/api/download?" + q("path", "node_modules", "ignored", "1")); code != 400 || !strings.Contains(fmt.Sprint(v["error"]), "more than") {
		t.Fatalf("a big ignored folder: %d %v", code, v)
	}
}

func without(list []string, drop ...string) []string {
	out := []string{}
	for _, x := range list {
		keep := true
		for _, d := range drop {
			keep = keep && x != d
		}
		if keep {
			out = append(out, x)
		}
	}
	return out
}

// What /api/file refuses, /api/download refuses the same way; a zip has none of it.
func TestDownloadsRefuseWhatFileRefuses(t *testing.T) {
	e := withIgnored(t)
	root := e.repo.Root()
	outside := filepath.Join(filepath.Dir(root), "outside")
	os.MkdirAll(outside, 0o755)
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE\n"), 0o644)
	os.MkdirAll(filepath.Join(root, "links"), 0o755)
	os.WriteFile(filepath.Join(root, "links", "ok.txt"), []byte("ok\n"), 0o644)
	for name, target := range map[string]string{"links/out-file": filepath.Join(outside, "secret.txt"), "links/out-dir": outside,
		"links/env": "../.env", "links/git": "../.git/config", "links/nowhere": "missing.txt"} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, ig := range []string{"", "1"} {
		for _, p := range []string{".git/config", ".git", ".GIT/HEAD", ".env", ".ENV", "alias.txt", "certs/server.key", "links/out-file",
			"links/out-dir", "links/env", "links/git", "links/nowhere", "../outside/secret.txt", "..", "a/../Foo.kt", "/etc/passwd", "Foo.kt\x00"} {
			fcode, fv := e.get("/api/file?" + q("path", p, "ignored", ig))
			code, body, h := e.download(q("path", p, "ignored", ig))
			var v map[string]any
			json.Unmarshal(body, &v)
			if fcode == 200 || code != fcode || v["reason"] != fv["reason"] || h["Content-Disposition"] != "" {
				t.Errorf("%q ignored=%s: download %d %v, file %d %v", p, ig, code, v, fcode, fv)
			}
		}
		// A tracked key, at a commit.
		if code, v := e.get("/api/download?" + q("path", "config/prod.pem", "rev", "HEAD", "ignored", ig)); code != 403 || v["reason"] != "secret" {
			t.Errorf("config/prod.pem at HEAD: %d %v", code, v)
		}
		// In zips: never .git, secret-looking files or what links outside lead to; a link inside
		// the worktree is read where it leads, if that is shown.
		for _, rev := range []string{"", "HEAD"} {
			code, body, _ := e.download(q("rev", rev, "ignored", ig))
			if code != 200 {
				t.Fatalf("top at %q: %d %s", rev, code, body)
			}
			z := unzip(t, body)
			for n, text := range z {
				if strings.HasPrefix(strings.ToLower(n), ".git/") || n == ".env" || strings.HasSuffix(n, ".key") || strings.HasSuffix(n, ".pem") ||
					strings.HasPrefix(n, "links/") && n != "links/ok.txt" || n == "alias.txt" ||
					strings.Contains(text, "SECRET=1") || strings.Contains(text, "OUTSIDE") || strings.Contains(text, "PRIVATE") {
					t.Errorf("top at %q ignored=%s has %s: %q", rev, ig, n, text)
				}
			}
			if rev == "" && (z["links/ok.txt"] != "ok\n" || z["certs/readme.txt"] != "certs\n" || z[".env.example"] != "SECRET=\n") {
				t.Errorf("top ignored=%s: %v", ig, names(z))
			}
		}
		if _, body, _ := e.download(q("path", "certs", "ignored", ig)); !reflect.DeepEqual(unzip(t, body), map[string]string{"readme.txt": "certs\n"}) {
			t.Errorf("certs ignored=%s: %v", ig, unzip(t, body))
		}
		// A link to a folder is downloaded as what the tree shows it as, a file: there is none.
		if code, _ := e.get("/api/download?" + q("path", "certs-link", "ignored", ig)); code == 200 {
			t.Errorf("certs-link ignored=%s: %d", ig, code)
		}
	}
}

// A file over review.MaxRawSize is refused on its own, and cuts its folder's zip off part way:
// the browser sees the download fail instead of keeping half a zip.
func TestDownloadsOfFilesTooLarge(t *testing.T) {
	e := start(t)
	os.MkdirAll(filepath.Join(e.repo.Root(), "big"), 0o755)
	os.WriteFile(filepath.Join(e.repo.Root(), "big", "a.txt"), []byte("a\n"), 0o644)
	f, err := os.Create(filepath.Join(e.repo.Root(), "big", "huge.bin"))
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := os.Truncate(f.Name(), review.MaxRawSize+1); err != nil {
		t.Fatal(err)
	}
	if code, v := e.get("/api/download?path=big/huge.bin"); code != 400 || !strings.Contains(fmt.Sprint(v["error"]), "too large to download") {
		t.Fatalf("huge.bin: %d %v", code, v)
	}
	// Cut off before the headers are sent, or after: either way the download fails.
	resp, err := http.Get(e.url + "/api/download?path=big")
	if err == nil {
		_, err = io.ReadAll(resp.Body)
		resp.Body.Close()
	}
	if err == nil {
		t.Fatalf("big: %d with the whole body; want it cut off", resp.StatusCode)
	}
}

// A folder that became a link while git still lists files in it is a folder in the tree, and
// downloads as one, by where the link leads: an ignored folder only with ignored files shown.
func TestDownloadAFolderThatBecameALink(t *testing.T) {
	e := withIgnored(t)
	root := e.repo.Root()
	os.MkdirAll(filepath.Join(root, "lib"), 0o755)
	os.WriteFile(filepath.Join(root, "lib", "index.js"), []byte("lib\n"), 0o644)
	for _, args := range [][]string{{"add", "lib"}, {"commit", "-qm", "lib"}} {
		if out, err := gitIn(root, args...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	os.RemoveAll(filepath.Join(root, "lib"))
	if err := os.Symlink("node_modules/pkg", filepath.Join(root, "lib")); err != nil {
		t.Fatal(err)
	}
	if code, body, h := e.download(q("path", "lib", "ignored", "1")); code != 200 || h["Content-Type"] != "application/zip" ||
		!reflect.DeepEqual(unzip(t, body), map[string]string{"index.js": "pkg\n"}) {
		t.Fatalf("lib on: %d %v", code, h)
	}
	if code, v := e.get("/api/download?path=lib"); code != 403 || v["reason"] != "ignored" {
		t.Fatalf("lib off: %d %v", code, v)
	}
}
