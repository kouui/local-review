package review

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/kouui/local-review/internal/anchor"
)

func canonical(t *testing.T, data []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// toV1 turns a version 2 state back into version 1, to show the migration lost nothing.
func toV1(t *testing.T, st *State) []byte {
	t.Helper()
	loc := func(l Location) v1Location {
		if l.Target == nil {
			return v1Location{}
		}
		out := v1Location{File: &l.Target.Path, Side: l.Target.Side}
		if l.Selector.Type == anchor.TypeLines {
			out.Anchor = l.Selector.Anchor
		}
		if l.OldSide() && l.Pinned() {
			out.OldRev = &l.Target.Rev
		}
		return out
	}
	old := v1State{Version: 1, Reviews: st.Reviews, ChatWorking: st.ChatWorking}
	for _, c := range st.Comments {
		old.Comments = append(old.Comments, &v1Comment{ID: c.ID, Status: c.Status, ReviewID: c.ReviewID, CreatedAt: c.CreatedAt,
			Author: c.Author, Body: c.Body, Replies: c.Replies, v1Location: loc(c.Location), Head: c.Head, Branch: c.Branch,
			SubmittedAt: c.SubmittedAt, ArchivedAt: c.ArchivedAt})
	}
	for _, m := range st.Chat {
		om := &v1ChatMessage{ID: m.ID, Author: m.Author, Body: m.Body, At: m.At, Branch: m.Branch, Suggestions: m.Suggestions}
		om.Ref.Present = m.Ref.Present
		if r := m.Ref.Value; r != nil {
			om.Ref.Value = &v1Ref{v1Location: loc(r.Location), Branch: r.Branch}
		}
		old.Chat = append(old.Chat, om)
	}
	data, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMigratesPythonV1StateLosslessly(t *testing.T) {
	f := setup(t)
	py, err := os.ReadFile("testdata/python-state-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	statePath, backup := f.repo.Store.StatePath(), f.repo.Store.BackupPath()
	os.WriteFile(statePath, py, 0o666)

	// Reading migrates in memory only.
	st := f.state()
	eq(t, st.Version, 2)
	if got, _ := os.ReadFile(statePath); string(got) != string(py) {
		t.Fatal("a read rewrote the file")
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatal("a read made a backup")
	}

	// The first write saves version 2, after a byte-for-byte backup of the original.
	if err := f.repo.Store.Update(func(*State) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(backup); string(got) != string(py) {
		t.Fatalf("backup differs from the original:\n%s", got)
	}
	v2, _ := os.ReadFile(statePath)
	if !strings.HasPrefix(string(v2), "{\n  \"version\": 2,\n") {
		t.Fatalf("not version 2:\n%s", v2)
	}
	for _, gone := range []string{`"file"`, `"anchor"`, `"old_rev"`} {
		notContains(t, string(v2), gone)
	}

	// Nothing is lost: every comment, reply, status, review and chat message converts back to
	// exactly the version 1 JSON.
	st = f.state()
	if !reflect.DeepEqual(canonical(t, py), canonical(t, toV1(t, st))) {
		t.Fatalf("migration lost something:\n%s", toV1(t, st))
	}
	if len(st.Comments) != 5 || len(st.Chat) != 4 || len(st.Reviews) != 1 || st.ChatWorking == nil {
		t.Fatalf("loaded %+v", st)
	}
	byID := map[string]*Comment{}
	for _, c := range st.Comments {
		byID[c.ID] = c
	}
	eq(t, byID["c578a4f"].Target, &Target{Path: "Foo.kt", Rev: Worktree, Side: strp("new")})
	eq(t, byID["c578a4f"].Selector.Type, "lines")
	eq(t, byID["c578a4f"].Selector.LineText, "    return 42 // magic")
	eq(t, len(byID["c578a4f"].Replies), 1)
	eq(t, byID["caa4ed7"].Selector.Span, 3)
	eq(t, byID["ced9881"].Target, &Target{Path: "Gone.txt", Rev: "a25f5accc43d15aacd19738341b66d2f85d747ed", Side: strp("old")})
	eq(t, byID["ced9881"].Status, "resolved")
	if byID["ce8aa69"].Target != nil || byID["ce8aa69"].Selector != nil || byID["c6cb8c6"].Target != nil {
		t.Fatal("general comments stay general")
	}
	eq(t, byID["c6cb8c6"].Status, "draft")
	if byID["ce8aa69"].Branch.Present || !byID["c578a4f"].Branch.Present {
		t.Fatal("branch: absent on the summary comment, null on the others")
	}
	ref := st.Chat[1].Ref.Value
	eq(t, ref.Target, &Target{Path: "Foo.kt", Rev: Worktree, Side: strp("new")})
	eq(t, ref.Selector.RangeText, []string{"fun b() {", "    return 42 // magic"})
	if st.Chat[2].Ref.Present || !st.Chat[0].Ref.Present || st.Chat[0].Ref.Value != nil {
		t.Fatal("ref: absent on agent messages, null on general reviewer messages")
	}

	// Migrating again changes nothing, and never touches the backup.
	if err := f.repo.Store.Update(func(*State) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(statePath); string(again) != string(v2) {
		t.Fatalf("second migration changed the state:\n%s", again)
	}
	// The same version 1 file migrates to the same bytes, and the existing backup is kept.
	os.WriteFile(statePath, py, 0o666)
	os.WriteFile(backup, []byte("the first backup"), 0o666)
	if err := f.repo.Store.Update(func(*State) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(statePath); string(again) != string(v2) {
		t.Fatalf("migrating the same file twice differs:\n%s", again)
	}
	if got, _ := os.ReadFile(backup); string(got) != "the first backup" {
		t.Fatal("an existing backup was overwritten")
	}

	// And the migrated review works.
	if _, err := f.repo.Reply("c578a4f", "Renamed to ANSWER.", Agent, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.Submit(""); err != nil { // submits the Python-written draft
		t.Fatal(err)
	}
	out := f.list(ListOptions{All: true})
	contains(t, out, "**agent:** Renamed to ANSWER.")
	contains(t, out, "Name this constant — é")
	contains(t, out, "Foo.kt:5-7")
	contains(t, out, "Gone.txt:1 (deleted/old line, at a25f5acc)")
	contains(t, f.status(false), "draft=0 open=3 replied=0 addressed=1 resolved=1 chat=1")
}

func TestStateFromANewerVersionIsRefusedNotRewritten(t *testing.T) {
	f := setup(t)
	newer := []byte(`{"version": 3, "reviews": [], "comments": [], "chat": []}`)
	os.WriteFile(f.repo.Store.StatePath(), newer, 0o666)
	if _, err := f.repo.Store.Load(); err == nil || !strings.Contains(err.Error(), "format version 3") {
		t.Fatalf("got %v", err)
	}
	if _, err := f.repo.AddComment(Data{"body": "x"}); err == nil {
		t.Fatal("a write went ahead")
	}
	if got, _ := os.ReadFile(f.repo.Store.StatePath()); string(got) != string(newer) {
		t.Fatal("rewritten")
	}
}

func TestCleanMigratesVersion1ArchiveEntries(t *testing.T) {
	f := setup(t)
	old := `[{"id": "c111111", "status": "resolved", "review_id": "r1", "created_at": "t", "author": "reviewer", "body": "old",
  "replies": [], "file": "Foo.kt", "side": "new", "anchor": {"line": 2, "line_text": "x", "before": [], "after": []},
  "old_rev": null, "head": "h", "branch": null, "submitted_at": "t", "archived_at": "t"},
 {"id": "c222222", "status": "resolved", "review_id": "r1", "created_at": "t", "author": "reviewer", "body": "general",
  "replies": [], "file": null, "side": null, "anchor": null, "old_rev": null, "head": "h", "archived_at": "t"}]`
	os.WriteFile(f.repo.Store.ArchivePath(), []byte(old), 0o666)
	c := f.add(Data{"body": "new", "target": map[string]any{"path": "Foo.kt"}, "selector": map[string]any{"type": "file"}})
	must[*ReviewRecord](t)(f.repo.Submit(""))
	must[*Comment](t)(f.repo.UpdateComment(c.ID, "status", Data{"status": "resolved"}))
	must[string](t)(f.repo.Clean(CleanOptions{}))

	data, _ := os.ReadFile(f.repo.Store.ArchivePath())
	var archive []map[string]any
	if err := json.Unmarshal(data, &archive); err != nil {
		t.Fatal(err)
	}
	eq(t, len(archive), 3)
	eq(t, archive[0]["target"], map[string]any{"path": "Foo.kt", "rev": "worktree", "side": "new"})
	eq(t, archive[0]["selector"], map[string]any{"type": "lines", "line": 2, "line_text": "x", "before": []any{}, "after": []any{}})
	eq(t, archive[0]["archived_at"], "t")
	eq(t, archive[1]["target"], nil)
	if _, ok := archive[1]["branch"]; ok {
		t.Fatal("an absent branch stays absent")
	}
	eq(t, archive[2]["selector"], map[string]any{"type": "file"})
	for _, e := range archive {
		if _, ok := e["file"]; ok {
			t.Fatalf("version 1 member left: %v", e)
		}
	}
	if bak, _ := os.ReadFile(strings.TrimSuffix(f.repo.Store.ArchivePath(), ".json") + ".v1.bak.json"); string(bak) != old {
		t.Fatalf("archive backup: %s", bak)
	}
}
