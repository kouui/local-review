// Package preview serves the files of the attached worktrees for the HTML preview, on a listener
// of its own. A page under review (and its own scripts) runs on that origin, never on the UI's, so
// it can't use the review API: the preview has no API at all, only raw files, and the main server
// sends no CORS headers. HTML pages get the annotation script, which talks to the UI with
// postMessage, checking origins both ways.
//
// URLs are /<worktree id>/<rev>/<js|nojs>/<path>: rev is "worktree" or a full commit sha, and
// nojs forbids the page's own scripts with a CSP that lets only the annotation script run, and
// forbids any script in the other files it serves.
//
// What is served goes by the rule of which paths the Snapshot view shows (see
// workspace/visible.go): never anything in .git or secret-looking, and files git ignores only
// under rev "worktree+<key>" (IgnoredRev), which the UI uses while "show ignored files" is on.
// The key is made when the server starts and only the UI is told it, so a page in the preview
// can't reach ignored files unless the reviewer has shown them (and then only while this server
// runs).
//
// Pages with their scripts and pages without them are on different origins: each mode has a
// Server and a listener of its own, which serves only its mode. A page without scripts could
// otherwise load one with them (in a frame, or a popup that keeps an opener) on its own origin,
// where that page's scripts could reach into it. Across origins they can't: the other mode's
// paths are not served on this origin at all (relative URLs, redirects and all), a frame from
// the other origin is refused by frame-ancestors (every ancestor must be the UI or the same
// origin), and anything else from it is cross-origin. Frames with no URL of their own
// (about:blank, srcdoc) take the page's origin and CSP, so no script; data: frames are opaque
// origins, and not allowed by the page's CSP besides. Paths
// in a page that are relative to it stay under the same worktree, revision and mode.
package preview

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/kouui/local-review/internal/hub"
	"github.com/kouui/local-review/internal/review"
	xhtml "golang.org/x/net/html"
)

// Server serves the hub's worktrees for the preview.
type Server struct {
	Hub *hub.Hub
	// Mode is the one mode served: "js" or "nojs".
	Mode string
	// Script is the annotation script (web/dist/assets/annotate.js), put into every HTML page.
	Script []byte
	// Origins are the UI's: the only pages that may frame a preview and talk to its script.
	Origins []string
	// IgnoredKey is the key of IgnoredRev; "" serves no ignored files at all.
	IgnoredKey string
}

// NewKey makes a key for IgnoredRev.
func NewKey() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// IgnoredRev is the rev of the working tree with the files git ignores served too.
func IgnoredRev(key string) string { return review.Worktree + "+" + key }

var fullSHA = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// hostOK guards against DNS rebinding, as the main server does.
func hostOK(r *http.Request) bool {
	host := r.Host
	if i := strings.LastIndex(host, ":"); i >= 0 {
		host = host[:i]
	}
	return host == "127.0.0.1" || host == "localhost"
}

func notFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNotFound)
	w.Write([]byte("not found"))
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !hostOK(r) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 4)
	if len(parts) < 4 {
		notFound(w)
		return
	}
	id, rev, mode, rel := parts[0], parts[1], parts[2], parts[3]
	ignored := s.IgnoredKey != "" && rev == IgnoredRev(s.IgnoredKey)
	if ignored {
		rev = review.Worktree
	}
	app := s.Hub.Get(id)
	if app == nil || mode != s.Mode || (mode != "js" && mode != "nojs") || (rev != review.Worktree && !fullSHA.MatchString(rev)) {
		notFound(w)
		return
	}
	if rel == "" || strings.HasSuffix(rel, "/") {
		rel += "index.html"
	}
	data, err := app.Repo.ShowIgnored(ignored).RawFile(rel, rev)
	if err != nil {
		notFound(w)
		return
	}
	ctype := contentType(rel, data)
	h := w.Header()
	csp := "frame-ancestors 'self' " + strings.Join(s.Origins, " ")
	scripts := "'none'"
	if strings.HasPrefix(ctype, "text/html") {
		nonce := newNonce()
		data = s.inject(data, nonce)
		scripts = fmt.Sprintf("'nonce-%s'", nonce)
	}
	// Without the page's scripts, no script runs but the annotation script: not in the page, and
	// not in any other document opened from this mode either (an SVG, an XML file with a
	// stylesheet), which would be on the same origin as the page.
	if mode == "nojs" {
		csp += "; script-src " + scripts + "; object-src 'none'"
	}
	h.Set("Content-Type", ctype)
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		w.Write(data)
	}
}

// webTypes are the types of the files pages load (and of the images the Snapshot view shows), the
// same on every system; other files get the system's type for their extension, or a sniffed one.
var webTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8", ".json": "application/json",
	".map": "application/json", ".txt": "text/plain; charset=utf-8", ".xml": "text/xml; charset=utf-8",
	".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".avif": "image/avif", ".ico": "image/x-icon", ".bmp": "image/bmp", ".woff": "font/woff", ".woff2": "font/woff2",
	".ttf": "font/ttf", ".otf": "font/otf", ".wasm": "application/wasm", ".mp4": "video/mp4", ".webm": "video/webm",
	".mp3": "audio/mpeg", ".ogg": "audio/ogg", ".wav": "audio/wav", ".pdf": "application/pdf",
}

func contentType(name string, data []byte) string {
	ext := strings.ToLower(path.Ext(name))
	if t := webTypes[ext]; t != "" {
		return t
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return http.DetectContentType(data)
}

func newNonce() string {
	var b [18]byte
	rand.Read(b[:])
	return base64.StdEncoding.EncodeToString(b[:])
}

// inject puts the annotation script at the start of the page's head, so it runs before the
// page's own scripts. The script removes its own tag, so the page's elements are where the
// source has them.
func (s *Server) inject(page []byte, nonce string) []byte {
	if len(s.Script) == 0 {
		return page
	}
	origins, _ := json.Marshal(s.Origins)
	code := bytes.ReplaceAll(s.Script, []byte("</script"), []byte(`<\/script`))
	tag := fmt.Sprintf(`<script nonce="%s" data-local-review-origins="%s">%s</script>`, nonce, html.EscapeString(string(origins)), code)
	at := headStart(page)
	out := make([]byte, 0, len(page)+len(tag))
	out = append(out, page[:at]...)
	out = append(out, tag...)
	return append(out, page[at:]...)
}

// headStart is where a script goes into a page: right after <head>, or where the parser will
// start the head (after the doctype and <html>). Putting it before the doctype would switch the
// page to quirks mode.
func headStart(page []byte) int {
	pos := 0
	if bytes.HasPrefix(page, []byte("\xef\xbb\xbf")) {
		pos = 3 // a byte order mark stays first
	}
	z := xhtml.NewTokenizer(bytes.NewReader(page[pos:]))
	off := pos
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			return pos
		}
		off += len(z.Raw())
		switch tt {
		case xhtml.DoctypeToken, xhtml.CommentToken:
			pos = off
		case xhtml.TextToken:
			if len(bytes.TrimSpace(z.Raw())) > 0 {
				return pos
			}
		case xhtml.StartTagToken:
			switch name, _ := z.TagName(); string(name) {
			case "html":
				pos = off
			case "head":
				return off
			default:
				return pos
			}
		default:
			return pos
		}
	}
}
