// Package server is the review UI's HTTP server. It only answers on loopback names, and POSTs
// must carry X-Local-Review: 1, which forces a CORS preflight so other websites (and pages in the
// HTML preview, on an origin of their own) can't post to it: it answers no preflight and sends no
// CORS headers.
package server

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/kouui/local-review/internal/hub"
	"github.com/kouui/local-review/internal/review"
	"github.com/kouui/local-review/internal/textutil"
	"github.com/kouui/local-review/internal/workspace"
)

// Server serves the hub's worktrees and the UI: index.html at /w/<id>/ and the files it loads at
// /assets/*, the same for every worktree.
type Server struct {
	Hub    *hub.Hub
	Assets fs.FS
	// Preview and PreviewNoJS are the origins of the HTML preview's servers (see package
	// preview), for pages with their scripts and without; "" without them. PreviewIgnored is the
	// rev under which they serve the working tree with the files git ignores (preview.IgnoredRev):
	// only the UI is told it.
	Preview, PreviewNoJS, PreviewIgnored string
}

// New returns a server for h, serving the UI from assets.
func New(h *hub.Hub, assets fs.FS) *Server { return &Server{Hub: h, Assets: assets} }

var (
	worktreePath = regexp.MustCompile(`^/w/([^/]+)(/.*)?$`)
	commentPath  = regexp.MustCompile(`^/api/comments/([\p{L}\p{N}_-]+)/(edit|delete|reply|status)$`)
)

func (s *Server) send(w http.ResponseWriter, code int, body []byte, ctype string) {
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Content-Length", strconv.Itoa(len(body)))
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	w.Write(body)
}

func (s *Server) json(w http.ResponseWriter, v any, code int) {
	body, err := textutil.JSON(v)
	if err != nil {
		code, body = http.StatusInternalServerError, []byte(`{"error": "cannot encode response"}`)
	}
	s.send(w, code, body, "application/json")
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	body := map[string]string{"error": err.Error()}
	if reason := refusal(err); reason != "" {
		code, body["reason"] = http.StatusForbidden, reason
	}
	s.json(w, body, code)
}

// refusal says why a path is refused by the rule of which paths are shown (see
// workspace/visible.go), for the page to say so in its own words: "git" (in .git), "secret"
// (secret-looking) or "ignored" (git ignores it, and ignored files aren't shown); "" for any
// other error.
func refusal(err error) string {
	switch {
	case errors.Is(err, workspace.ErrGitDir):
		return "git"
	case errors.Is(err, workspace.ErrSecret):
		return "secret"
	case errors.Is(err, workspace.ErrHidden):
		return "ignored"
	}
	return ""
}

func forbidden(s *Server, w http.ResponseWriter) {
	s.send(w, http.StatusForbidden, []byte("forbidden"), "text/plain")
}

// hostOK guards against DNS rebinding: only requests addressed to loopback names are answered.
func hostOK(r *http.Request) bool {
	host := r.Host
	if i := strings.LastIndex(host, ":"); i >= 0 {
		host = host[:i]
	}
	return host == "127.0.0.1" || host == "localhost"
}

// resolve picks the worktree a request is for and the route within it.
func (s *Server) resolve(w http.ResponseWriter, p string) (*hub.App, string, bool) {
	var app *hub.App
	rest := p
	if m := worktreePath.FindStringSubmatch(p); m != nil {
		app = s.Hub.Get(m[1])
		rest = m[2]
		if rest == "" {
			rest = "/"
		}
	} else {
		_, app = s.Hub.First()
	}
	if app == nil {
		s.json(w, map[string]string{"error": "no such worktree"}, http.StatusNotFound)
		return nil, "", false
	}
	return app, rest, true
}

// query is Python's parse_qs: blank values are dropped and the first value of each key wins.
func query(raw string) map[string]string {
	q := map[string]string{}
	vals, _ := url.ParseQuery(raw)
	for k, vs := range vals {
		for _, v := range vs {
			if v != "" {
				q[k] = v
				break
			}
		}
	}
	return q
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.get(w, r)
	case http.MethodPost:
		s.post(w, r)
	case http.MethodPut:
		s.put(w, r)
	default:
		s.send(w, http.StatusNotImplemented, []byte("unsupported method"), "text/plain")
	}
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	if !hostOK(r) {
		forbidden(s, w)
		return
	}
	p := r.URL.Path
	if p == "/api/worktrees" {
		s.json(w, s.Hub.Listing(), http.StatusOK)
		return
	}
	if p == "/" {
		first, _ := s.Hub.First()
		if first == "" {
			s.json(w, map[string]string{"error": "no worktrees attached"}, http.StatusNotFound)
			return
		}
		w.Header().Set("Location", "/w/"+first+"/")
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusFound)
		return
	}
	if strings.HasPrefix(p, "/assets/") {
		s.asset(w, strings.TrimPrefix(p, "/assets/"))
		return
	}
	app, p, ok := s.resolve(w, p)
	if !ok {
		return
	}
	q := query(r.URL.RawQuery)
	// ignored=1 is the Snapshot view's "show ignored files" (see review.Repo.ShowIgnored).
	repo := app.Repo.ShowIgnored(q["ignored"] == "1")
	var v any
	var err error
	switch {
	case p == "/":
		body, err := fs.ReadFile(s.Assets, "index.html")
		if err != nil {
			s.fail(w, err)
			return
		}
		s.send(w, http.StatusOK, body, "text/html; charset=utf-8")
		return
	case p == "/api/meta":
		v, err = meta(app, s)
	case p == "/api/diff":
		v, err = diff(app, q)
	case p == "/api/commits":
		base := q["base"]
		if base == "" {
			base = app.Base
		}
		var commits []review.Commit
		if commits, err = app.Repo.CommitsOnBranch(base); err == nil {
			v = map[string]any{"commits": commits}
		}
	case p == "/api/comments":
		v, err = comments(app)
	case p == "/api/archive":
		v, err = archive(app)
	case p == "/api/tree":
		v, err = repo.SnapshotTree(q["rev"])
	case p == "/api/dir":
		if q["path"] == "" {
			err = errors.New("path is required")
		} else {
			v, err = repo.ListDir(q["path"])
		}
	case p == "/api/file":
		if q["path"] == "" {
			err = errors.New("path is required")
		} else {
			v, err = repo.SnapshotFile(q["path"], q["rev"])
		}
	case p == "/api/download":
		s.download(w, repo, q)
		return
	case p == "/api/anchors":
		if q["path"] == "" {
			err = errors.New("path is required")
		} else {
			v, err = repo.Anchors(q["path"], q["rev"])
		}
	case p == "/api/revs":
		v, err = app.Repo.RecentRevs()
	case p == "/api/version":
		v, err = version(repo, q)
	case p == "/api/fs/trash":
		var items []review.TrashItem
		if items, err = app.Repo.Trash(); err == nil {
			v = map[string]any{"items": items}
		}
	default:
		s.json(w, map[string]string{"error": "not found"}, http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.json(w, v, http.StatusOK)
}

// download answers /api/download?path=&rev=&ignored= (as /api/file takes them; no path is the
// top of the tree) with a file of the Snapshot view's tree as it is, or a folder as a zip of what
// the tree lists in it (see review.Download), as an attachment. What can't be downloaded is
// refused with a JSON error before anything is sent; a zip that fails part way (over
// review.MaxZipSize, say) is cut off, so the browser sees the download fail rather than keep
// half a zip.
func (s *Server) download(w http.ResponseWriter, repo *review.Repo, q map[string]string) {
	d, err := repo.Download(q["path"], q["rev"])
	if err != nil {
		s.fail(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Disposition", attachment(d.Name))
	h.Set("X-Content-Type-Options", "nosniff")
	if !d.Folder {
		s.send(w, http.StatusOK, d.Data, "application/octet-stream")
		return
	}
	h.Set("Content-Type", "application/zip")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if err := repo.WriteZip(d, w); err != nil {
		panic(http.ErrAbortHandler)
	}
}

// attachment is a Content-Disposition for saving a file under name (RFC 6266): an ASCII
// stand-in for old clients, and the name itself in UTF-8 (RFC 5987).
func attachment(name string) string {
	var ascii, enc strings.Builder
	for _, r := range name {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' {
			ascii.WriteByte('_')
		} else {
			ascii.WriteRune(r)
		}
	}
	for _, b := range []byte(name) {
		if 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || '0' <= b && b <= '9' || strings.IndexByte("!#$&+-.^_`|~", b) >= 0 {
			enc.WriteByte(b)
		} else {
			fmt.Fprintf(&enc, "%%%02X", b)
		}
	}
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, ascii.String(), enc.String())
}

// asset serves one of the built UI's files. Only names listed in assets/ are served, so a path
// can't reach anything else.
func (s *Server) asset(w http.ResponseWriter, name string) {
	entries, _ := fs.ReadDir(s.Assets, "assets")
	for _, e := range entries {
		if e.Name() != name || e.IsDir() {
			continue
		}
		body, err := fs.ReadFile(s.Assets, "assets/"+name)
		if err != nil {
			break
		}
		ctype := map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
			".svg": "image/svg+xml", ".woff2": "font/woff2", ".txt": "text/plain; charset=utf-8"}[path.Ext(name)]
		if ctype == "" {
			ctype = "application/octet-stream"
		}
		s.send(w, http.StatusOK, body, ctype)
		return
	}
	s.json(w, map[string]string{"error": "not found"}, http.StatusNotFound)
}

type metaResponse struct {
	Root      string         `json:"root"`
	Name      string         `json:"name"`
	Branch    string         `json:"branch"`
	Base      string         `json:"base"`
	Mode      string         `json:"mode"`
	HasReview bool           `json:"has_review"`
	Stack     []review.Phase `json:"stack"`
	Preview   string         `json:"preview"`
	NoJS      string         `json:"preview_nojs"`
	// The preview's rev for the working tree with ignored files shown.
	PreviewIgnored string `json:"preview_ignored"`
}

func meta(app *hub.App, s *Server) (any, error) {
	st, err := app.Repo.Store.Load()
	if err != nil {
		return nil, err
	}
	root := app.Repo.Root()
	m := metaResponse{Root: root, Name: path.Base(root), Branch: app.Repo.Git.Branch(), Base: app.Base,
		Mode: app.Mode, HasReview: len(st.Reviews) > 0, Preview: s.Preview, NoJS: s.PreviewNoJS, PreviewIgnored: s.PreviewIgnored}
	if app.Stack != nil {
		m.Stack = app.Stack.Phases
	}
	return m, nil
}

func diff(app *hub.App, q map[string]string) (any, error) {
	context := 3
	if c, ok := q["context"]; ok {
		n, err := review.ParseIntString(c)
		if err != nil {
			return nil, err
		}
		context = max(0, min(n, 100000))
	}
	var paths []string
	for _, k := range []string{"old_path", "path"} {
		if q[k] != "" {
			paths = append(paths, q[k])
		}
	}
	o := review.DiffOptions{Mode: q["mode"], Base: q["base"], Branch: q["branch"], Rev: q["rev"],
		Stack: app.Stack, Context: context, IgnoreWS: q["ws"] == "1", Paths: paths}
	if _, ok := q["mode"]; !ok {
		o.Mode = app.Mode
	}
	if o.Base == "" {
		o.Base = app.Base
	}
	if len(paths) > 0 && q["old_rev"] != "" && q["new_tree"] != "" {
		o.Trees = &[2]string{q["old_rev"], q["new_tree"]}
		o.NewRev = q["new_rev"]
	}
	return app.Repo.ComputeDiff(o)
}

// version is what the page polls once a second: the state's version, and when asked, what the
// working tree's file list (tree=1) and one of its files (path) are now, so the Snapshot view can
// tell they changed on disk.
func version(repo *review.Repo, q map[string]string) (any, error) {
	out := map[string]any{"v": repo.Store.Version(), "watching": repo.Store.Watching()}
	if q["tree"] == "1" {
		t, err := repo.SnapshotTree("")
		if err != nil {
			return nil, err
		}
		out["tree"] = t.Version
	}
	if p, ok := q["path"]; ok {
		out["file"] = repo.FileVersion(p)
	}
	return out, nil
}

type commentsResponse struct {
	V           int64                 `json:"v"`
	Comments    []*review.Comment     `json:"comments"`
	Reviews     []review.ReviewRecord `json:"reviews"`
	Chat        []*review.ChatMessage `json:"chat"`
	ChatWorking *string               `json:"chat_working"`
	Watching    bool                  `json:"watching"`
}

func comments(app *hub.App) (any, error) {
	repo := app.Repo
	var out commentsResponse
	err := repo.Store.Read(func(st *review.State) error {
		out = commentsResponse{V: repo.Store.Version(), Comments: repo.AnnotateComments(st.Comments), Reviews: st.Reviews,
			Chat: repo.AnnotateChat(st.Chat), ChatWorking: st.ChatWorking, Watching: repo.Store.Watching()}
		return nil
	})
	return out, err
}

// archiveResponse is archive.json for the UI's archived view: what each clean archived, oldest
// first (see review.ReadArchive). Read-only: nothing in the API changes the archive.
type archiveResponse struct {
	Cleans []*review.ArchivedClean `json:"cleans"`
}

func archive(app *hub.App) (any, error) {
	a, err := app.Repo.ReadArchive()
	if err != nil {
		return nil, err
	}
	return archiveResponse{Cleans: a.Cleans}, nil
}

func (s *Server) post(w http.ResponseWriter, r *http.Request) {
	if !hostOK(r) || r.Header.Get("X-Local-Review") != "1" {
		forbidden(s, w)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		s.fail(w, err)
		return
	}
	data, err := review.DecodeData(raw)
	if err != nil {
		s.fail(w, err)
		return
	}
	p := r.URL.Path
	switch p {
	case "/api/attach":
		s.attach(w, data)
		return
	case "/api/detach":
		root, _ := data["root"].(string)
		if root == "" {
			s.fail(w, errors.New("root is required"))
			return
		}
		removed := s.Hub.Remove(root)
		if err := s.Hub.Save(); err != nil {
			s.fail(w, err)
			return
		}
		s.json(w, map[string]bool{"removed": removed}, http.StatusOK)
		return
	}
	app, p, ok := s.resolve(w, p)
	if !ok {
		return
	}
	repo := app.Repo
	var v any
	switch m := commentPath.FindStringSubmatch(p); {
	case p == "/api/comments":
		v, err = repo.AddComment(data)
	case p == "/api/chat":
		v, err = repo.AddChat(data)
	case p == "/api/submit":
		var summary string
		if summary, err = data.Str("summary"); err == nil {
			v, err = repo.Submit(summary)
		}
	case m != nil:
		v, err = repo.UpdateComment(m[1], m[2], data)
	case strings.HasPrefix(p, "/api/fs/"):
		s.fileOp(w, repo.ShowIgnored(review.Truthy(data["ignored"])), strings.TrimPrefix(p, "/api/fs/"), data)
		return
	default:
		s.json(w, map[string]string{"error": "not found"}, http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.json(w, v, http.StatusOK)
}

func (s *Server) attach(w http.ResponseWriter, data review.Data) {
	root, _ := data["root"].(string)
	if root == "" {
		s.fail(w, errors.New("root is required"))
		return
	}
	spec := hub.Spec{Root: root}
	for key, dst := range map[string]**string{"base": &spec.Base, "mode": &spec.Mode, "stack": &spec.Stack} {
		switch x := data[key].(type) {
		case nil:
		case string:
			*dst = &x
		default:
			s.fail(w, fmt.Errorf("%s must be a string", key))
			return
		}
	}
	repo, err := review.Open(root)
	if err != nil {
		s.fail(w, err)
		return
	}
	app, err := hub.MakeApp(repo, spec)
	if err != nil {
		s.fail(w, err)
		return
	}
	id := s.Hub.Add(app)
	if err := s.Hub.Save(); err != nil {
		s.fail(w, err)
		return
	}
	s.json(w, map[string]string{"id": id, "url": "/w/" + id + "/"}, http.StatusOK)
}

// fileOp is one of the Snapshot view's file operations on the working tree:
//
//	create  {path, text?}        a new file (with the folders on the way)
//	mkdir   {path}               a new folder (likewise)
//	rename  {from, to}           rename or move a file or folder; its comments go along
//	copy    {from, to, rename?}  copy one (a folder with what is in it); with rename, a taken
//	                             name gets " (copy)" instead of failing
//	delete  {path}               move one to the trash; restore {id} puts it back
//
// Each takes ignored: true to work on files git ignores (the Snapshot view's "show ignored
// files"). Each answers {path} (the trash item for delete and restore). Refused paths are 400 or
// 403 (with a reason, see refusal), a taken name 409 and a missing entry 404.
func (s *Server) fileOp(w http.ResponseWriter, repo *review.Repo, op string, data review.Data) {
	str := func(key string) string {
		v, _ := data[key].(string)
		return v
	}
	for _, key := range []string{"path", "from", "to", "text", "id"} {
		if _, err := data.Str(key); err != nil {
			s.fsFail(w, err)
			return
		}
	}
	var v any
	var p string
	var err error
	switch op {
	case "create":
		p, err = repo.CreateFile(str("path"), str("text"))
	case "mkdir":
		p, err = repo.Mkdir(str("path"))
	case "rename":
		p, err = repo.Rename(str("from"), str("to"))
	case "copy":
		p, err = repo.Copy(str("from"), str("to"), review.Truthy(data["rename"]))
	case "delete":
		v, err = repo.Delete(str("path"))
	case "restore":
		v, err = repo.Restore(str("id"))
	default:
		s.json(w, map[string]string{"error": "not found"}, http.StatusNotFound)
		return
	}
	if err != nil {
		s.fsFail(w, err)
		return
	}
	if v == nil {
		v = map[string]string{"path": p}
	}
	s.json(w, v, http.StatusOK)
}

// fsFail answers a failed file operation with a status that says why.
func (s *Server) fsFail(w http.ResponseWriter, err error) {
	var conflict *review.ConflictError
	code := http.StatusBadRequest
	body := map[string]string{"error": err.Error()}
	switch {
	case errors.As(err, &conflict):
		code, body["hash"] = http.StatusConflict, conflict.Hash
	case refusal(err) != "":
		code, body["reason"] = http.StatusForbidden, refusal(err)
	case errors.Is(err, workspace.ErrOutside), errors.Is(err, review.ErrNotEditable):
		code = http.StatusForbidden
	case errors.Is(err, fs.ErrExist):
		code = http.StatusConflict
	case errors.Is(err, fs.ErrNotExist):
		code = http.StatusNotFound
	}
	s.json(w, body, code)
}

// put saves a file from the editor: {path, text, ignored?}, with If-Match: the hash the file had
// when it was opened (FileContent.hash), or * to overwrite whatever is there; ignored: true for a
// file git ignores (see fileOp). A file changed since is a
// 409 with its hash now; the answer is the file as saved. Like POSTs, it needs X-Local-Review: 1.
func (s *Server) put(w http.ResponseWriter, r *http.Request) {
	if !hostOK(r) || r.Header.Get("X-Local-Review") != "1" {
		forbidden(s, w)
		return
	}
	app, p, ok := s.resolve(w, r.URL.Path)
	if !ok {
		return
	}
	if p != "/api/file" {
		s.json(w, map[string]string{"error": "not found"}, http.StatusNotFound)
		return
	}
	// Room for the largest text the editor saves, every character of it escaped in JSON (\u0000).
	raw, err := io.ReadAll(io.LimitReader(r.Body, 6*review.MaxFileSize+4096))
	if err != nil {
		s.fail(w, err)
		return
	}
	data, err := review.DecodeData(raw)
	if err != nil {
		s.fail(w, err)
		return
	}
	path, ok1 := data["path"].(string)
	text, ok2 := data["text"].(string)
	if !ok1 || !ok2 {
		s.fail(w, errors.New("path and text must be strings"))
		return
	}
	fc, err := app.Repo.ShowIgnored(review.Truthy(data["ignored"])).SaveFile(path, strings.Trim(strings.TrimPrefix(r.Header.Get("If-Match"), "W/"), `"`), text)
	if err != nil {
		s.fsFail(w, err)
		return
	}
	s.json(w, fc, http.StatusOK)
}
