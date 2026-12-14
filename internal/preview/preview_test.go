package preview

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kouui/local-review/internal/hub"
	"github.com/kouui/local-review/internal/review"
	"github.com/kouui/local-review/internal/testutil"
)

const ui = "http://127.0.0.1:7400"

// testKey is the servers' key for the working tree with ignored files (IgnoredRev).
const testKey = "0123456789abcdef0123456789abcdef"

type env struct {
	t *testing.T
	// The servers of pages with their scripts and without.
	url, nojs string
	fx        *testutil.Repo
	head      string
}

func start(t *testing.T) *env {
	fx := testutil.Standard(t)
	fx.Write("site/index.html", "<!doctype html>\n<html><head><link rel=stylesheet href=css/a.css></head><body><p>hi</p></body></html>\n")
	fx.Write("site/css/a.css", "p { color: red }\n")
	fx.Write("site/img/dot.png", "\x89PNG\r\n\x1a\n")
	fx.Write("site/img/dot.svg", `<svg xmlns="http://www.w3.org/2000/svg"><script>parent.x = 1</script></svg>`+"\n")
	fx.Write("site/app.js", "document.body.dataset.ran = 1\n")
	fx.Write("site/notes.TXT", "notes\n")
	fx.Write(".gitignore", ".env\n")
	fx.Write(".env", "SECRET=1\n")
	fx.Git("add", "site", ".gitignore")
	fx.Git("commit", "-qm", "site")
	fx.Write("site/index.html", "<p>edited</p>\n")
	repo, err := review.Open(fx.Dir)
	if err != nil {
		t.Fatal(err)
	}
	h := hub.New()
	h.Add(&hub.App{Repo: repo, Base: "main", Mode: "branch"})
	srv := httptest.NewServer(&Server{Hub: h, Mode: "js", Script: []byte("/*annotate*/"), Origins: []string{ui}, IgnoredKey: testKey})
	t.Cleanup(srv.Close)
	nojs := httptest.NewServer(&Server{Hub: h, Mode: "nojs", Script: []byte("/*annotate*/"), Origins: []string{ui}, IgnoredKey: testKey})
	t.Cleanup(nojs.Close)
	return &env{t: t, url: srv.URL, nojs: nojs.URL, fx: fx, head: fx.Git("rev-parse", "HEAD")}
}

// get requests a raw path (sent as it is, not cleaned by the client), from the server of its
// mode.
func (e *env) get(raw string) (int, string, http.Header) {
	e.t.Helper()
	base := e.url
	if strings.Contains(raw, "/nojs/") {
		base = e.nojs
	}
	return e.getFrom(base, raw)
}

func (e *env) getFrom(base, raw string) (int, string, http.Header) {
	e.t.Helper()
	conn, err := net.Dial("tcp", strings.TrimPrefix(base, "http://"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer conn.Close()
	req := "GET " + raw + " HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n\r\n"
	if _, err := io.WriteString(conn, req); err != nil {
		e.t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), resp.Header
}

func TestServesTheFilesOfAWorktreeOrACommit(t *testing.T) {
	e := start(t)
	id := filepath.Base(e.fx.Dir)
	for _, c := range []struct{ path, ctype, body string }{
		{"/" + id + "/worktree/js/site/css/a.css", "text/css; charset=utf-8", "p { color: red }\n"},
		{"/" + id + "/worktree/nojs/site/img/dot.png", "image/png", "\x89PNG\r\n\x1a\n"},
		{"/" + id + "/worktree/js/site/app.js", "text/javascript; charset=utf-8", "document.body.dataset.ran = 1\n"},
		{"/" + id + "/worktree/js/site/notes.TXT", "text/plain; charset=utf-8", "notes\n"},
		{"/" + id + "/worktree/js/Foo.kt", "", testutil.FooV2},
		{"/" + id + "/" + e.head + "/js/site/css/a.css", "text/css; charset=utf-8", "p { color: red }\n"},
		{"/" + id + "/" + e.head + "/js/Gone.txt", "", ""},
		{"/" + id + "/" + e.head + "/js/Foo.kt", "", testutil.FooV2},
	} {
		code, body, h := e.get(c.path)
		if c.ctype == "" && c.body == "" { // not at that commit
			if code != 404 {
				t.Errorf("%s: %d", c.path, code)
			}
			continue
		}
		if code != 200 || (c.ctype != "" && h.Get("Content-Type") != c.ctype) || body != c.body {
			t.Errorf("%s: %d %q %q", c.path, code, h.Get("Content-Type"), body)
		}
		if h.Get("Access-Control-Allow-Origin") != "" || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: headers %v", c.path, h)
		}
	}
	// HTML pages get the annotation script; the working tree has the edit, the commit doesn't.
	code, body, h := e.get("/" + id + "/worktree/js/site/index.html")
	if code != 200 || !strings.HasPrefix(body, `<script nonce="`) || !strings.HasSuffix(body, "</script><p>edited</p>\n") ||
		h.Get("Content-Security-Policy") != "frame-ancestors 'self' "+ui {
		t.Fatalf("worktree page: %d %q %v", code, body, h)
	}
	code, body, h = e.get("/" + id + "/" + e.head + "/nojs/site/")
	m := regexp.MustCompile(`^<!doctype html>\n<html><head><script nonce="([^"]+)" data-local-review-origins="\[&#34;http://127.0.0.1:7400&#34;\]">/\*annotate\*/</script><link`).FindStringSubmatch(body)
	if code != 200 || m == nil {
		t.Fatalf("committed page: %d %q", code, body)
	}
	// Without the page's own scripts: only the annotation script's nonce may run.
	if csp := h.Get("Content-Security-Policy"); csp != "frame-ancestors 'self' "+ui+"; script-src 'nonce-"+m[1]+"'; object-src 'none'" {
		t.Fatalf("nojs CSP: %s", csp)
	}
	if _, b, _ := e.get("/" + id + "/" + e.head + "/nojs/site/"); strings.Contains(b, m[1]) {
		t.Fatal("a nonce was used twice")
	}
	// Other documents run no script at all without the page's scripts: an SVG opened from a
	// page, say, would be on the page's origin.
	for _, p := range []string{"site/img/dot.svg", "site/css/a.css", "site/notes.TXT"} {
		_, _, h := e.get("/" + id + "/worktree/nojs/" + p)
		if csp := h.Get("Content-Security-Policy"); csp != "frame-ancestors 'self' "+ui+"; script-src 'none'; object-src 'none'" {
			t.Errorf("nojs %s: CSP %s", p, csp)
		}
		if _, _, h := e.get("/" + id + "/worktree/js/" + p); h.Get("Content-Security-Policy") != "frame-ancestors 'self' "+ui {
			t.Errorf("js %s: CSP %s", p, h.Get("Content-Security-Policy"))
		}
	}
}

// Pages with their scripts and pages without are on different origins: each server serves its
// own mode only, so a page without scripts can't load one with them on its own origin.
func TestEachModeHasAnOriginOfItsOwn(t *testing.T) {
	e := start(t)
	id := filepath.Base(e.fx.Dir)
	for _, p := range []string{"site/index.html", "site/app.js", "site/img/dot.svg"} {
		if code, _, _ := e.getFrom(e.url, "/"+id+"/worktree/js/"+p); code != 200 {
			t.Errorf("js %s on the js origin: %d", p, code)
		}
		if code, _, _ := e.getFrom(e.nojs, "/"+id+"/worktree/nojs/"+p); code != 200 {
			t.Errorf("nojs %s on the nojs origin: %d", p, code)
		}
		if code, body, _ := e.getFrom(e.nojs, "/"+id+"/worktree/js/"+p); code != 404 {
			t.Errorf("js %s on the nojs origin: %d %q", p, code, body)
		}
		if code, body, _ := e.getFrom(e.url, "/"+id+"/worktree/nojs/"+p); code != 404 {
			t.Errorf("nojs %s on the js origin: %d %q", p, code, body)
		}
	}
}

func TestServesNothingElse(t *testing.T) {
	e := start(t)
	id := filepath.Base(e.fx.Dir)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(outside, []byte("secret\n"), 0o644)
	if err := os.Symlink(outside, filepath.Join(e.fx.Dir, "site", "leak.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("css/a.css", filepath.Join(e.fx.Dir, "site", "inside.css")); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := e.get("/" + id + "/worktree/js/site/inside.css"); code != 200 || body != "p { color: red }\n" {
		t.Fatalf("a link inside the worktree: %d %q", code, body)
	}
	for _, p := range []string{
		// No API, on any path.
		"/api/meta", "/api/comments", "/w/" + id + "/api/meta", "/" + id + "/api/comments", "/" + id + "/worktree/js/api/comments",
		// Paths that climb out, plainly or encoded, and links that point out.
		"/" + id + "/worktree/js/../../../etc/passwd", "/" + id + "/worktree/js/site/../../Foo.kt", "/" + id + "/worktree/js/%2e%2e/%2e%2e/etc/passwd",
		"/" + id + "/worktree/js/..%2f..%2fetc%2fpasswd", "/" + id + "/worktree/js//etc/passwd", "/" + id + "/worktree/js/site%5c..%5c..%5cFoo.kt",
		"/" + id + "/worktree/js/site/leak.txt",
		// Git's files, ignored files, and revisions that aren't a commit's full sha.
		"/" + id + "/worktree/js/.git/config", "/" + id + "/worktree/js/.GIT/HEAD", "/" + id + "/worktree/js/.env",
		"/" + id + "/HEAD/js/Foo.kt", "/" + id + "/main/js/Foo.kt", "/" + id + "/" + e.head[:12] + "/js/Foo.kt",
		"/" + id + "/" + strings.Repeat("0", 40) + "/js/Foo.kt", "/" + id + "/" + e.fx.Git("rev-parse", "HEAD^{tree}") + "/js/Foo.kt",
		// Unknown worktrees and modes, and the root.
		"/nope/worktree/js/Foo.kt", "/" + id + "/worktree/x/Foo.kt", "/" + id + "/worktree/js", "/",
	} {
		if code, body, _ := e.get(p); code != 404 || strings.Contains(body, "secret") || strings.Contains(body, "root:") {
			t.Errorf("%s: %d %q", p, code, body)
		}
	}
	req, _ := http.NewRequest("GET", e.url+"/"+id+"/worktree/js/Foo.kt", nil)
	req.Host = "evil.example"
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 403 {
		t.Fatalf("DNS rebinding: %v %v", resp, err)
	}
	resp, err := http.Post(e.url+"/"+id+"/worktree/js/Foo.kt", "text/plain", strings.NewReader("x"))
	if err != nil || resp.StatusCode != 405 {
		t.Fatalf("POST: %v %v", resp, err)
	}
}

// Files git ignores are served only under IgnoredRev, with the server's key; nothing in .git and
// nothing secret-looking is served under any rev, nor through a link.
func TestServesIgnoredFilesOnlyWithTheKey(t *testing.T) {
	e := start(t)
	id := filepath.Base(e.fx.Dir)
	e.fx.Write("site/cert.pem", "-----BEGIN PRIVATE KEY-----\n")
	e.fx.Git("add", "site/cert.pem")
	e.fx.Git("commit", "-qm", "a key")
	head := e.fx.Git("rev-parse", "HEAD")
	os.WriteFile(filepath.Join(e.fx.Dir, ".git", "info", "exclude"), []byte("build/\n*.log\n"), 0o644)
	e.fx.Write("build/page.html", "<p>built</p>\n")
	e.fx.Write("site/debug.log", "log\n")
	e.fx.Write("site/id_rsa", "key\n")
	if err := os.Symlink("../.env", filepath.Join(e.fx.Dir, "site", "to-env")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("debug.log", filepath.Join(e.fx.Dir, "site", "to-log")); err != nil {
		t.Fatal(err)
	}
	with := "/" + id + "/" + IgnoredRev(testKey)
	for _, p := range []string{"build/page.html", "site/debug.log", "site/to-log"} {
		if code, _, _ := e.get("/" + id + "/worktree/js/" + p); code != 404 {
			t.Errorf("%s without the key: %d", p, code)
		}
		if code, _, _ := e.get("/" + id + "/worktree+nope/js/" + p); code != 404 {
			t.Errorf("%s with another key: %d", p, code)
		}
	}
	if code, body, _ := e.get(with + "/js/site/debug.log"); code != 200 || body != "log\n" {
		t.Fatalf("an ignored file with the key: %d %q", code, body)
	}
	if code, body, _ := e.get(with + "/nojs/site/to-log"); code != 200 || body != "log\n" {
		t.Fatalf("a link to an ignored file with the key: %d %q", code, body)
	}
	if code, body, _ := e.get(with + "/nojs/build/page.html"); code != 200 || !strings.HasSuffix(body, "</script><p>built</p>\n") {
		t.Fatalf("an ignored page with the key: %d %q", code, body)
	}
	if code, body, _ := e.get(with + "/js/Foo.kt"); code != 200 || body != testutil.FooV2 {
		t.Fatalf("a file with the key: %d %q", code, body)
	}
	for _, p := range []string{"/worktree/js/.env", with + "/js/.env", with + "/js/site/to-env", "/worktree/js/site/to-env", with + "/js/site/id_rsa",
		"/worktree/js/site/id_rsa", with + "/js/site/cert.pem", "/worktree/js/site/cert.pem", "/" + head + "/js/site/cert.pem", with + "/js/.git/config"} {
		if !strings.HasPrefix(p, "/"+id) {
			p = "/" + id + p
		}
		if code, body, _ := e.get(p); code != 404 || strings.Contains(body, "SECRET") || strings.Contains(body, "KEY") {
			t.Errorf("%s: %d %q", p, code, body)
		}
	}
	// A server without a key serves no ignored files under any rev.
	h := hub.New()
	h.Add(&hub.App{Repo: must(review.Open(e.fx.Dir)), Base: "main", Mode: "branch"})
	keyless := httptest.NewServer(&Server{Hub: h, Mode: "js", Origins: []string{ui}})
	t.Cleanup(keyless.Close)
	for _, rev := range []string{"worktree+", IgnoredRev(testKey)} {
		if code, _, _ := e.getFrom(keyless.URL, "/"+id+"/"+rev+"/js/site/debug.log"); code != 404 {
			t.Errorf("keyless %s: %d", rev, code)
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestHeadStart(t *testing.T) {
	for page, want := range map[string]string{
		"<!doctype html>\n<html lang=en>\n<head>\n<title>x</title>": "<!doctype html>\n<html lang=en>\n<head>|\n<title>x</title>",
		"<!DOCTYPE html><HEAD class=a><meta charset=utf-8>":         "<!DOCTYPE html><HEAD class=a>|<meta charset=utf-8>",
		"<!doctype html>\n<title>x</title>":                         "<!doctype html>|\n<title>x</title>",
		"<!-- a --><!doctype html><body>x":                          "<!-- a --><!doctype html>|<body>x",
		"\xef\xbb\xbf<!doctype html><p>x":                           "\xef\xbb\xbf<!doctype html>|<p>x",
		"<p>just a fragment</p>":                                    "|<p>just a fragment</p>",
		"hello <b>world</b>":                                        "|hello <b>world</b>",
		"":                                                          "|",
	} {
		at := headStart([]byte(page))
		if got := page[:at] + "|" + page[at:]; got != want {
			t.Errorf("%q: %q", page, got)
		}
	}
}

// The images the Snapshot view shows get their type by extension, whatever its case and whatever
// the system's own table says (Go's has no .bmp).
func TestImageTypes(t *testing.T) {
	for name, want := range map[string]string{
		"a.png": "image/png", "a.JPG": "image/jpeg", "a.jpeg": "image/jpeg", "a.Gif": "image/gif", "a.webp": "image/webp",
		"a.avif": "image/avif", "a.ico": "image/x-icon", "a.BMP": "image/bmp", "a.svg": "image/svg+xml",
	} {
		if got := contentType(name, []byte("BM")); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
}
