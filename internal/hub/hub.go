// Package hub is the set of worktrees one server serves, each reached under /w/<id>/, and the
// client side other local-review commands use to talk to a running server.
package hub

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	"github.com/kouui/local-review/internal/review"
	"github.com/kouui/local-review/internal/textutil"
)

// DefaultPort is where the server listens unless told otherwise.
const DefaultPort = 7400

// Spec is what serve (or an attach request) was given for a worktree; the hub file remembers it
// so a restarted server serves the same worktrees again. Nil means "not given".
type Spec struct {
	Root  string  `json:"root"`
	Base  *string `json:"base"`
	Mode  *string `json:"mode"`
	Stack *string `json:"stack"`
}

// App is one served worktree with its resolved defaults.
type App struct {
	Repo  *review.Repo
	Base  string
	Mode  string
	Stack *review.Stack
	Spec  *Spec // nil for apps that shouldn't be remembered
}

func val(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// MakeApp resolves serve's defaults for a worktree: the base, the stack, and the view to open.
func MakeApp(repo *review.Repo, spec Spec) (*App, error) {
	spec.Root = repo.Root()
	base := val(spec.Base)
	if base == "" {
		base = repo.Git.DefaultBase()
	}
	if repo.Git.Rev(base) == "" {
		return nil, fmt.Errorf("unknown base ref: %s", base)
	}
	stack, err := repo.LoadStack(val(spec.Stack))
	if err != nil {
		return nil, err
	}
	mode := val(spec.Mode)
	if spec.Mode == nil {
		// A stack that includes the checked-out branch is almost certainly what's under review.
		mode = "branch"
		if stack != nil {
			cur := repo.Git.Branch()
			for _, p := range stack.Phases {
				if p.Branch == cur {
					mode = "stack"
					break
				}
			}
		}
	}
	if mode == "stack" && stack == nil {
		return nil, errors.New("stack view needs a stack.conf at the repo root (or --stack FILE)")
	}
	return &App{Repo: repo, Base: base, Mode: mode, Stack: stack, Spec: &spec}, nil
}

// File is where the hub remembers attached worktrees: $LOCAL_REVIEW_HOME/worktrees.json, or
// ~/.local-review/worktrees.json.
func File() string {
	home := os.Getenv("LOCAL_REVIEW_HOME")
	if home == "" {
		h, _ := os.UserHomeDir()
		home = filepath.Join(h, ".local-review")
	}
	return filepath.Join(home, "worktrees.json")
}

// Hub is the worktrees one server serves, in the order they were attached. A request without
// a /w/<id>/ prefix goes to the first one.
type Hub struct {
	mu   sync.Mutex
	ids  []string
	apps map[string]*App
	// saveMu serializes Save, so a save that read an older set of worktrees can't finish after a
	// newer one and overwrite it.
	saveMu sync.Mutex
}

// New returns an empty hub.
func New() *Hub { return &Hub{apps: map[string]*App{}} }

var unsafeID = regexp.MustCompile(`[^\p{L}\p{N}_.-]`)

// Add attaches a worktree (attaching it again replaces it, e.g. with another base) and returns
// its id.
func (h *Hub) Add(app *App) string {
	root := app.Repo.Root()
	id := unsafeID.ReplaceAllString(filepath.Base(root), "-")
	if id == "" {
		id = "repo"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if old, ok := h.apps[id]; ok && old.Repo.Root() != root {
		sum := sha1.Sum([]byte(root))
		id += "-" + hex.EncodeToString(sum[:])[:4]
	}
	if _, ok := h.apps[id]; !ok {
		h.ids = append(h.ids, id)
	}
	h.apps[id] = app
	return id
}

// Remove detaches every app serving root; it reports whether there was one.
func (h *Hub) Remove(root string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	removed := false
	ids := h.ids[:0:0]
	for _, id := range h.ids {
		if h.apps[id].Repo.Root() == root {
			delete(h.apps, id)
			removed = true
			continue
		}
		ids = append(ids, id)
	}
	h.ids = ids
	return removed
}

// Get returns the app with this id.
func (h *Hub) Get(id string) *App {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.apps[id]
}

// First returns the first attached app and its id, or nil.
func (h *Hub) First() (string, *App) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.ids) == 0 {
		return "", nil
	}
	return h.ids[0], h.apps[h.ids[0]]
}

// Len is how many worktrees are attached.
func (h *Hub) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.ids)
}

// Entry describes one attached worktree, as /api/worktrees lists it.
type Entry struct {
	ID     string `json:"id"`
	URL    string `json:"url"`
	Root   string `json:"root"`
	Name   string `json:"name"`
	Branch string `json:"branch"`
	Base   string `json:"base"`
	Mode   string `json:"mode"`
}

// Listing lists the attached worktrees.
func (h *Hub) Listing() []Entry {
	h.mu.Lock()
	ids := append([]string{}, h.ids...)
	apps := make([]*App, len(ids))
	for i, id := range ids {
		apps[i] = h.apps[id]
	}
	h.mu.Unlock()
	out := []Entry{}
	for i, app := range apps {
		root := app.Repo.Root()
		out = append(out, Entry{ID: ids[i], URL: "/w/" + ids[i] + "/", Root: root, Name: filepath.Base(root),
			Branch: app.Repo.Git.Branch(), Base: app.Base, Mode: app.Mode})
	}
	return out
}

// Save writes the attached worktrees' specs to the hub file. Saves are serialized and the file
// is replaced atomically, so concurrent attaches and detaches always leave the latest set, and a
// crash mid-write never leaves a half-written file behind.
func (h *Hub) Save() error {
	h.saveMu.Lock()
	defer h.saveMu.Unlock()
	h.mu.Lock()
	specs := []Spec{}
	for _, id := range h.ids {
		if s := h.apps[id].Spec; s != nil {
			specs = append(specs, *s)
		}
	}
	h.mu.Unlock()
	dir := filepath.Dir(File())
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return err
	}
	data, err := textutil.JSONIndent(specs, " ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "worktrees-*.json.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// CreateTemp makes the file 0600; keep the permissions the hub file has always had.
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), File())
}

// Load attaches the worktrees in the hub file, skipping any that no longer resolve (the
// worktree is gone, or its base or stack no longer does).
func (h *Hub) Load() {
	data, err := os.ReadFile(File())
	if err != nil {
		return
	}
	var specs []Spec
	if json.Unmarshal(data, &specs) != nil {
		return
	}
	for _, spec := range specs {
		if spec.Root == "" {
			continue
		}
		repo, err := review.Open(spec.Root)
		if err != nil {
			continue
		}
		if app, err := MakeApp(repo, spec); err == nil {
			h.Add(app)
		}
	}
}
