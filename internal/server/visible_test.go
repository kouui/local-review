package server

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/kouui/local-review/internal/anchor"
	"github.com/kouui/local-review/internal/review"
)

// The rule of which paths are shown (workspace/visible.go) over HTTP: files git ignores are
// listed, read and written only with ignored=1 (the Snapshot view's "show ignored files"), and
// what is in .git or looks like a secret never is, with it or without, by its name or through a
// symlink.

// withIgnored is the standard fixture plus ignored files and folders, secret-looking files
// (ignored, untracked, tracked) and links to both.
func withIgnored(t *testing.T) *env {
	t.Helper()
	e := start(t)
	root := e.repo.Root()
	write := func(p, text string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o755)
		if err := os.WriteFile(filepath.Join(root, p), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		if out, err := gitIn(root, args...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write("config/prod.pem", "-----BEGIN PRIVATE KEY-----\ntracked\n")
	git("add", "config/prod.pem")
	git("commit", "-qm", "a tracked key")
	write(".gitignore", "*.log\nnode_modules/\nbuild/\n.env\n")
	write("debug.log", "ignored\n")
	write("src/trace.log", "ignored too\n")
	write("node_modules/top.js", "top\n")
	write("node_modules/pkg/index.js", "pkg\n")
	write("build/out.html", "<p>built</p>\n")
	write(".env", "SECRET=1\n")
	write(".env.example", "SECRET=\n")
	write("certs/server.key", "key\n")
	write("certs/readme.txt", "certs\n")
	for name, target := range map[string]string{"alias.txt": ".env", "log-link": "debug.log", "nm-link": "node_modules", "certs-link": "certs"} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	return e
}

func gitIn(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-c", "core.quotePath=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func strs(v any) []string {
	out := []string{}
	list, _ := v.([]any)
	for _, x := range list {
		out = append(out, x.(string))
	}
	return out
}

func TestTreeListsIgnoredFilesOnlyWhenAsked(t *testing.T) {
	e := withIgnored(t)
	lsFiles, err := gitIn(e.repo.Root(), "ls-files", "-co", "--exclude-standard")
	if err != nil {
		t.Fatal(err)
	}
	// Off: as before, the files git lists (tracked and untracked, not ignored), without the
	// secret-looking ones and the links to what isn't shown (.env, an ignored file or folder).
	var want, wantOn []string
	for _, p := range strings.Split(strings.TrimSpace(lsFiles), "\n") {
		switch p {
		case "certs/server.key", "config/prod.pem", "alias.txt":
		case "log-link", "nm-link":
			wantOn = append(wantOn, p)
		default:
			want = append(want, p)
			wantOn = append(wantOn, p)
		}
	}
	sort.Strings(want)
	sort.Strings(wantOn)
	code, tree := e.get("/api/tree")
	if code != 200 || !reflect.DeepEqual(strs(tree["files"]), want) {
		t.Fatalf("off: %d %v; want %v", code, tree["files"], want)
	}
	if _, ok := tree["ignored"]; ok {
		t.Fatalf("off lists ignored files: %v", tree)
	}
	if _, ok := tree["ignored_dirs"]; ok {
		t.Fatalf("off lists ignored folders: %v", tree)
	}
	// On: the same files and the links to ignored ones, plus ignored files one by one and
	// ignored folders once, without what is in them; never .env, nor a link to it.
	code, on := e.get("/api/tree?ignored=1")
	if code != 200 || !reflect.DeepEqual(strs(on["files"]), wantOn) {
		t.Fatalf("on: %d %v", code, on["files"])
	}
	if got := strs(on["ignored"]); !reflect.DeepEqual(got, []string{"debug.log", "src/trace.log"}) {
		t.Fatalf("ignored files: %v", got)
	}
	if got := strs(on["ignored_dirs"]); !reflect.DeepEqual(got, []string{"build", "node_modules"}) {
		t.Fatalf("ignored folders: %v", got)
	}
	if on["version"] == tree["version"] {
		t.Fatal("the version doesn't change with ignored files listed")
	}
	// A commit's files leave out the secret-looking ones too.
	if _, head := e.get("/api/tree?rev=HEAD"); !reflect.DeepEqual(strs(head["files"]), []string{"Foo.kt"}) {
		t.Fatalf("HEAD: %v", head["files"])
	}
}

func TestListDirReadsOneFolderUpToALimit(t *testing.T) {
	e := withIgnored(t)
	code, d := e.get("/api/dir?path=node_modules&ignored=1")
	if code != 200 || !reflect.DeepEqual(strs(d["files"]), []string{"node_modules/top.js"}) ||
		!reflect.DeepEqual(strs(d["dirs"]), []string{"node_modules/pkg"}) || d["truncated"] != false {
		t.Fatalf("node_modules: %d %v", code, d)
	}
	if _, d := e.get("/api/dir?path=node_modules/pkg&ignored=1"); !reflect.DeepEqual(strs(d["files"]), []string{"node_modules/pkg/index.js"}) {
		t.Fatalf("node_modules/pkg: %v", d)
	}
	// Without ignored files shown, an ignored folder isn't listed; a folder's secret-looking
	// entries never are, nor is .git.
	if code, v := e.get("/api/dir?path=node_modules"); code != 403 || v["reason"] != "ignored" {
		t.Fatalf("off: %d %v", code, v)
	}
	for _, q := range []string{"", "&ignored=1"} {
		if _, d := e.get("/api/dir?path=certs" + q); !reflect.DeepEqual(strs(d["files"]), []string{"certs/readme.txt"}) {
			t.Fatalf("certs%s: %v", q, d)
		}
		if code, v := e.get("/api/dir?path=.git" + q); code != 403 || v["reason"] != "git" {
			t.Fatalf(".git%s: %d %v", q, code, v)
		}
		if code, v := e.get("/api/dir?path=../" + q); code == 200 {
			t.Fatalf("../%s: %d %v", q, code, v)
		}
	}
	// A big folder: only so many entries are read, and the answer says there are more.
	many := filepath.Join(e.repo.Root(), "node_modules", "many")
	os.MkdirAll(many, 0o755)
	for i := range review.MaxDirEntries + 5 {
		os.WriteFile(filepath.Join(many, fmt.Sprintf("f%05d.js", i)), nil, 0o644)
	}
	code, d = e.get("/api/dir?path=node_modules/many&ignored=1")
	if code != 200 || d["truncated"] != true || len(strs(d["files"])) != review.MaxDirEntries {
		t.Fatalf("a big folder: %d truncated=%v %d files", code, d["truncated"], len(strs(d["files"])))
	}
	// The tree doesn't read ignored folders at all.
	if _, on := e.get("/api/tree?ignored=1"); strings.Contains(fmt.Sprint(on), "many/") || strings.Contains(fmt.Sprint(on), "top.js") {
		t.Fatalf("the tree lists what is in an ignored folder: %v", on)
	}
}

func TestIgnoredFilesAreReadOnlyWhenShown(t *testing.T) {
	e := withIgnored(t)
	for _, p := range []string{"debug.log", "node_modules/top.js", "log-link"} {
		if code, v := e.get("/api/file?path=" + p); code != 403 || v["reason"] != "ignored" {
			t.Errorf("%s off: %d %v", p, code, v)
		}
		if code, v := e.get("/api/anchors?path=" + p); code != 403 {
			t.Errorf("anchors %s off: %d %v", p, code, v)
		}
		code, f := e.get("/api/file?path=" + p + "&ignored=1")
		if code != 200 || f["text"] == nil || f["editable"] != true {
			t.Errorf("%s on: %d %v", p, code, f)
		}
		if code, _ := e.get("/api/anchors?path=" + p + "&ignored=1"); code != 200 {
			t.Errorf("anchors %s on: %d", p, code)
		}
	}
	// A folder reached through a link goes by where the link leads.
	if code, v := e.get("/api/file?path=nm-link/top.js"); code != 403 || v["reason"] != "ignored" {
		t.Errorf("nm-link/top.js off: %d %v", code, v)
	}
	if code, _ := e.get("/api/file?path=nm-link/top.js&ignored=1"); code != 200 {
		t.Errorf("nm-link/top.js on: %d", code)
	}
	if code, f := e.get("/api/file?path=certs-link/readme.txt"); code != 200 || f["text"] != "certs\n" {
		t.Errorf("certs-link/readme.txt: %d %v", code, f)
	}
	if code, v := e.get("/api/file?path=certs-link/server.key&ignored=1"); code != 403 || v["reason"] != "secret" {
		t.Errorf("certs-link/server.key: %d %v", code, v)
	}
	if code, v := e.post("/api/fs/create", `{"path": "certs-link/new.txt", "text": "new\n"}`); code != 200 {
		t.Errorf("create through certs-link: %d %v", code, v)
	}
	if code, v := e.post("/api/fs/create", `{"path": "nm-link/new.js", "text": "new\n"}`); code != 403 || v["reason"] != "ignored" {
		t.Errorf("create through nm-link off: %d %v", code, v)
	}
	// The poll sees an ignored file only when it is shown.
	if _, v := e.get("/api/version?path=debug.log"); v["file"] != "" {
		t.Fatalf("version off: %v", v)
	}
	if _, v := e.get("/api/version?path=debug.log&ignored=1"); v["file"] == "" {
		t.Fatalf("version on: %v", v)
	}
	// A comment on an ignored file, once it is shown.
	code, c := e.post("/api/comments", `{"body": "why?", "target": {"path": "debug.log", "rev": "worktree"}, "selector": {"type": "lines", "line": 1}}`)
	if code != 200 || c["id"] == nil {
		t.Fatalf("comment on an ignored file: %d %v", code, c)
	}
}

func TestSecretFilesAreNeverReadOrListed(t *testing.T) {
	e := withIgnored(t)
	for _, q := range []string{"", "&ignored=1"} {
		for _, p := range []string{".env", "alias.txt", "certs/server.key", "config/prod.pem", "CONFIG/../config/prod.pem", ".ENV"} {
			if code, v := e.get("/api/file?path=" + p + q); code == 200 || strings.Contains(fmt.Sprint(v), "SECRET") || strings.Contains(fmt.Sprint(v), "PRIVATE") {
				t.Errorf("file %s%s: %d %v", p, q, code, v)
			}
			if code, _ := e.get("/api/anchors?path=" + p + q); code == 200 {
				t.Errorf("anchors %s%s: %d", p, q, code)
			}
		}
		if code, v := e.get("/api/file?path=config/prod.pem&rev=HEAD" + q); code != 403 || v["reason"] != "secret" {
			t.Errorf("a tracked key at HEAD%s: %d %v", q, code, v)
		}
		if code, v := e.get("/api/file?path=.git/config" + q); code != 403 || v["reason"] != "git" {
			t.Errorf(".git/config%s: %d %v", q, code, v)
		}
		if _, v := e.get("/api/version?path=.env" + q); v["file"] != "" {
			t.Errorf("version .env%s: %v", q, v)
		}
		if _, tree := e.get("/api/tree?rev=" + q); strings.Contains(fmt.Sprint(tree), ".env ") || strings.Contains(fmt.Sprint(tree), "server.key") ||
			strings.Contains(fmt.Sprint(tree), "prod.pem") {
			t.Errorf("tree%s lists a secret: %v", q, tree)
		}
	}
	// A template is not a secret.
	if code, f := e.get("/api/file?path=.env.example"); code != 200 || f["text"] != "SECRET=\n" {
		t.Fatalf(".env.example: %d %v", code, f)
	}
	// No comment on one either.
	for _, p := range []string{".env", "config/prod.pem"} {
		if code, v := e.post("/api/comments", `{"body": "x", "target": {"path": "`+p+`"}, "selector": {"type": "lines", "line": 1}}`); code != 403 {
			t.Errorf("comment on %s: %d %v", p, code, v)
		}
	}
}

// A tracked file reached through a folder that became a symlink is listed by where it leads: not
// through a link to a secret-looking folder, and through one to an ignored folder only with
// ignored files shown, as it can be read only then.
func TestFilesBeyondFolderLinksAreListedByWhereTheyLead(t *testing.T) {
	e := withIgnored(t)
	root := e.repo.Root()
	for p, text := range map[string]string{"public/config.txt": "public\n", "lib/index.js": "lib\n"} {
		os.MkdirAll(filepath.Join(root, filepath.Dir(p)), 0o755)
		os.WriteFile(filepath.Join(root, p), []byte(text), 0o644)
	}
	for _, args := range [][]string{{"add", "public", "lib"}, {"commit", "-qm", "two folders"}} {
		if out, err := gitIn(root, args...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	os.RemoveAll(filepath.Join(root, "public"))
	os.RemoveAll(filepath.Join(root, "lib"))
	os.Remove(filepath.Join(root, ".env"))
	os.MkdirAll(filepath.Join(root, ".env"), 0o755)
	os.WriteFile(filepath.Join(root, ".env", "config.txt"), []byte("SECRET=1\n"), 0o644)
	os.WriteFile(filepath.Join(root, "node_modules", "pkg", "index.js"), []byte("pkg\n"), 0o644)
	if err := os.Symlink(".env", filepath.Join(root, "public")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink("node_modules/pkg", filepath.Join(root, "lib")); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]bool{"": false, "&ignored=1": true} {
		_, tree := e.get("/api/tree?rev=" + q)
		files := strs(tree["files"])
		if listed := fmt.Sprint(files); strings.Contains(listed, "public") {
			t.Errorf("tree%s lists a file through a link to .env: %v", q, files)
		}
		if listed := strings.Contains(fmt.Sprint(files), "lib/index.js"); listed != want {
			t.Errorf("tree%s lists lib/index.js (through a link to an ignored folder): %v; want %v", q, listed, want)
		}
		if code, _ := e.get("/api/file?path=public/config.txt" + q); code == 200 {
			t.Errorf("public/config.txt%s is read", q)
		}
		if code, _ := e.get("/api/file?path=lib/index.js" + q); (code == 200) != want {
			t.Errorf("lib/index.js%s: %d", q, code)
		}
	}
}

func TestWritesGoByTheSameRule(t *testing.T) {
	e := withIgnored(t)
	root := e.repo.Root()
	e.get("/api/comments") // the state's lock file is made by the first read
	before := disk(t, root)
	refused := func(what, reason string) func(int, map[string]any) {
		return func(code int, v map[string]any) {
			t.Helper()
			if code != 403 || v["reason"] != reason {
				t.Errorf("%s: %d %v; want 403 %s", what, code, v, reason)
			}
		}
	}
	for _, on := range []bool{false, true} {
		ig := fmt.Sprintf(`, "ignored": %v`, on)
		for _, p := range []string{".env", "x/id_rsa", "a.pem", "certs/server.key", ".env.local", "keys.p12/x"} {
			refused("create "+p, "secret")(e.post("/api/fs/create", `{"path": "`+p+`"`+ig+`}`))
			refused("mkdir "+p, "secret")(e.post("/api/fs/mkdir", `{"path": "`+p+`"`+ig+`}`))
			refused("rename to "+p, "secret")(e.post("/api/fs/rename", `{"from": "Foo.kt", "to": "`+p+`"`+ig+`}`))
			refused("copy to "+p, "secret")(e.post("/api/fs/copy", `{"from": "Foo.kt", "to": "`+p+`"`+ig+`}`))
		}
		for _, p := range []string{".env", "certs/server.key", "config/prod.pem"} {
			refused("rename "+p, "secret")(e.post("/api/fs/rename", `{"from": "`+p+`", "to": "moved"`+ig+`}`))
			refused("copy "+p, "secret")(e.post("/api/fs/copy", `{"from": "`+p+`", "to": "copied"`+ig+`}`))
			refused("delete "+p, "secret")(e.post("/api/fs/delete", `{"path": "`+p+`"`+ig+`}`))
		}
		for _, p := range []string{".env", "alias.txt", "config/prod.pem"} {
			code, _, _ := e.do("PUT", "/api/file", `{"path": "`+p+`", "text": "pwned"`+ig+`}`, map[string]string{"X-Local-Review": "1", "If-Match": "*"})
			if code != 403 {
				t.Errorf("save %s (ignored %v): %d", p, on, code)
			}
		}
		refused("create in .git", "git")(e.post("/api/fs/create", `{"path": ".git/x"`+ig+`}`))
	}
	// Ignored files: refused while they aren't shown.
	refused("save debug.log", "ignored")(e.do2("PUT", `{"path": "debug.log", "text": "x"}`))
	refused("save through log-link", "ignored")(e.do2("PUT", `{"path": "log-link", "text": "x"}`))
	refused("create new.log", "ignored")(e.post("/api/fs/create", `{"path": "new.log"}`))
	refused("rename to x.log", "ignored")(e.post("/api/fs/rename", `{"from": "Foo.kt", "to": "x.log"}`))
	refused("delete node_modules/top.js", "ignored")(e.post("/api/fs/delete", `{"path": "node_modules/top.js"}`))
	refused("create in node_modules", "ignored")(e.post("/api/fs/create", `{"path": "node_modules/x.js"}`))
	if diff := diskChanges(before, disk(t, root)); len(diff) > 0 {
		t.Fatalf("refused operations changed the disk: %v", diff)
	}

	// Shown, they are written like any file.
	if code, v := e.do2("PUT", `{"path": "debug.log", "text": "edited\n", "ignored": true}`); code != 200 || v["text"] != "edited\n" {
		t.Fatalf("save debug.log: %d %v", code, v)
	}
	for _, op := range []struct{ path, body string }{
		{"create", `{"path": "node_modules/new.js", "text": "new\n", "ignored": true}`},
		{"rename", `{"from": "node_modules/top.js", "to": "node_modules/pkg/top.js", "ignored": true}`},
		{"copy", `{"from": "certs", "to": "certs2", "ignored": true}`},
	} {
		if code, v := e.post("/api/fs/"+op.path, op.body); code != 200 {
			t.Fatalf("%s: %d %v", op.path, code, v)
		}
	}
	code, item := e.post("/api/fs/delete", `{"path": "node_modules/new.js", "ignored": true}`)
	if code != 200 {
		t.Fatalf("delete: %d %v", code, item)
	}
	// Restoring an ignored file asks for ignored files too.
	refused("restore off", "ignored")(e.post("/api/fs/restore", js(map[string]any{"id": item["id"]})))
	if code, v := e.post("/api/fs/restore", js(map[string]any{"id": item["id"], "ignored": true})); code != 200 {
		t.Fatalf("restore: %d %v", code, v)
	}
	after := disk(t, root)
	for p, want := range map[string]string{"debug.log": "edited\n", "node_modules/new.js": "new\n", "node_modules/pkg/top.js": "top\n",
		"certs2/readme.txt": "certs\n"} {
		if after[p] != want {
			t.Errorf("%s: %q", p, after[p])
		}
	}
	// A folder is copied without its secret-looking files.
	if _, ok := after["certs2/server.key"]; ok {
		t.Fatal("a folder's copy has its key")
	}
}

// TestFolderCopiesGoByTheRuleInside copies folders whose entries, not the folders themselves,
// are ignored where they are or where their copies go, or have a link to an ignored file: an
// ignored file's copy may not be ignored, so while ignored files aren't shown each copy is
// refused and leaves nothing; shown, each is copied whole.
func TestFolderCopiesGoByTheRuleInside(t *testing.T) {
	e := withIgnored(t)
	root := e.repo.Root()
	for p, text := range map[string]string{
		".gitignore":       "*.log\nnode_modules/\nbuild/\n.env\n/docs/private.txt\n/dist/*.out\n",
		"docs/readme.md":   "docs\n",
		"docs/private.txt": "private\n",
		"kit/a.txt":        "a\n",
		"kit/b.out":        "b\n",
		"links/note.txt":   "note\n",
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o755)
		if err := os.WriteFile(filepath.Join(root, p), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../debug.log", filepath.Join(root, "links", "log")); err != nil {
		t.Fatal(err)
	}
	e.get("/api/comments") // the state's lock file is made by the first read
	before := disk(t, root)
	copies := map[string]string{"docs": "public", "kit": "dist", "links": "links2"}
	for from, to := range copies {
		if code, v := e.post("/api/fs/copy", `{"from": "`+from+`", "to": "`+to+`"}`); code != 403 || v["reason"] != "ignored" {
			t.Errorf("copy %s to %s: %d %v; want 403 ignored", from, to, code, v)
		}
	}
	if diff := diskChanges(before, disk(t, root)); len(diff) > 0 {
		t.Fatalf("refused copies changed the disk: %v", diff)
	}
	// A folder with nothing ignored in it is copied as before, without its secret-looking files.
	if code, v := e.post("/api/fs/copy", `{"from": "certs", "to": "certs3"}`); code != 200 {
		t.Fatalf("copy certs: %d %v", code, v)
	}
	for from, to := range copies {
		if code, v := e.post("/api/fs/copy", `{"from": "`+from+`", "to": "`+to+`", "ignored": true}`); code != 200 {
			t.Errorf("copy %s to %s with ignored files shown: %d %v", from, to, code, v)
		}
	}
	after := disk(t, root)
	for p, want := range map[string]string{"public/private.txt": "private\n", "dist/b.out": "b\n", "links2/note.txt": "note\n", "certs3/readme.txt": "certs\n"} {
		if after[p] != want {
			t.Errorf("%s: %q; want %q", p, after[p], want)
		}
	}
}

// TestFolderMovesGoByTheRuleInside moves folders (and a link) whose entries, not the folders
// themselves, are ignored where they are or where they go, or have a link that leads to an
// ignored file from where it is or from where it goes: a moved ignored file may not be ignored
// any more, so while ignored files aren't shown each move is refused and changes nothing;
// shown, each is moved, and so are the comments on what is in a folder moved.
func TestFolderMovesGoByTheRuleInside(t *testing.T) {
	e := withIgnored(t)
	root := e.repo.Root()
	for p, text := range map[string]string{
		".gitignore":       "*.log\nnode_modules/\nbuild/\n.env\n/docs/private.txt\n/dist/*.out\n",
		"docs/readme.md":   "docs\n",
		"docs/private.txt": "private\n",
		"kit/a.txt":        "a\n",
		"kit/b.out":        "b\n",
		"links/note.txt":   "note\n",
		"far/note.txt":     "far\n",
		"nest/n.txt":       "n\n",
		"plain/p.txt":      "p\n",
		"plain/server.key": "key\n",
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o755)
		if err := os.WriteFile(filepath.Join(root, p), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// links/log leads to debug.log; far/log leads out of the root, and to debug.log once far is
	// in nest.
	for name, target := range map[string]string{"links/log": "../debug.log", "far/log": "../../debug.log"} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"docs/readme.md", "plain/p.txt"} {
		if code, c := e.post("/api/comments", `{"target": {"path": "`+p+`"}, "selector": {"type": "lines", "line": 1}, "body": "on `+p+`"}`); code != 200 {
			t.Fatalf("comment on %s: %d %v", p, code, c)
		}
	}
	before := disk(t, root)
	moves := map[string]string{"docs": "public", "kit": "dist", "links": "links2", "far": "nest/far", "log-link": "log-link2"}
	for from, to := range moves {
		if code, v := e.post("/api/fs/rename", `{"from": "`+from+`", "to": "`+to+`"}`); code != 403 || v["reason"] != "ignored" {
			t.Errorf("move %s to %s: %d %v; want 403 ignored", from, to, code, v)
		}
	}
	if diff := diskChanges(before, disk(t, root)); len(diff) > 0 {
		t.Fatalf("refused moves changed the disk: %v", diff)
	}
	// A folder with nothing ignored in it is moved as before, its secret-looking files and the
	// comments on it with it.
	if code, v := e.post("/api/fs/rename", `{"from": "plain", "to": "nest/plain"}`); code != 200 {
		t.Fatalf("move plain: %d %v", code, v)
	}
	for from, to := range moves {
		if code, v := e.post("/api/fs/rename", `{"from": "`+from+`", "to": "`+to+`", "ignored": true}`); code != 200 {
			t.Errorf("move %s to %s with ignored files shown: %d %v", from, to, code, v)
		}
	}
	after := disk(t, root)
	for p, want := range map[string]string{"public/private.txt": "private\n", "dist/b.out": "b\n", "links2/log": "-> ../debug.log",
		"nest/far/log": "-> ../../debug.log", "log-link2": "-> debug.log", "nest/plain/p.txt": "p\n", "nest/plain/server.key": "key\n"} {
		if after[p] != want {
			t.Errorf("%s: %q; want %q", p, after[p], want)
		}
	}
	_, payload := e.get("/api/comments?ignored=1")
	var paths []string
	for _, c := range payload["comments"].([]any) {
		paths = append(paths, c.(map[string]any)["target"].(map[string]any)["path"].(string))
	}
	sort.Strings(paths)
	if !reflect.DeepEqual(paths, []string{"nest/plain/p.txt", "public/readme.md"}) {
		t.Errorf("comments after the moves: %v", paths)
	}
}

func TestDiffShowsNoIgnoredFilesAndNoSecretLines(t *testing.T) {
	e := withIgnored(t)
	os.WriteFile(filepath.Join(e.repo.Root(), "config/prod.pem"), []byte("-----BEGIN PRIVATE KEY-----\nchanged\n"), 0o644)
	for _, mode := range []string{"working", "branch"} {
		code, view := e.get("/api/diff?mode=" + mode)
		if code != 200 {
			t.Fatalf("%s: %d %v", mode, code, view)
		}
		var paths []string
		for _, f := range view["files"].([]any) {
			f := f.(map[string]any)
			paths = append(paths, f["path"].(string))
			if f["path"] == "config/prod.pem" && (f["secret"] != true || len(f["hunks"].([]any)) != 0) {
				t.Errorf("%s: the key's lines are shown: %v", mode, f)
			}
		}
		for _, p := range []string{"debug.log", "node_modules/top.js", ".env", "src/trace.log"} {
			for _, q := range paths {
				if q == p {
					t.Errorf("%s lists %s", mode, p)
				}
			}
		}
		if strings.Contains(fmt.Sprint(view), "PRIVATE") || strings.Contains(fmt.Sprint(view), "changed") {
			t.Errorf("%s shows a secret's text", mode)
		}
		if !strings.Contains(strings.Join(paths, " "), "config/prod.pem") {
			t.Errorf("%s doesn't list the changed key at all: %v", mode, paths)
		}
	}
}

// do2 sends a save with If-Match: *.
func (e *env) do2(method, body string) (int, map[string]any) {
	e.t.Helper()
	code, b, _ := e.do(method, "/api/file", body, map[string]string{"X-Local-Review": "1", "If-Match": "*"})
	var v map[string]any
	json.Unmarshal([]byte(b), &v)
	return code, v
}

// A comment or chat reference made on a file before it counted as secret-looking keeps the text
// it was made on in the state (a line and its context, a quote), but the page and the agent's
// list are shown where it was and none of that text: in the comments, the chat and the archive.
func TestCommentsOnSecretFilesShowNoneOfTheirText(t *testing.T) {
	e := withIgnored(t)
	for _, body := range []string{
		`{"file": "Foo.kt", "side": "new", "line": 6, "body": "a line"}`,
		`{"file": "Foo.kt", "side": "new", "line": 6, "start_line": 4, "body": "a range"}`,
		`{"body": "a quote", "target": {"path": "Foo.kt"}, "selector": {"type": "file"}}`,
	} {
		if code, v := e.post("/api/comments", body); code != 200 {
			t.Fatalf("%s: %d %v", body, code, v)
		}
	}
	e.post("/api/submit", `{}`)
	e.post("/api/chat", `{"body": "And this?", "ref": {"file": "Foo.kt", "side": "new", "line": 2}}`)
	secret := []string{"PRIVATE"}
	old := "old"
	err := e.repo.Store.Update(func(st *review.State) error {
		locs := []*review.Location{&st.Chat[0].Ref.Value.Location}
		for _, c := range st.Comments {
			locs = append(locs, &c.Location)
		}
		for _, l := range locs {
			l.Target.Path = "config/prod.pem"
			if a := l.Selector.Anchor; a != nil {
				a.LineText, a.Before, a.After = "PRIVATE line", secret, secret
				if a.RangeText != nil {
					a.RangeText = []string{"PRIVATE 4", "PRIVATE 5", "PRIVATE line"}
				}
			}
		}
		st.Comments[1].Target.Side = &old
		st.Comments[2].Selector = &anchor.Selector{Type: anchor.TypeTextQuote,
			Quote: &anchor.Quote{Exact: "PRIVATE quote", Prefix: "PRIVATE", Suffix: "PRIVATE", Position: 30}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := e.do("GET", "/api/comments", "", nil)
	if strings.Contains(body, "PRIVATE") {
		t.Fatalf("comments show a secret's text: %s", body)
	}
	_, v := e.get("/api/comments")
	sel := v["comments"].([]any)[1].(map[string]any)["selector"].(map[string]any)
	if sel["line"] != 6.0 || sel["span"] != 3.0 || v["comments"].([]any)[2].(map[string]any)["selector"].(map[string]any)["position"] != 30.0 {
		t.Fatalf("where the comments are is lost: %v", v["comments"])
	}
	var out strings.Builder
	if err := e.repo.List(&out, review.ListOptions{All: true}); err != nil {
		t.Fatal(err)
	}
	if err := e.repo.ShowChat(&out, review.ChatOptions{All: true}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "PRIVATE") || strings.Contains(out.String(), "```") || !strings.Contains(out.String(), "config/prod.pem") {
		t.Fatalf("list and chat show a secret's text, or an empty excerpt of it:\n%s", out.String())
	}
	if raw, _ := os.ReadFile(e.repo.Store.StatePath()); !strings.Contains(string(raw), "PRIVATE line") {
		t.Fatal("the state lost what the comments were made on")
	}

	for _, c := range v["comments"].([]any) {
		e.post("/api/comments/"+c.(map[string]any)["id"].(string)+"/status", `{"status": "resolved"}`)
	}
	if _, err := e.repo.PostAgentChat("It is a key.", "agent", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.repo.Clean(review.CleanOptions{}); err != nil {
		t.Fatal(err)
	}
	_, body, _ = e.do("GET", "/api/archive", "", nil)
	if strings.Contains(body, "PRIVATE") || !strings.Contains(body, "config/prod.pem") {
		t.Fatalf("the archive shows a secret's text: %s", body)
	}
	out.Reset()
	if err := e.repo.ListArchived(&out, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "PRIVATE") || !strings.Contains(out.String(), "config/prod.pem") {
		t.Fatalf("list --archived shows a secret's text:\n%s", out.String())
	}
}
