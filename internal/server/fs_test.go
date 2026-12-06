package server

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/kouui/local-review/internal/testutil"
)

// disk is every entry under dir (the worktree, .git included, and the folder outside it): its
// path and its content, link target or "/" for a folder.
func disk(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(p)
			out[rel] = "-> " + target
		case d.IsDir():
			out[rel] = "/"
		default:
			data, _ := os.ReadFile(p)
			out[rel] = string(data)
		}
		return nil
	})
	return out
}

func diskChanges(before, after map[string]string) []string {
	var diff []string
	for k, v := range before {
		if w, ok := after[k]; !ok || w != v {
			diff = append(diff, k)
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			diff = append(diff, k)
		}
	}
	sort.Strings(diff)
	return diff
}

func js(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// put saves a file the way the editor does.
func (e *env) put(path, text, ifMatch string) (int, map[string]any) {
	e.t.Helper()
	h := map[string]string{"X-Local-Review": "1"}
	if ifMatch != "" {
		h["If-Match"] = ifMatch
	}
	code, b, _ := e.do("PUT", "/api/file", js(map[string]string{"path": path, "text": text}), h)
	var v map[string]any
	json.Unmarshal([]byte(b), &v)
	return code, v
}

// Paths that leave the worktree (climbing out, absolute, through a symlink that leads out),
// reach into .git, or carry a NUL byte are refused by every file operation with 400 or 403, and
// nothing on disk changes.
func TestFileOperationsRefuseUnsafePaths(t *testing.T) {
	e := start(t)
	root := e.repo.Root()
	base := filepath.Dir(root)
	outside := filepath.Join(base, "outside")
	os.MkdirAll(outside, 0o755)
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("SECRET\n"), 0o644)
	for name, target := range map[string]string{"out": outside, "key": filepath.Join(outside, "secret.txt"), "gitlink": ".git"} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	// One trashed file, so restore has an item to aim elsewhere.
	if code, v := e.post("/api/fs/delete", `{"path": "New File.md"}`); code != 200 {
		t.Fatalf("delete: %d %v", code, v)
	}
	e.get("/api/comments") // the state's lock file is made by the first read, not by what is refused below
	before := disk(t, base)

	bad := []string{"../x", "../outside/secret.txt", "/etc/passwd", filepath.Join(outside, "x"), "out/x", "out/secret.txt",
		".git/config", ".git/hooks/x", "sub/.git/x", ".GIT/config", "gitlink/config", "a\x00b", "Foo.kt\x00.txt"}
	refused := func(what string) func(int, map[string]any) {
		return func(code int, v map[string]any) {
			t.Helper()
			if code != 400 && code != 403 {
				t.Errorf("%s: %d %v; want 400 or 403", what, code, v)
			} else if v["error"] == nil {
				t.Errorf("%s: %d with no error", what, code)
			}
		}
	}
	for _, p := range bad {
		refused("create " + js(p))(e.post("/api/fs/create", js(map[string]string{"path": p, "text": "pwned"})))
		refused("mkdir " + js(p))(e.post("/api/fs/mkdir", js(map[string]string{"path": p})))
		refused("rename to " + js(p))(e.post("/api/fs/rename", js(map[string]string{"from": "Foo.kt", "to": p})))
		refused("copy to " + js(p))(e.post("/api/fs/copy", js(map[string]string{"from": "Foo.kt", "to": p})))
		refused("save " + js(p))(e.put(p, "pwned", "*"))
		if !strings.HasSuffix(p, "/x") && p != "../x" {
			refused("rename " + js(p))(e.post("/api/fs/rename", js(map[string]string{"from": p, "to": "moved"})))
			refused("copy " + js(p))(e.post("/api/fs/copy", js(map[string]string{"from": p, "to": "copied"})))
			refused("delete " + js(p))(e.post("/api/fs/delete", js(map[string]string{"path": p})))
		}
	}
	// Writing through a link that leads out, and copying one, are refused too.
	refused("save through a link")(e.put("key", "pwned", "*"))
	refused("copy a link that leads out")(e.post("/api/fs/copy", `{"from": "key", "to": "key2"}`))
	for _, id := range []string{"../../../outside", "..", "x/../../y", "a\x00b"} {
		refused("restore " + js(id))(e.post("/api/fs/restore", js(map[string]string{"id": id})))
	}
	if diff := diskChanges(before, disk(t, base)); len(diff) > 0 {
		t.Errorf("refused operations changed the disk: %v", diff)
	}
	// Absolute paths, .. and links that lead out are 403; malformed ones (NUL) 400.
	if code, _ := e.post("/api/fs/create", `{"path": "../x"}`); code != 403 {
		t.Errorf("../x: %d; want 403", code)
	}
	if code, _ := e.post("/api/fs/create", `{"path": ".git/config"}`); code != 403 {
		t.Errorf(".git/config: %d; want 403", code)
	}
	if code, _ := e.post("/api/fs/create", `{"path": "out/x"}`); code != 403 {
		t.Errorf("out/x: %d; want 403", code)
	}
	if code, _ := e.post("/api/fs/create", `{"path": "a\u0000b"}`); code != 400 {
		t.Errorf("NUL: %d; want 400", code)
	}
	// The link itself can go: deleting it doesn't follow it.
	if code, v := e.post("/api/fs/delete", `{"path": "out"}`); code != 200 {
		t.Fatalf("deleting the link: %d %v", code, v)
	}
	if data, err := os.ReadFile(filepath.Join(outside, "secret.txt")); err != nil || string(data) != "SECRET\n" {
		t.Fatal("deleting a link touched what it leads to")
	}
}

func TestFileOperationsOverHTTP(t *testing.T) {
	e := start(t)
	root := e.repo.Root()
	read := func(p string) string {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		return string(data)
	}
	ok := func(what string) func(int, map[string]any) map[string]any {
		return func(code int, v map[string]any) map[string]any {
			t.Helper()
			if code != 200 {
				t.Fatalf("%s: %d %v", what, code, v)
			}
			return v
		}
	}
	status := func(what string, want, code int, v map[string]any) {
		t.Helper()
		if code != want {
			t.Errorf("%s: %d %v; want %d", what, code, v, want)
		}
	}
	// No X-Local-Review header, no file operation.
	if code, body, _ := e.do("POST", "/api/fs/create", `{"path": "x.txt"}`, nil); code != 403 || body != "forbidden" {
		t.Fatalf("create without the header: %d %s", code, body)
	}
	if code, _, _ := e.do("PUT", "/api/file", `{"path": "Foo.kt", "text": "x"}`, map[string]string{"If-Match": "*"}); code != 403 {
		t.Fatalf("save without the header: %d", code)
	}

	code, v := e.post("/api/fs/create", `{"path": "notes/todo.txt", "text": "one\n"}`)
	if ok("create")(code, v)["path"] != "notes/todo.txt" || read("notes/todo.txt") != "one\n" {
		t.Fatalf("create: %v", v)
	}
	code, v = e.post("/api/fs/create", `{"path": "notes/todo.txt", "text": "two\n"}`)
	status("create over a file", 409, code, v)
	ok("mkdir")(e.post("/api/fs/mkdir", `{"path": "notes/empty"}`))
	code, v = e.post("/api/fs/mkdir", `{"path": "notes/empty"}`)
	status("mkdir again", 409, code, v)
	_, tree := e.get("/api/tree")
	if js(tree["dirs"]) != `["notes/empty"]` || tree["version"] == "" {
		t.Errorf("tree: %v", tree)
	}

	ok("rename")(e.post("/api/fs/rename", `{"from": "notes/todo.txt", "to": "notes/done.txt"}`))
	code, v = e.post("/api/fs/rename", `{"from": "notes/done.txt", "to": "Foo.kt"}`)
	status("rename onto a file", 409, code, v)
	code, v = e.post("/api/fs/rename", `{"from": "nope.txt", "to": "yes.txt"}`)
	status("rename a missing file", 404, code, v)

	code, v = e.post("/api/fs/copy", `{"from": "notes", "to": "notes"}`)
	status("copy onto itself", 409, code, v)
	code, v = e.post("/api/fs/copy", `{"from": "notes", "to": "notes", "rename": true}`)
	if ok("copy a folder")(code, v)["path"] != "notes (copy)" || read("notes (copy)/done.txt") != "one\n" {
		t.Fatalf("copy: %v", v)
	}
	if fi, err := os.Stat(filepath.Join(root, "notes (copy)/empty")); err != nil || !fi.IsDir() {
		t.Fatal("the copy lacks the empty folder")
	}

	item := ok("delete")(e.post("/api/fs/delete", `{"path": "notes"}`))
	if item["path"] != "notes" || item["dir"] != true {
		t.Fatalf("trash item: %v", item)
	}
	_, trash := e.get("/api/fs/trash")
	if items := trash["items"].([]any); len(items) != 1 || items[0].(map[string]any)["id"] != item["id"] {
		t.Fatalf("trash: %v", trash)
	}
	os.MkdirAll(filepath.Join(root, "notes"), 0o755)
	code, v = e.post("/api/fs/restore", js(map[string]any{"id": item["id"]}))
	status("restore onto a taken path", 409, code, v)
	os.Remove(filepath.Join(root, "notes"))
	ok("restore")(e.post("/api/fs/restore", js(map[string]any{"id": item["id"]})))
	if read("notes/done.txt") != "one\n" {
		t.Fatal("restore didn't bring the folder back")
	}
	code, v = e.post("/api/fs/restore", js(map[string]any{"id": item["id"]}))
	status("restore twice", 404, code, v)
	code, v = e.post("/api/fs/delete", `{"path": "nope.txt"}`)
	status("delete a missing file", 404, code, v)

	// Saving: If-Match must be the hash the file was opened with; a stale one is a 409 with the
	// hash now, and the file is left alone.
	_, file := e.get("/api/file?path=Foo.kt")
	opened := file["hash"].(string)
	if file["editable"] != true {
		t.Fatalf("Foo.kt isn't editable: %v", file)
	}
	_, ver := e.get("/api/version?tree=1&path=Foo.kt")
	if ver["file"] != opened || ver["tree"] == nil || ver["v"] == nil {
		t.Fatalf("version: %v", ver)
	}
	code, v = e.put("Foo.kt", "theirs\n", "")
	status("save without If-Match", 400, code, v)
	os.WriteFile(filepath.Join(root, "Foo.kt"), []byte("changed by the agent\n"), 0o644)
	code, v = e.put("Foo.kt", "mine\n", opened)
	status("save with a stale hash", 409, code, v)
	if read("Foo.kt") != "changed by the agent\n" || v["hash"] == opened || v["hash"] == "" {
		t.Fatalf("a conflicting save: %q %v", read("Foo.kt"), v)
	}
	code, v = e.put("Foo.kt", "mine\n", `"`+v["hash"].(string)+`"`)
	if ok("save")(code, v); read("Foo.kt") != "mine\n" || v["hash"] == opened {
		t.Fatalf("save: %v", v)
	}
	code, v = e.put("Foo.kt", "overwritten\n", "*")
	if ok("overwrite")(code, v); read("Foo.kt") != "overwritten\n" {
		t.Fatal("overwrite didn't land")
	}
	code, v = e.put("missing.kt", "x", "*")
	status("save a missing file", 404, code, v)
	os.WriteFile(filepath.Join(root, "big.txt"), []byte(strings.Repeat("x\n", 1<<20+1)), 0o644)
	code, v = e.put("big.txt", "x", "*")
	status("save a too-large file", 403, code, v)
}

func TestSaveMovesCommentsOverHTTP(t *testing.T) {
	e := start(t)
	code, c := e.post("/api/comments", `{"target": {"path": "Foo.kt"}, "selector": {"type": "lines", "line": 6}, "body": "here"}`)
	if code != 200 {
		t.Fatalf("comment: %d %v", code, c)
	}
	_, file := e.get("/api/file?path=Foo.kt")
	if code, v := e.put("Foo.kt", "// 1\n// 2\n"+testutil.FooV2, file["hash"].(string)); code != 200 {
		t.Fatalf("save: %d %v", code, v)
	}
	_, payload := e.get("/api/comments")
	got := payload["comments"].([]any)[0].(map[string]any)
	if got["current_line"] != 8.0 || got["selector"].(map[string]any)["line"] != 8.0 {
		t.Fatalf("comment after the save: %v", got)
	}
}
