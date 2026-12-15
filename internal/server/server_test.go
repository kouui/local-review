package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	localreview "github.com/kouui/local-review"
	"github.com/kouui/local-review/internal/hub"
	"github.com/kouui/local-review/internal/review"
	"github.com/kouui/local-review/internal/testutil"
)

type env struct {
	t    *testing.T
	url  string
	hub  *hub.Hub
	repo *review.Repo
	port int
	srv  *Server
}

func start(t *testing.T) *env {
	t.Setenv("LOCAL_REVIEW_HOME", t.TempDir())
	fx := testutil.Standard(t)
	repo, err := review.Open(fx.Dir)
	if err != nil {
		t.Fatal(err)
	}
	h := hub.New()
	h.Add(&hub.App{Repo: repo, Base: "main", Mode: "branch"})
	s := New(h, localreview.Assets)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	return &env{t: t, url: srv.URL, hub: h, repo: repo, port: port, srv: s}
}

func (e *env) do(method, path, body string, header map[string]string) (int, string, http.Header) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.url+path, strings.NewReader(body))
	for k, v := range header {
		if k == "Host" {
			req.Host = v
		} else {
			req.Header.Set(k, v)
		}
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func (e *env) get(path string) (int, map[string]any) {
	e.t.Helper()
	code, body, _ := e.do("GET", path, "", nil)
	var v map[string]any
	json.Unmarshal([]byte(body), &v)
	return code, v
}

func (e *env) post(path, body string) (int, map[string]any) {
	e.t.Helper()
	code, b, _ := e.do("POST", path, body, map[string]string{"X-Local-Review": "1"})
	var v map[string]any
	json.Unmarshal([]byte(b), &v)
	return code, v
}

func TestHTTPGuards(t *testing.T) {
	e := start(t)
	code, meta := e.get("/api/meta")
	if code != 200 || meta["root"] != e.repo.Root() {
		t.Fatalf("meta: %d %v", code, meta)
	}
	if code, body, _ := e.do("GET", "/w/"+filepath.Base(e.repo.Root())+"/", "", nil); code != 200 || !strings.Contains(body, "local-review") {
		t.Fatalf("ui: %d", code)
	}
	if code, body, _ := e.do("POST", "/api/submit", "{}", nil); code != 403 || body != "forbidden" { // no custom header
		t.Fatalf("submit without header: %d %s", code, body)
	}
	if code, _, _ := e.do("GET", "/api/meta", "", map[string]string{"Host": "evil.example"}); code != 403 {
		t.Fatalf("evil host: %d", code)
	}
	if code, _, _ := e.do("POST", "/api/comments", `{"body":"x"}`, map[string]string{"Host": "evil.example:80", "X-Local-Review": "1"}); code != 403 {
		t.Fatalf("evil host post: %d", code)
	}
	if code, _, _ := e.do("GET", "/api/meta", "", map[string]string{"Host": "localhost:1"}); code != 200 {
		t.Fatalf("localhost: %d", code)
	}
	// Like Python's json.loads, a body with anything after the JSON object is refused and
	// changes nothing.
	for _, bad := range []string{`{"body":"x"}garbage`, `{"body":"x"}{"body":"y"}`, `{"body":"x"} 1`} {
		if code, v := e.post("/api/comments", bad); code != 400 || v["error"] == nil {
			t.Fatalf("trailing data %q: %d %v", bad, code, v)
		}
	}
	if _, payload := e.get("/api/comments"); len(payload["comments"].([]any)) != 0 {
		t.Fatalf("a refused body created a comment: %v", payload["comments"])
	}
	code, c := e.post("/api/comments", "{\"file\": \"Foo.kt\", \"side\": \"new\", \"line\": 6, \"body\": \"hi\"}\n  ")
	if code != 200 || c["status"] != "draft" {
		t.Fatalf("comment: %d %v", code, c)
	}
	code, m := e.post("/api/chat", `{"body": "hello", "ref": {"file": "Foo.kt", "side": "new", "line": 6}}`)
	if code != 200 || m["ref"].(map[string]any)["selector"].(map[string]any)["line_text"] != "    return 42 // magic" {
		t.Fatalf("chat: %d %v", code, m)
	}
	_, payload := e.get("/api/comments")
	ref := payload["chat"].([]any)[0].(map[string]any)["ref"].(map[string]any)
	if ref["current_line"] != 6.0 || payload["watching"] != false {
		t.Fatalf("payload: %v", payload)
	}
}

func TestOneServerManyWorktrees(t *testing.T) {
	e := start(t)
	first := filepath.Base(e.repo.Root())
	other := testutil.Init(t)
	other.Git("commit", "-q", "--allow-empty", "-m", "base")

	// Attach another worktree the way a second `serve` does.
	head := "HEAD"
	path, err := hub.Attach(e.port, hub.Spec{Root: other.Dir, Base: &head})
	if err != nil {
		t.Fatal(err)
	}
	second := strings.Split(path, "/")[2]
	listing, ok := hub.Probe(e.port)
	if !ok || len(listing) != 2 || listing[0].ID != first || listing[1].ID != second {
		t.Fatalf("listing: %v", listing)
	}
	for id, root := range map[string]string{first: e.repo.Root(), second: other.Dir} {
		if _, meta := e.get("/w/" + id + "/api/meta"); meta["root"] != root {
			t.Fatalf("%s: %v", id, meta)
		}
	}
	if code, _, h := e.do("GET", "/", "", nil); code != 302 || h.Get("Location") != "/w/"+first+"/" {
		t.Fatalf("redirect: %d %v", code, h)
	}
	if code, _ := e.get("/w/nope/api/meta"); code != 404 {
		t.Fatalf("unknown worktree: %d", code)
	}
	bad := "no-such-ref"
	if _, err := hub.Attach(e.port, hub.Spec{Root: other.Dir, Base: &bad}); err == nil || err.Error() != "unknown base ref: no-such-ref" {
		t.Fatalf("bad base: %v", err)
	}

	// Attached worktrees are remembered, and can be detached.
	var specs []map[string]any
	data, _ := os.ReadFile(hub.File())
	json.Unmarshal(data, &specs)
	if len(specs) != 1 || specs[0]["root"] != other.Dir || specs[0]["base"] != "HEAD" || specs[0]["mode"] != nil {
		t.Fatalf("hub file: %s", data)
	}
	again := hub.New()
	again.Load()
	if l := again.Listing(); len(l) != 1 || l[0].Root != other.Dir {
		t.Fatalf("reloaded: %v", l)
	}
	removed, err := hub.Detach(e.port, other.Dir)
	if err != nil || !removed {
		t.Fatalf("detach: %v %v", removed, err)
	}
	if listing, _ := hub.Probe(e.port); len(listing) != 1 || listing[0].ID != first {
		t.Fatalf("after detach: %v", listing)
	}
	if data, _ := os.ReadFile(hub.File()); string(data) != "[]" {
		t.Fatalf("hub file after detach: %s", data)
	}
}

func TestAttachAndDetachNeedARoot(t *testing.T) {
	e := start(t)
	for _, p := range []string{"/api/attach", "/api/detach"} {
		if code, v := e.post(p, `{}`); code != 400 || v["error"] != "root is required" {
			t.Fatalf("%s: %d %v", p, code, v)
		}
	}
	if code, _ := e.post("/api/attach", `{"root": "/no/such/dir"}`); code != 400 {
		t.Fatalf("missing dir: %d", code)
	}
	if code, _ := e.post("/api/comments", `[1]`); code != 400 {
		t.Fatalf("non-object body: %d", code)
	}
}

func TestDiffAndRevisionValidation(t *testing.T) {
	e := start(t)
	code, view := e.get("/api/diff?mode=branch&context=abc")
	if code != 400 || view["error"] != "invalid literal for int() with base 10: 'abc'" {
		t.Fatalf("context: %d %v", code, view)
	}
	code, view = e.get("/api/diff?mode=&base=")
	if code != 200 || view["mode"] != "branch" || view["base"] != "main" {
		t.Fatalf("blank params fall back: %d %v", code, view)
	}
	for _, q := range []string{"mode=commit&rev=--all", "mode=commit&rev=nope", "mode=branch&base=--all",
		"path=Foo.kt&old_rev=--output=x&new_tree=HEAD"} {
		if code, v := e.get("/api/diff?" + q); code != 400 {
			t.Fatalf("%s: %d %v", q, code, v)
		}
	}
	pwned := filepath.Join(t.TempDir(), "pwned")
	code, _ = e.post("/api/comments", `{"body":"x","file":"Foo.kt","side":"old","line":1,"old_rev":"--output=`+pwned+`"}`)
	if _, err := os.Stat(pwned); code != 400 || err == nil {
		t.Fatalf("old_rev injection: %d", code)
	}
}

// Pages in the HTML preview run on an origin of their own: the server answers them (and any other
// site) no CORS preflight and sends no CORS headers, so they can neither post nor read answers.
func TestNoCORS(t *testing.T) {
	e := start(t)
	origin := map[string]string{"Origin": "http://127.0.0.1:7401", "Access-Control-Request-Method": "POST",
		"Access-Control-Request-Headers": "x-local-review, content-type"}
	for _, c := range []struct{ method, path, body string }{
		{"OPTIONS", "/api/comments", ""}, {"GET", "/api/comments", ""}, {"GET", "/api/meta", ""}, {"GET", "/api/worktrees", ""},
		{"POST", "/api/comments", `{"body": "x"}`},
	} {
		_, _, h := e.do(c.method, c.path, c.body, origin)
		for k := range h {
			if strings.HasPrefix(strings.ToLower(k), "access-control-") {
				t.Errorf("%s %s: %s: %s", c.method, c.path, k, h.Get(k))
			}
		}
	}
	if code, _, _ := e.do("OPTIONS", "/api/comments", "", origin); code < 400 {
		t.Fatalf("preflight answered: %d", code)
	}
	e.srv.Preview, e.srv.PreviewNoJS = "http://127.0.0.1:7401", "http://127.0.0.1:7402"
	if _, meta := e.get("/api/meta"); meta["preview"] != "http://127.0.0.1:7401" || meta["preview_nojs"] != "http://127.0.0.1:7402" {
		t.Fatalf("meta: %v", meta)
	}
}

func TestCommentsOnAnyPartOfAFile(t *testing.T) {
	e := start(t)
	code, c := e.post("/api/comments", `{"body": "the whole file", "target": {"path": "New File.md", "rev": "worktree"}, "selector": {"type": "file"}}`)
	if code != 200 || c["target"].(map[string]any)["path"] != "New File.md" || c["selector"].(map[string]any)["type"] != "file" {
		t.Fatalf("file comment: %d %v", code, c)
	}
	for _, bad := range []string{
		`{"body": "x", "target": {"path": "index.html"}, "selector": {"type": "html-element", "css": "p"}}`,
		`{"body": "x", "target": {"path": "Foo.kt"}, "selector": {"type": "sideways"}}`,
		`{"body": "x", "target": {"path": "../secret"}, "selector": {"type": "file"}}`,
		`{"body": "x", "target": {"path": "Foo.kt", "rev": "--output=x"}, "selector": {"type": "file"}}`,
		`{"body": "x", "target": {"path": "Foo.kt", "side": "old"}, "selector": {"type": "lines", "line": 1}}`,
		`{"body": "x", "target": {"path": "Nope.kt"}, "selector": {"type": "file"}}`,
	} {
		if code, v := e.post("/api/comments", bad); code != 400 || v["error"] == nil {
			t.Fatalf("%s: %d %v", bad, code, v)
		}
	}
	if _, v := e.post("/api/comments", `{"body": "x", "target": {"path": "Foo.kt"}, "selector": {"type": "html-element", "css": "body"}}`); !strings.Contains(v["error"].(string), "not an HTML file") {
		t.Fatalf("html-element: %v", v)
	}
	code, a := e.get("/api/anchors?path=New+File.md")
	list := a["comments"].([]any)
	if code != 200 || len(list) != 1 || list[0].(map[string]any)["id"] != c["id"] || a["hash"] == "" {
		t.Fatalf("anchors: %d %v", code, a)
	}
	if _, f := e.get("/api/file?path=New+File.md"); f["hash"] != a["hash"] {
		t.Fatalf("file hash %v != anchors hash %v", f["hash"], a["hash"])
	}
	for _, q := range []string{"", "path=../x", "path=Foo.kt&rev=--all", "path=Nope.kt"} {
		if code, v := e.get("/api/anchors?" + q); code != 400 {
			t.Fatalf("anchors %s: %d %v", q, code, v)
		}
	}
}

func TestUIAndAssets(t *testing.T) {
	e := start(t)
	id := filepath.Base(e.repo.Root())
	for _, p := range []string{"/w/" + id + "/", "/w/" + id} {
		code, body, h := e.do("GET", p, "", nil)
		if code != 200 || h.Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(body, `src="/assets/app.js"`) {
			t.Fatalf("%s: %d %s %.200s", p, code, h.Get("Content-Type"), body)
		}
	}
	// Assets sit at a fixed path, the same for every worktree and with none attached.
	code, body, h := e.do("GET", "/assets/app.js", "", nil)
	if code != 200 || h.Get("Content-Type") != "text/javascript; charset=utf-8" || len(body) < 1000 {
		t.Fatalf("app.js: %d %s", code, h.Get("Content-Type"))
	}
	if code, _, h := e.do("GET", "/assets/index.css", "", nil); code != 200 || h.Get("Content-Type") != "text/css; charset=utf-8" {
		t.Fatalf("css: %d %s", code, h.Get("Content-Type"))
	}
	for _, p := range []string{"/assets/nope.js", "/assets/../index.html", "/assets/", "/assets", "/vendor/highlight.min.js",
		"/api/nope", "/w/" + id + "/api/worktrees", "/w/" + id + "/assets/app.js"} {
		if code, _, _ := e.do("GET", p, "", nil); code != 404 {
			t.Fatalf("%s: %d", p, code)
		}
	}
	if code, _, _ := e.do("GET", "/assets/app.js", "", map[string]string{"Host": "evil.example"}); code != 403 {
		t.Fatalf("evil host asset: %d", code)
	}
	if code, _ := e.post("/api/nope", `{}`); code != 404 {
		t.Fatalf("post nope: %d", code)
	}
	e.hub.Remove(e.repo.Root())
	if code, v := e.get("/"); code != 404 || v["error"] != "no worktrees attached" {
		t.Fatalf("empty hub: %d %v", code, v)
	}
	if code, v := e.get("/api/meta"); code != 404 || v["error"] != "no such worktree" {
		t.Fatalf("empty hub meta: %d %v", code, v)
	}
	if code, _, _ := e.do("GET", "/assets/app.js", "", nil); code != 200 {
		t.Fatalf("assets with no worktrees: %d", code)
	}
}

func TestSnapshotRoutes(t *testing.T) {
	e := start(t)
	id := filepath.Base(e.repo.Root())
	code, tree := e.get("/w/" + id + "/api/tree")
	if code != 200 || tree["rev"] != "" || tree["commit"] != nil || len(tree["files"].([]any)) != 2 {
		t.Fatalf("working tree: %d %v", code, tree)
	}
	code, tree = e.get("/api/tree?rev=main")
	if files := tree["files"].([]any); code != 200 || tree["rev"] != "main" || len(files) != 2 || files[1] != "Gone.txt" {
		t.Fatalf("main: %d %v", code, tree)
	}
	code, f := e.get("/api/file?path=Foo.kt&rev=main")
	if code != 200 || f["text"] != testutil.FooV1 || f["binary"] != false || f["too_large"] != false || f["size"] != float64(len(testutil.FooV1)) {
		t.Fatalf("file at main: %d %v", code, f)
	}
	code, f = e.get("/api/file?path=New%20File.md&rev=")
	if code != 200 || f["text"] != "untracked new\n" || f["rev"] != "" {
		t.Fatalf("working file: %d %v", code, f)
	}
	os.WriteFile(filepath.Join(e.repo.Root(), "blob.bin"), []byte{1, 0, 2}, 0o644)
	if code, f = e.get("/api/file?path=blob.bin"); code != 200 || f["binary"] != true || f["text"] != nil {
		t.Fatalf("binary: %d %v", code, f)
	}
	secret := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(secret, []byte("PRIVATE"), 0o600)
	os.Symlink(secret, filepath.Join(e.repo.Root(), "link"))
	pwned := filepath.Join(t.TempDir(), "pwned")
	for _, q := range []string{"/api/file", "/api/file?path=../x", "/api/file?path=%2Fetc%2Fpasswd", "/api/file?path=link",
		"/api/file?path=Foo.kt&rev=nope", "/api/file?path=Foo.kt&rev=--output=" + pwned, "/api/tree?rev=--output=" + pwned,
		"/api/tree?rev=nope", "/api/file?path=Nope.kt"} {
		code, body, _ := e.do("GET", q, "", nil)
		if code != 400 || !strings.Contains(body, `"error"`) || strings.Contains(body, "PRIVATE") {
			t.Fatalf("%s: %d %s", q, code, body)
		}
	}
	if _, err := os.Stat(pwned); err == nil {
		t.Fatal("a revision was passed to git as an option")
	}
	code, revs := e.get("/api/revs")
	if code != 200 || revs["branch"] != "feature" || len(revs["commits"].([]any)) != 2 {
		t.Fatalf("revs: %d %v", code, revs)
	}
	code, view := e.get("/api/diff?mode=compare&rev=main")
	if code != 200 || view["mode"] != "compare" || len(view["files"].([]any)) != 5 {
		t.Fatalf("compare: %d %v", code, view)
	}
	for _, q := range []string{"mode=compare", "mode=compare&rev=nope", "mode=compare&rev=--all"} {
		if code, v := e.get("/api/diff?" + q); code != 400 {
			t.Fatalf("%s: %d %v", q, code, v)
		}
	}
}

// The archive is read-only over HTTP: what each clean archived, grouped and placed where it was.
func TestArchive(t *testing.T) {
	e := start(t)
	id := filepath.Base(e.repo.Root())
	for _, p := range []string{"/api/archive", "/w/" + id + "/api/archive"} {
		if code, v := e.get(p); code != 200 || len(v["cleans"].([]any)) != 0 {
			t.Fatalf("%s without an archive: %d %v", p, code, v)
		}
	}
	if _, err := os.Stat(e.repo.Store.ArchivePath()); err == nil {
		t.Fatal("reading a missing archive made one")
	}

	_, c := e.post("/api/comments", `{"file": "Foo.kt", "side": "new", "line": 6, "body": "Why 42?"}`)
	e.post("/api/submit", `{}`)
	e.post("/api/comments/"+c["id"].(string)+"/status", `{"status": "resolved"}`)
	e.post("/api/chat", `{"body": "And line 2?", "ref": {"file": "Foo.kt", "side": "new", "line": 2}}`)
	if _, err := e.repo.PostAgentChat("It returns 1.", "agent", []string{"Name it"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.repo.Clean(review.CleanOptions{}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(e.repo.Store.ArchivePath())
	code, v := e.get("/w/" + id + "/api/archive")
	cleans := v["cleans"].([]any)
	if code != 200 || len(cleans) != 1 {
		t.Fatalf("archive: %d %v", code, v)
	}
	g := cleans[0].(map[string]any)
	threads, chat := g["threads"].([]any), g["chat"].([]any)
	th := threads[0].(map[string]any)
	if len(threads) != 1 || th["id"] != c["id"] || th["status"] != "resolved" || th["archived_at"] != g["archived_at"] ||
		th["current_line"] != 6.0 || th["current_start"] != 6.0 || th["outdated"] != false {
		t.Fatalf("threads: %v", threads)
	}
	ref := chat[0].(map[string]any)["ref"].(map[string]any)
	if len(chat) != 2 || ref["current_line"] != 2.0 || chat[1].(map[string]any)["body"] != "It returns 1." {
		t.Fatalf("chat: %v", chat)
	}
	if _, kind := chat[0].(map[string]any)["kind"]; kind {
		t.Fatalf("a grouped chat message needs no kind: %v", chat[0])
	}
	// Nothing changes it: a POST is not found, and the GET left the file as it was.
	if code, _ := e.post("/api/archive", `{}`); code != 404 {
		t.Fatalf("POST /api/archive: %d", code)
	}
	if after, _ := os.ReadFile(e.repo.Store.ArchivePath()); string(after) != string(before) {
		t.Fatal("the archive changed")
	}

	// A malformed archive is an error the page can show, and the server goes on serving: one with
	// a member of the wrong type, missing or null, or a selector without what its type needs.
	for _, bad := range []string{`[{"kind": "chat", "id": 5}]`, `[{}]`, `[{"kind": "chat", "archived_at": "a"}]`,
		strings.Replace(string(before), `"before": [`, `"before": null, "x": [`, 1),
		strings.Replace(string(before), `"line_text"`, `"x"`, 1),
	} {
		if bad == string(before) {
			t.Fatal("the archive has no lines selector to break")
		}
		os.WriteFile(e.repo.Store.ArchivePath(), []byte(bad), 0o666)
		if code, v := e.get("/api/archive"); code != 400 || !strings.Contains(v["error"].(string), "archive.json") {
			t.Fatalf("malformed archive %s: %d %v", bad, code, v)
		}
	}
	if code, _ := e.get("/api/comments"); code != 200 {
		t.Fatalf("comments after a malformed archive: %d", code)
	}
}

// An HTML page bigger than the source viewer shows (here 5 MB of images inline) has a hash in
// /api/file, though no text, and takes comments on its elements and text, which /api/anchors
// places in it, with the same hash, in the working tree and at a commit; /api/version tells its
// changes by the hash too. Bigger than the preview serves, it has neither, as any file too big.
func TestCommentsOnABigPage(t *testing.T) {
	e := start(t)
	fx := &testutil.Repo{T: t, Dir: e.repo.Root()}
	img := "data:image/png;base64," + strings.Repeat("iVBORw0KGgoAAAANSUhEUgAAAAEAAAAB", (5<<20)/32)
	src := "<!doctype html>\n<html>\n<body>\n<p>Before the image.</p>\n<img src=\"" + img + "\">\n<p>After the image.</p>\n</body>\n</html>\n"
	fx.Write("big.html", src)
	fx.Git("add", "big.html")
	fx.Git("commit", "-qm", "big page")
	head := fx.Git("rev-parse", "HEAD")
	hash := fx.Git("hash-object", "big.html")
	for _, rev := range []string{"worktree", head} {
		code, el := e.post("/api/comments", `{"body": "after?", "target": {"path": "big.html", "rev": "`+rev+`"}, `+
			`"selector": {"type": "html-element", "css": "body > p:nth-of-type(2)", "tag": "p", "text": "After the image.", "picked": true}}`)
		if code != 200 || el["selector"].(map[string]any)["css"] != "body > p:nth-of-type(2)" {
			t.Fatalf("%s: element: %d %v", rev, code, el)
		}
		code, quote := e.post("/api/comments", `{"body": "before?", "target": {"path": "big.html", "rev": "`+rev+`"}, `+
			`"selector": {"type": "text-quote", "exact": "Before", "prefix": "", "suffix": " the image.", "rendered": true}}`)
		if code != 200 || quote["selector"].(map[string]any)["exact"] != "Before" {
			t.Fatalf("%s: quote: %d %v", rev, code, quote)
		}
		query := "path=big.html"
		if rev != "worktree" {
			query += "&rev=" + rev
		}
		_, f := e.get("/api/file?" + query)
		if f["too_large"] != true || f["text"] != nil || f["hash"] != hash || f["editable"] != false {
			t.Fatalf("%s: file: %v", rev, f)
		}
		_, a := e.get("/api/anchors?" + query)
		if a["hash"] != hash {
			t.Fatalf("%s: anchors hash %v", rev, a["hash"])
		}
		at := map[string]map[string]any{}
		for _, x := range a["comments"].([]any) {
			at[x.(map[string]any)["id"].(string)] = x.(map[string]any)
		}
		if x := at[el["id"].(string)]; x["outdated"] != false || x["current_line"] != 6.0 || x["element"].(map[string]any)["css"] != "body > p:nth-of-type(2)" {
			t.Fatalf("%s: element at %v", rev, x)
		}
		if x := at[quote["id"].(string)]; x["outdated"] != false || x["current_line"] != 4.0 || x["text"].(map[string]any)["exact"] != "Before" {
			t.Fatalf("%s: quote at %v", rev, x)
		}
	}
	if _, v := e.get("/api/version?path=big.html"); v["file"] != hash {
		t.Fatalf("version %v", v["file"])
	}

	fx.Write("big.html", src+strings.Repeat("\n", review.MaxRawSize+1-len(src)))
	_, f := e.get("/api/file?path=big.html")
	if f["too_large"] != true || f["text"] != nil || f["hash"] != "" {
		t.Fatalf("over MaxRawSize: %v", f)
	}
	if _, v := e.get("/api/version?path=big.html"); v["file"] != fmt.Sprintf("size:%d", review.MaxRawSize+1) {
		t.Fatalf("version %v", v["file"])
	}
	_, a := e.get("/api/anchors?path=big.html")
	if a["hash"] != "" || len(a["comments"].([]any)) != 2 {
		t.Fatalf("anchors over MaxRawSize: %.300v", a)
	}
	for _, x := range a["comments"].([]any) {
		if x := x.(map[string]any); x["outdated"] != true || x["element"] != nil || x["text"] != nil {
			t.Fatalf("over MaxRawSize: %v", x)
		}
	}
}
