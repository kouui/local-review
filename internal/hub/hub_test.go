package hub

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
)

// Concurrent attaches each save the hub; whichever save finishes last must hold every worktree,
// and the file must always be valid JSON with no temp files left behind.
func TestConcurrentSavesKeepTheLatestSet(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LOCAL_REVIEW_HOME", home)
	h := New()
	const n = 50
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("w%02d", i)
			h.mu.Lock()
			h.ids = append(h.ids, id)
			h.apps[id] = &App{Spec: &Spec{Root: "/repos/" + id}}
			h.mu.Unlock()
			if err := h.Save(); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	data, err := os.ReadFile(File())
	if err != nil {
		t.Fatal(err)
	}
	var specs []Spec
	if err := json.Unmarshal(data, &specs); err != nil {
		t.Fatalf("hub file is not valid JSON: %v\n%s", err, data)
	}
	var roots []string
	for _, s := range specs {
		roots = append(roots, s.Root)
	}
	sort.Strings(roots)
	if len(roots) != n {
		t.Fatalf("hub file has %d worktrees, want %d: %v", len(roots), n, roots)
	}
	entries, _ := os.ReadDir(home)
	for _, e := range entries {
		if e.Name() != filepath.Base(File()) {
			t.Errorf("left behind %s", e.Name())
		}
	}
}
