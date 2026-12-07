package review

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kouui/local-review/internal/testutil"
)

func (f *fixture) listArchived(asJSON bool) (string, error) {
	var b bytes.Buffer
	err := f.repo.ListArchived(&b, asJSON)
	return b.String(), err
}

// unchanged fails the test if archive.json's bytes or mtime differ from before.
func (f *fixture) archiveUnchanged(before []byte, mtime time.Time) {
	f.T.Helper()
	fi, err := os.Stat(f.repo.Store.ArchivePath())
	if err != nil {
		f.T.Fatal(err)
	}
	data, _ := os.ReadFile(f.repo.Store.ArchivePath())
	if !bytes.Equal(data, before) || !fi.ModTime().Equal(mtime) {
		f.T.Fatal("reading the archive wrote it")
	}
}

func TestListArchivedShowsEachCleansThreadsAndChat(t *testing.T) {
	local := time.Local
	time.Local = time.UTC
	defer func() { time.Local = local }()
	f := setup(t)
	// The first clean: a resolved line comment with a reply, and an answered chat about a line.
	c1 := f.add(Data{"file": "Foo.kt", "side": "new", "line": 6, "body": "Why 42?"})
	open := f.add(Data{"body": "Still open"})
	must[*ReviewRecord](t)(f.repo.Submit(""))
	must[string](t)(f.repo.Reply(c1.ID, "It is the answer.", "agent", true))
	must[*Comment](t)(f.repo.UpdateComment(c1.ID, "status", Data{"status": "resolved"}))
	m1 := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "And line 2?", "ref": map[string]any{"file": "Foo.kt", "side": "new", "line": 2}}))
	a1 := must[*ChatMessage](t)(f.repo.PostAgentChat("It returns 1.", "agent", []string{"Name it", "Leave it"}))
	must[string](t)(f.repo.Clean(CleanOptions{}))
	// The second: a general comment and a chat message, after the code moved on.
	f.Write("Foo.kt", "// header\n\n"+strings.Replace(testutil.FooV2, "42 // magic", "ANSWER", 1))
	must[*Comment](t)(f.repo.UpdateComment(open.ID, "status", Data{"status": "resolved"}))
	m2 := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "Done?"}))
	a2 := must[*ChatMessage](t)(f.repo.PostAgentChat("Done.", "agent", nil))
	unanswered := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "One more"}))
	must[string](t)(f.repo.Clean(CleanOptions{}))

	data, _ := os.ReadFile(f.repo.Store.ArchivePath())
	fi, _ := os.Stat(f.repo.Store.ArchivePath())

	a := must[*Archive](t)(f.repo.ReadArchive())
	eq(t, len(a.Entries), 6)
	eq(t, len(a.Cleans), 2)
	eq(t, []string{a.Cleans[0].Threads[0].ID}, []string{c1.ID})
	eq(t, chatIDs(a.Cleans[0].Chat), []string{m1.ID, a1.ID})
	eq(t, []string{a.Cleans[1].Threads[0].ID}, []string{open.ID})
	eq(t, chatIDs(a.Cleans[1].Chat), []string{m2.ID, a2.ID})
	for _, g := range a.Cleans {
		if g.ArchivedAt == "" || g.Threads[0].ArchivedAt != g.ArchivedAt {
			t.Fatalf("archived_at: %q, thread's %q", g.ArchivedAt, g.Threads[0].ArchivedAt)
		}
	}
	// Where it was, not where the code is now: archived threads aren't anchored again.
	th := a.Cleans[0].Threads[0]
	eq(t, []any{*th.CurrentStart, *th.CurrentLine, th.Outdated}, []any{6, 6, false})
	eq(t, *a.Cleans[0].Chat[0].Ref.Value.CurrentLine, 2)

	out, err := f.listArchived(false)
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "# Archive of "+f.Dir+": 2 thread(s), 4 chat message(s) from 2 clean(s), oldest first\n\n")
	contains(t, out, "Read-only: `local-review clean` archived these")
	first := "## Archived " + a.Cleans[0].ArchivedAt + " · 1 thread(s), 2 chat message(s)\n\n"
	second := "## Archived " + a.Cleans[1].ArchivedAt + " · 1 thread(s), 2 chat message(s)\n\n"
	contains(t, out, first)
	contains(t, out, second)
	contains(t, out, "### "+c1.ID+" · resolved · Foo.kt:6\n\n```\n  3 | }\n  4 | \n  5 | fun b() {\n> 6 |     return 42 // magic\n  7 | }\n```\n\n"+
		"**reviewer:** Why 42?\n\n**agent:** It is the answer.\n\n")
	contains(t, out, "### chat · reviewer · "+m1.ID+" · "+dateLabel(m1.At)+" about Foo.kt:2\n\n```\n  1 | fun a() {\n> 2 |     return 1\n")
	contains(t, out, "### chat · agent · "+a1.ID+" · "+dateLabel(a1.At)+"\n\nIt returns 1.\n\nSuggested follow-ups: Name it | Leave it\n\n")
	contains(t, out, "### "+open.ID+" · resolved · (general review comment)\n\n**reviewer:** Still open\n\n")
	contains(t, out, "### chat · agent · "+a2.ID+" · ")
	notContains(t, out, unanswered.ID) // still in the chat, not archived
	// Oldest clean first, each clean's threads before its chat, the chat in order.
	order := []string{first, c1.ID, m1.ID, a1.ID, second, open.ID, m2.ID, a2.ID}
	at := 0
	for _, s := range order {
		i := strings.Index(out[at:], s)
		if i < 0 {
			t.Fatalf("%q out of order in:\n%s", s, out)
		}
		at += i
	}

	// JSON: the entries as stored.
	js, err := f.listArchived(true)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, js, string(data)+"\n")
	f.archiveUnchanged(data, fi.ModTime())
}

// An archive written before chat was archived has threads only; one written by a version 1
// state has them in the old shape. Both are listed, and converted only in what is printed.
func TestListArchivedReadsOlderArchives(t *testing.T) {
	f := setup(t)
	old := `[
  {"id": "c1a2b3c", "status": "resolved", "review_id": "r1", "created_at": "2026-01-01T00:00:00+00:00",
   "author": "reviewer", "body": "old v2", "replies": [{"author": "agent", "body": "ok", "at": "2026-01-01T00:01:00+00:00"}],
   "target": null, "selector": null, "head": "h", "submitted_at": "2026-01-01T00:00:00+00:00",
   "archived_at": "2026-01-02T00:00:00+00:00"},
  {"id": "c4d5e6f", "status": "resolved", "review_id": "r1", "created_at": "2026-01-01T00:00:00+00:00",
   "author": "reviewer", "body": "old v1", "replies": [], "file": "Foo.kt", "side": "new", "old_rev": null,
   "anchor": {"line": 6, "line_text": "    return 42 // magic", "before": ["fun b() {"], "after": ["}"]},
   "head": "h", "archived_at": "2026-01-02T00:00:00+00:00"},
  {"id": "c1a2b3c", "status": "resolved", "review_id": "r2", "created_at": "2026-01-03T00:00:00+00:00",
   "author": "reviewer", "body": "same id, later clean", "replies": [], "target": null, "selector": null,
   "head": "h", "archived_at": "2026-01-04T00:00:00+00:00"}
]`
	os.WriteFile(f.repo.Store.ArchivePath(), []byte(old), 0o666)
	fi, _ := os.Stat(f.repo.Store.ArchivePath())

	out, err := f.listArchived(false)
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, ": 3 thread(s), 0 chat message(s) from 2 clean(s), oldest first")
	contains(t, out, "## Archived 2026-01-02T00:00:00+00:00 · 2 thread(s), 0 chat message(s)\n\n### c1a2b3c · resolved · (general review comment)\n\n**reviewer:** old v2\n\n**agent:** ok\n\n")
	contains(t, out, "### c4d5e6f · resolved · Foo.kt:6\n\n```\n  5 | fun b() {\n> 6 |     return 42 // magic\n  7 | }\n```\n\n**reviewer:** old v1\n\n")
	contains(t, out, "## Archived 2026-01-04T00:00:00+00:00 · 1 thread(s), 0 chat message(s)\n\n### c1a2b3c · resolved · (general review comment)\n\n**reviewer:** same id, later clean\n\n")
	notContains(t, out, "### chat")

	js, err := f.listArchived(true)
	if err != nil {
		t.Fatal(err)
	}
	var entries []map[string]any
	if err := json.Unmarshal([]byte(js), &entries); err != nil {
		t.Fatal(err)
	}
	eq(t, len(entries), 3)
	eq(t, entries[1]["target"], map[string]any{"path": "Foo.kt", "rev": "worktree", "side": "new"})
	eq(t, entries[1]["selector"].(map[string]any)["type"], "lines")
	if _, v1 := entries[1]["file"]; v1 {
		t.Fatal("a version 1 entry is printed as version 2")
	}
	f.archiveUnchanged([]byte(old), fi.ModTime())
	if _, err := os.Stat(strings.TrimSuffix(f.repo.Store.ArchivePath(), ".json") + ".v1.bak.json"); err == nil {
		t.Fatal("reading a version 1 archive backed it up, as only a write does")
	}
}

func TestListArchivedWithoutAnArchive(t *testing.T) {
	f := setup(t)
	for _, content := range []*string{nil, strp(""), strp(" \n"), strp("[]")} {
		if content != nil {
			os.WriteFile(f.repo.Store.ArchivePath(), []byte(*content), 0o666)
		}
		out, err := f.listArchived(false)
		if err != nil {
			t.Fatal(err)
		}
		eq(t, out, "Nothing archived yet: `local-review clean` archives resolved threads and answered chat to "+f.repo.Store.ArchivePath()+".\n")
		eq(t, must[string](t)(f.listArchived(true)), "[]\n")
		eq(t, len(must[*Archive](t)(f.repo.ReadArchive()).Cleans), 0)
	}
	os.Remove(f.repo.Store.ArchivePath())
	must[string](t)(f.listArchived(false))
	if _, err := os.Stat(f.repo.Store.ArchivePath()); err == nil {
		t.Fatal("reading a missing archive made one")
	}
}

func TestListArchivedRefusesAMalformedArchive(t *testing.T) {
	f := setup(t)
	thread := `"id": "c1", "status": "resolved", "review_id": null, "created_at": "", "author": "reviewer", "body": "x",
	           "replies": [], "head": "h", "archived_at": "2026-01-02T00:00:00+00:00"`
	for _, bad := range []string{
		"{not json",
		`{"id": "c1"}`,
		"null",
		"[1]",
		"[null]",
		`[{` + thread + `, "target": null, "selector": null}] trailing`,
		`[{"kind": "note", "archived_at": "2026-01-02T00:00:00+00:00"}]`,
		`[{"kind": 1}]`,
		`[{` + thread + `, "target": {"path": "Foo.kt", "rev": "worktree", "side": null}, "selector": {"type": "lines"}}]`,
		`[{"kind": "chat", "id": "m1", "author": "reviewer", "body": "q", "at": "", "archived_at": "a",
		   "ref": {"target": {"path": "a.md", "rev": "worktree", "side": null}, "selector": {"type": "text-quote"}}}]`,
		`[{"kind": "chat", "id": 5, "archived_at": "a"}]`,
		// Members missing or null that Unmarshal would read as zero values.
		`[{}]`,
		`[{"archived_at": "2026-01-02T00:00:00+00:00"}]`,
		`[{` + thread + `, "target": null}]`,
		`[{` + strings.Replace(thread, `"replies": []`, `"replies": null`, 1) + `, "target": null, "selector": null}]`,
		`[{` + strings.Replace(thread, `"head": "h"`, `"head": null`, 1) + `, "target": null, "selector": null}]`,
		`[{` + strings.Replace(thread, `"replies": []`, `"replies": [{"author": "agent", "body": "ok"}]`, 1) + `, "target": null, "selector": null}]`,
		`[{` + thread + `, "target": {"path": "Foo.kt", "rev": "worktree", "side": null}, "selector": null}]`,
		`[{` + thread + `, "target": null, "selector": {"type": "file"}}]`,
		`[{` + thread + `, "target": {"path": "Foo.kt", "rev": "worktree"}, "selector": {"type": "file"}}]`,
		`[{` + thread + `, "target": {"path": "Foo.kt", "rev": "worktree", "side": null}, "selector": {"type": "lines", "line": 6}}]`,
		`[{` + thread + `, "target": {"path": "Foo.kt", "rev": "worktree", "side": null},
		   "selector": {"type": "lines", "line": 6, "line_text": "x", "before": null, "after": []}}]`,
		`[{` + thread + `, "target": {"path": "Foo.kt", "rev": "worktree", "side": null}, "selector": {"type": "word"}}]`,
		`[{` + thread + `, "target": {"path": "Foo.kt", "rev": "worktree", "side": null}, "selector": {"type": null}}]`,
		`[{` + thread + `, "target": {"path": "Foo.kt", "rev": "worktree", "side": null}, "selector": {"type": "lines", "line": 6,
		   "line_text": "x", "before": "fun b() {", "after": []}}]`,
		// A version 1 entry is converted, then held to the same: its anchor without before and after.
		`[{"id": "c1", "status": "resolved", "review_id": null, "created_at": "", "author": "reviewer", "body": "x",
		   "replies": [], "file": "Foo.kt", "side": "new", "anchor": {"line": 6}, "head": "h", "archived_at": "a"}]`,
		`[{"kind": "chat", "archived_at": "a"}]`,
		`[{"kind": "chat", "id": "m1", "author": "reviewer", "body": null, "at": "", "archived_at": "a"}]`,
		`[{"kind": "chat", "id": "m1", "author": "agent", "body": "a", "at": "", "archived_at": "a", "suggestions": null}]`,
		`[{"kind": "chat", "id": "m1", "author": "reviewer", "body": "q", "at": "", "archived_at": "a", "ref": {"target": null}}]`,
		`[{"kind": "chat", "id": "m1", "author": "reviewer", "body": "q", "at": "", "archived_at": "a",
		   "ref": {"target": {"path": "Foo.kt", "rev": "worktree", "side": null}, "selector": {"type": "lines", "line": 2}}}]`,
	} {
		os.WriteFile(f.repo.Store.ArchivePath(), []byte(bad), 0o666)
		for _, asJSON := range []bool{false, true} {
			out, err := f.listArchived(asJSON)
			if err == nil || !strings.Contains(err.Error(), "cannot read "+f.repo.Store.ArchivePath()) || out != "" {
				t.Fatalf("%s: got %q, %v", bad, out, err)
			}
		}
		data, _ := os.ReadFile(f.repo.Store.ArchivePath())
		eq(t, string(data), bad)
	}
}

// One clean's chat followed by the next clean's threads, archived in the same second: two cleans.
func TestArchiveGroupsByClean(t *testing.T) {
	f := setup(t)
	at := "2026-01-02T00:00:00+00:00"
	thread := func(id string) string {
		return `{"id": "` + id + `", "status": "resolved", "review_id": null, "created_at": "", "author": "reviewer",
		         "body": "x", "replies": [], "target": null, "selector": null, "head": "h", "archived_at": "` + at + `"}`
	}
	chat := func(id string) string {
		return `{"kind": "chat", "id": "` + id + `", "author": "reviewer", "body": "q", "at": "", "archived_at": "` + at + `"}`
	}
	os.WriteFile(f.repo.Store.ArchivePath(), []byte("["+strings.Join([]string{thread("c1"), chat("m1"), thread("c2"), chat("m2"), chat("m3")}, ",")+"]"), 0o666)
	a := must[*Archive](t)(f.repo.ReadArchive())
	eq(t, len(a.Cleans), 2)
	eq(t, chatIDs(a.Cleans[0].Chat), []string{"m1"})
	eq(t, a.Cleans[1].Threads[0].ID, "c2")
	eq(t, chatIDs(a.Cleans[1].Chat), []string{"m2", "m3"})
}
