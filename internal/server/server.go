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
)

// Server serves the hub's worktrees and the UI: index.html at /w/<id>/ and the files it loads at
// /assets/*, the same for every worktree.
type Server struct {
	Hub    *hub.Hub
	Assets fs.FS
	// Preview and PreviewNoJS are the origins of the HTML preview's servers (see package
	// preview), for pages with their scripts and without; "" without them.
	Preview, PreviewNoJS string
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
	s.json(w, map[string]string{"error": err.Error()}, http.StatusBadRequest)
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
		v, err = meta(app, s.Preview, s.PreviewNoJS)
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
	case p == "/api/tree":
		v, err = app.Repo.SnapshotTree(q["rev"])
	case p == "/api/file":
		if q["path"] == "" {
			err = errors.New("path is required")
		} else {
			v, err = app.Repo.SnapshotFile(q["path"], q["rev"])
		}
	case p == "/api/anchors":
		if q["path"] == "" {
			err = errors.New("path is required")
		} else {
			v, err = app.Repo.Anchors(q["path"], q["rev"])
		}
	case p == "/api/revs":
		v, err = app.Repo.RecentRevs()
	case p == "/api/version":
		v = map[string]any{"v": app.Repo.Store.Version(), "watching": app.Repo.Store.Watching()}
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
}

func meta(app *hub.App, preview, nojs string) (any, error) {
	st, err := app.Repo.Store.Load()
	if err != nil {
		return nil, err
	}
	root := app.Repo.Root()
	m := metaResponse{Root: root, Name: path.Base(root), Branch: app.Repo.Git.Branch(), Base: app.Base,
		Mode: app.Mode, HasReview: len(st.Reviews) > 0, Preview: preview, NoJS: nojs}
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
