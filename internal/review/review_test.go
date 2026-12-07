package review

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/kouui/local-review/internal/testutil"
)

type fixture struct {
	*testutil.Repo
	repo *Repo
}

func setup(t *testing.T) *fixture {
	fx := testutil.Standard(t)
	repo, err := Open(fx.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{fx, repo}
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func (f *fixture) diff(o DiffOptions) *DiffView {
	f.T.Helper()
	if o.Base == "" {
		o.Base = "main"
	}
	if o.Context == 0 {
		o.Context = 3
	}
	v, err := f.repo.ComputeDiff(o)
	if err != nil {
		f.T.Fatal(err)
	}
	return v
}

func (f *fixture) files(mode string) map[string]*fileInfo {
	out := map[string]*fileInfo{}
	for _, fd := range f.diff(DiffOptions{Mode: mode}).Files {
		out[*fd.Path] = &fileInfo{Status: fd.Status, Kind: fd.Kind, Test: fd.Test}
	}
	return out
}

type fileInfo struct {
	Status, Kind string
	Test         bool
}

func keys[V any](m map[string]V) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func paths(v *DiffView) []string {
	out := []string{}
	for _, f := range v.Files {
		out = append(out, *f.Path)
	}
	sort.Strings(out)
	return out
}

func eq(t *testing.T, got, want any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Fatalf("got %s, want %s", g, w)
	}
}

func contains(t *testing.T, s, sub string) {
	t.Helper()
	if !strings.Contains(s, sub) {
		t.Fatalf("%q not in output:\n%s", sub, s)
	}
}

func notContains(t *testing.T, s, sub string) {
	t.Helper()
	if strings.Contains(s, sub) {
		t.Fatalf("%q unexpectedly in output:\n%s", sub, s)
	}
}

func (f *fixture) list(o ListOptions) string {
	f.T.Helper()
	var b bytes.Buffer
	if err := f.repo.List(&b, o); err != nil {
		f.T.Fatal(err)
	}
	return b.String()
}

func (f *fixture) status(hook bool) string {
	var b bytes.Buffer
	if err := f.repo.Status(&b, hook); err != nil {
		f.T.Fatal(err)
	}
	return b.String()
}

func (f *fixture) chat(o ChatOptions) string {
	var b bytes.Buffer
	if err := f.repo.ShowChat(&b, o); err != nil {
		f.T.Fatal(err)
	}
	return b.String()
}

func (f *fixture) add(data Data) *Comment {
	f.T.Helper()
	c, err := f.repo.AddComment(data)
	if err != nil {
		f.T.Fatal(err)
	}
	return c
}

func (f *fixture) state() *State {
	st, err := f.repo.Store.Load()
	if err != nil {
		f.T.Fatal(err)
	}
	return st
}

func (f *fixture) refs() []string {
	refs := must[[]SnapshotRef](f.T.(*testing.T))(f.repo.SnapshotRefs())
	out := []string{}
	for _, r := range refs {
		out = append(out, r.ReviewID)
	}
	sort.Strings(out)
	return out
}

func TestCommitViewStepsThroughTheBranchOneCommitAtATime(t *testing.T) {
	f := setup(t)
	f.Write("Bar.kt", "fun c() {}\n")
	f.Git("add", "Bar.kt")
	f.Git("commit", "-qm", "add Bar")
	commits := must[[]Commit](t)(f.repo.CommitsOnBranch("main"))
	eq(t, []string{commits[0].Subject, commits[1].Subject}, []string{"feat", "add Bar"})
	first := f.diff(DiffOptions{Mode: "commit", Rev: commits[0].SHA})
	second := f.diff(DiffOptions{Mode: "commit", Rev: commits[1].SHA})
	eq(t, paths(first), []string{"Foo.kt", "Gone.txt"})
	eq(t, paths(second), []string{"Bar.kt"})
	contains(t, second.Label, "add Bar")
	// Untracked files belong to no commit.
	notContains(t, strings.Join(append(paths(first), paths(second)...), ","), "New File.md")
}

func TestCommitViewOfARootCommitShowsEverythingItAdded(t *testing.T) {
	f := setup(t)
	root := f.Git("rev-list", "--max-parents=0", "HEAD")
	eq(t, paths(f.diff(DiffOptions{Mode: "commit", Rev: root})), []string{"Foo.kt", "Gone.txt"})
}

func TestCommitViewNeedsAKnownCommit(t *testing.T) {
	f := setup(t)
	for _, rev := range []string{"", "nope", "--output=/tmp/x"} {
		if _, err := f.repo.ComputeDiff(DiffOptions{Mode: "commit", Base: "main", Context: 3, Rev: rev}); err == nil {
			t.Fatalf("rev %q accepted", rev)
		}
	}
}

func TestModesAndUntracked(t *testing.T) {
	f := setup(t)
	branch := f.files("branch")
	eq(t, branch["Foo.kt"].Status, "modified")
	eq(t, branch["Gone.txt"].Status, "deleted")
	eq(t, branch["New File.md"].Status, "added") // untracked + path with a space
	eq(t, keys(f.files("working")), []string{"New File.md"})
	// The real index must not pick up the untracked file.
	eq(t, f.Git("diff", "--cached", "--name-only"), "")
}

func TestReviewRoundTrip(t *testing.T) {
	f := setup(t)
	oldRev := f.diff(DiffOptions{Mode: "branch"}).OldRev
	c1 := f.add(Data{"file": "Foo.kt", "side": "new", "line": 6, "body": "Name this constant"})
	c2 := f.add(Data{"file": "Gone.txt", "side": "old", "line": 1, "old_rev": oldRev, "body": "Why delete this?"})
	eq(t, c1.Selector.LineText, "    return 42 // magic")
	contains(t, f.list(ListOptions{}), "No open") // drafts aren't visible to the agent

	must[*ReviewRecord](t)(f.repo.Submit("Looks close."))
	contains(t, f.status(false), "open=3")
	contains(t, f.status(true), "3 open")

	// Code shifts down two lines: the comment follows its line.
	f.Write("Foo.kt", "// header\n\n"+testutil.FooV2)
	out := f.list(ListOptions{})
	contains(t, out, c1.ID+" · open · Foo.kt:8")
	contains(t, out, "> 8 |     return 42 // magic")
	contains(t, out, "Gone.txt:1 (deleted/old line")
	contains(t, out, "(general review comment)")

	must[string](t)(f.repo.Reply(c1.ID[:4], "Extracted to ANSWER.", "agent", true))
	must[string](t)(f.repo.Reply(c2.ID, "It was unused.", "agent", false))
	notContains(t, f.list(ListOptions{}), c1.ID)

	// The commented line itself changes: comment becomes outdated but keeps its original context.
	f.Write("Foo.kt", "// header\n\n"+strings.Replace(testutil.FooV2, "42 // magic", "ANSWER", 1))
	byID := map[string]*Comment{}
	for _, c := range f.repo.AnnotateComments(f.state().Comments) {
		byID[c.ID] = c
	}
	if !byID[c1.ID].Outdated {
		t.Fatal("c1 should be outdated")
	}
	eq(t, byID[c1.ID].Status, "addressed")
	eq(t, byID[c2.ID].Status, "replied")

	// A reviewer reply puts it back in the agent's queue.
	c := must[*Comment](t)(f.repo.UpdateComment(c1.ID, "reply", Data{"body": "add a kdoc"}))
	eq(t, c.Status, "open")
	contains(t, f.list(ListOptions{}), "OUTDATED")

	// "Since last review" shows only what changed after submitting.
	eq(t, keys(f.files("since")), []string{"Foo.kt"})
}

func TestDraftEditDeleteAndStatusRules(t *testing.T) {
	f := setup(t)
	c := f.add(Data{"body": "general"})
	if _, err := f.repo.UpdateComment(c.ID, "reply", Data{"body": "x"}); err == nil {
		t.Fatal("reply to a draft accepted")
	}
	if _, err := f.repo.UpdateComment(c.ID, "status", Data{"status": "resolved"}); err == nil {
		t.Fatal("status of a draft changed")
	}
	eq(t, must[*Comment](t)(f.repo.UpdateComment(c.ID, "edit", Data{"body": " edited "})).Body, "edited")
	must[*Comment](t)(f.repo.UpdateComment(c.ID, "delete", nil))
	eq(t, len(f.state().Comments), 0)
	for _, bad := range []Data{{"body": "  "}, {"body": "x", "file": "Foo.kt", "side": "new", "line": 99},
		{"body": "x", "file": "Foo.kt", "side": "sideways", "line": 1}, {"body": "x", "file": "Foo.kt", "side": "old", "line": 1},
		{"body": "x", "file": "Foo.kt", "side": "new"}, {"body": "x", "file": "../../etc/passwd", "side": "new", "line": 1},
		{"body": "x", "file": "Foo.kt", "side": "old", "line": 1, "old_rev": "--output=/tmp/pwned"}} {
		if _, err := f.repo.AddComment(bad); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	_, err := f.repo.AddComment(Data{"body": "x", "file": "Foo.kt", "side": "new"})
	eq(t, err.Error(), "int() argument must be a string, a bytes-like object or a real number, not 'NoneType'")
}

func TestSubmitWithNothingToSubmitLeavesNoRefs(t *testing.T) {
	f := setup(t)
	if _, err := f.repo.Submit("  "); err != ErrNothingToSubmit {
		t.Fatalf("got %v", err)
	}
	eq(t, f.refs(), []string{})
	f.add(Data{"body": "x"})
	r := must[*ReviewRecord](t)(f.repo.Submit(""))
	eq(t, f.refs(), []string{r.ID}) // no refs/local-review/tmp left behind
}

func TestMultiLineCommentFollowsItsRange(t *testing.T) {
	f := setup(t)
	c := f.add(Data{"file": "Foo.kt", "side": "new", "start_line": 5, "line": 7, "body": "Inline b()"})
	eq(t, c.Selector.Span, 3)
	eq(t, c.Selector.RangeText, []string{"fun b() {", "    return 42 // magic", "}"})
	if _, err := f.repo.AddComment(Data{"file": "Foo.kt", "side": "new", "start_line": 7, "line": 5, "body": "backwards"}); err == nil {
		t.Fatal("backwards range accepted")
	}
	must[*ReviewRecord](t)(f.repo.Submit(""))

	f.Write("Foo.kt", "// header\n\n"+testutil.FooV2)
	out := f.list(ListOptions{})
	contains(t, out, c.ID+" · open · Foo.kt:7-9")
	for _, l := range []string{"> 7 | fun b() {", "> 8 |     return 42 // magic", "> 9 | }"} {
		contains(t, out, l)
	}
	contains(t, out, "  6 | ") // context before the range isn't marked

	v2 := strings.Replace(testutil.FooV2, "}\n\nfun b", "}\nfun b", 1)
	f.Write("Foo.kt", strings.Replace(v2, "fun b() {\n    return 42 // magic\n}\n", "fun b() = 0\n", 1))
	contains(t, f.list(ListOptions{}), "originally lines 5-7")
}

func TestClassifiesTestsByPathWithOverrides(t *testing.T) {
	f := setup(t)
	isTest := func(p string) bool { return f.repo.Classifier()(p) == "tests" }
	for _, p := range []string{"app/src/test/java/com/x/FooTest.kt", "app/src/androidTest/java/Foo.kt",
		"app/src/sharedTest/java/Fakes.kt", "app/src/testProdDebug/Foo.kt", "lib/FooTests.swift",
		"core/src/commonTest/kotlin/A.kt", "core/src/androidUnitTest/kotlin/B.kt", "core/src/iosTest/kotlin/C.kt",
		"pkg/foo_test.go", "test_local_review.py", "web/src/a.spec.ts", "__tests__/x.js", "conftest.py"} {
		if !isTest(p) {
			t.Errorf("%s should be a test", p)
		}
	}
	for _, p := range []string{"app/src/main/java/com/x/Foo.kt", "app/src/main/java/com/x/Latest.kt", "README.md",
		"app/src/main/java/com/x/testing.kt", "contest/Entry.kt", ""} {
		if isTest(p) {
			t.Errorf("%s should not be a test", p)
		}
	}
	f.Git("config", "--add", "local-review.tests", "*PreviewData.kt")
	f.Git("config", "--add", "local-review.notTests", "app/src/test/java/com/x/Real.kt")
	if !isTest("app/src/main/java/com/x/ActivityCenterPreviewData.kt") || isTest("app/src/test/java/com/x/Real.kt") {
		t.Fatal("overrides not applied")
	}
	f.Write("FooTest.kt", "class FooTest\n")
	files := f.files("branch")
	if !files["FooTest.kt"].Test || files["Foo.kt"].Test {
		t.Fatal("diff files not marked as tests")
	}
}

func TestClassifiesProjectFilesAndResourcesWithOverrides(t *testing.T) {
	f := setup(t)
	f.Git("config", "--add", "local-review.project", "scripts/*")
	f.Git("config", "--add", "local-review.resources", "*.json")
	f.Git("config", "--add", "local-review.code", "app/src/main/res/raw/rules.js")
	kind := f.repo.Classifier()
	eq(t, kind("scripts/release.sh"), "project")
	eq(t, kind("config/flags.json"), "resources")
	eq(t, kind("app/src/main/res/raw/rules.js"), "code")

	f.Write("build.gradle.kts", "plugins {}\n")
	files := f.files("branch")
	eq(t, files["build.gradle.kts"].Kind, "project")
	eq(t, files["Foo.kt"].Kind, "code")
}

func TestChatRoundTrip(t *testing.T) {
	f := setup(t)
	m1 := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "General question"}))
	m2 := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "Why **42**?", "ref": map[string]any{"file": "Foo.kt", "side": "new", "start_line": 5, "line": 6}}))
	if m1.Ref.Value != nil || !m1.Ref.Present {
		t.Fatal("m1 should have a null ref")
	}
	eq(t, m2.Ref.Value.Selector.Span, 2)
	if _, err := f.repo.AddChat(Data{"body": "  "}); err == nil {
		t.Fatal("empty message accepted")
	}
	if _, err := f.repo.AddChat(Data{"body": "x", "ref": map[string]any{"file": "Foo.kt", "side": "new", "line": 99}}); err == nil {
		t.Fatal("bad ref accepted")
	}

	var ids []string
	for _, m := range Unanswered(f.state().Chat) {
		ids = append(ids, m.ID)
	}
	eq(t, ids, []string{m1.ID, m2.ID})
	contains(t, f.status(false), "chat=2")
	contains(t, f.status(true), "2 unanswered chat message(s)")
	contains(t, f.list(ListOptions{}), "2 unanswered chat message(s)")

	// The reference follows its code, and the agent sees it with an excerpt.
	f.Write("Foo.kt", "// header\n\n"+testutil.FooV2)
	out := f.chat(ChatOptions{Last: 20})
	contains(t, out, "(2 unanswered)")
	contains(t, out, "## reviewer · "+m2.ID)
	contains(t, out, "UNANSWERED about Foo.kt:7-8")
	contains(t, out, "> 8 |     return 42 // magic")

	if err := f.repo.SetChatWorking(); err != nil {
		t.Fatal(err)
	}
	if f.state().ChatWorking == nil {
		t.Fatal("chat_working not set")
	}
	must[*ChatMessage](t)(f.repo.PostAgentChat("It's the answer.", "agent", []string{"Rename it", " "}))
	st := f.state()
	if st.ChatWorking != nil {
		t.Fatal("an answer clears the working indicator")
	}
	eq(t, *st.Chat[len(st.Chat)-1].Suggestions, []string{"Rename it"})
	eq(t, len(Unanswered(st.Chat)), 0)
	contains(t, f.status(false), "chat=0")
	eq(t, f.status(true), "")
	out = f.chat(ChatOptions{Last: 1})
	contains(t, out, "(2 earlier message(s); --all shows them)")
	contains(t, out, "Suggested follow-ups: Rename it")
	eq(t, strings.Count(f.chat(ChatOptions{Last: 0}), "## "), 3) // Python's chat[-0:] is the whole chat
}

func TestOlderStateWithoutChatLoads(t *testing.T) {
	f := setup(t)
	os.WriteFile(f.repo.Store.StatePath(), []byte(`{"version": 1, "reviews": [], "comments": []}`), 0o666)
	eq(t, f.state().Chat, []any{})
	m := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "hi"}))
	if !strings.HasPrefix(m.ID, "m") {
		t.Fatal(m.ID)
	}
}

func TestStateWithTrailingDataIsRefusedNotRewritten(t *testing.T) {
	f := setup(t)
	corrupt := []byte(`{"version": 1, "reviews": [], "comments": []}{"tail": "kept"}`)
	os.WriteFile(f.repo.Store.StatePath(), corrupt, 0o666)
	if _, err := f.repo.Store.Load(); err == nil {
		t.Fatal("Load accepted a state file with data after the object")
	}
	if _, err := f.repo.AddChat(Data{"body": "hi"}); err == nil {
		t.Fatal("a write went ahead on a corrupt state file")
	}
	if got, _ := os.ReadFile(f.repo.Store.StatePath()); string(got) != string(corrupt) {
		t.Fatalf("the corrupt file was rewritten: %s", got)
	}
}

func TestIgnoreWhitespaceAndSingleFile(t *testing.T) {
	f := setup(t)
	// Re-indent Foo.kt in the working tree: a whitespace-only change on top of the branch.
	f.Write("Foo.kt", strings.Replace(testutil.FooV2, "    return 1", "        return 1", 1))
	if !strings.Contains(strings.Join(paths(f.diff(DiffOptions{Mode: "working"})), ","), "Foo.kt") {
		t.Fatal("re-indent not shown")
	}
	if strings.Contains(strings.Join(paths(f.diff(DiffOptions{Mode: "working", IgnoreWS: true})), ","), "Foo.kt") {
		t.Fatal("a whitespace-only change disappears with -w")
	}
	eq(t, paths(f.diff(DiffOptions{Mode: "branch", Paths: []string{"Foo.kt"}})), []string{"Foo.kt"})

	// Re-fetching one file against the view's own trees, without a new snapshot.
	view := f.diff(DiffOptions{Mode: "working"})
	again := f.diff(DiffOptions{Mode: "working", Paths: []string{"Foo.kt"}, Trees: &[2]string{view.OldRev, view.NewTree}, IgnoreWS: true})
	eq(t, len(again.Files), 0)
	if _, err := f.repo.ComputeDiff(DiffOptions{Mode: "working", Context: 3, Paths: []string{"Foo.kt"}, Trees: &[2]string{"--all", view.NewTree}}); err == nil {
		t.Fatal("option-like tree accepted")
	}
}

func TestClean(t *testing.T) {
	f := setup(t)
	c1 := f.add(Data{"file": "Foo.kt", "side": "new", "line": 6, "body": "one"})
	r1 := must[*ReviewRecord](t)(f.repo.Submit(""))
	must[*Comment](t)(f.repo.UpdateComment(c1.ID, "status", Data{"status": "resolved"}))
	c2 := f.add(Data{"file": "Foo.kt", "side": "new", "line": 6, "body": "two"})
	r2 := must[*ReviewRecord](t)(f.repo.Submit(""))
	both := []string{r1.ID, r2.ID}
	sort.Strings(both)
	eq(t, f.refs(), both)

	contains(t, must[string](t)(f.repo.Clean(CleanOptions{DryRun: true})), "Would remove 1 thread")
	eq(t, f.refs(), both)

	must[string](t)(f.repo.Clean(CleanOptions{}))
	st := f.state()
	eq(t, []string{st.Comments[0].ID}, []string{c2.ID}) // resolved thread archived
	eq(t, len(st.Comments), 1)
	eq(t, f.refs(), []string{r2.ID}) // latest snapshot kept for "since last review"
	eq(t, keys(f.files("since")), []string{})
	var archive []map[string]any
	data, _ := os.ReadFile(f.repo.Store.ArchivePath())
	json.Unmarshal(data, &archive)
	eq(t, archive[0]["id"], c1.ID)
	if archive[0]["archived_at"] == nil {
		t.Fatal("archived_at missing")
	}

	if _, err := f.repo.Clean(CleanOptions{All: true}); err == nil { // c2 is still open
		t.Fatal("clean --all discarded an open comment")
	}
	must[string](t)(f.repo.Clean(CleanOptions{All: true, Force: true}))
	eq(t, len(f.state().Comments), 0)
	eq(t, f.refs(), []string{})
}

func TestCleanRefusesToOverwriteAnUnreadableArchive(t *testing.T) {
	f := setup(t)
	c := f.add(Data{"body": "x"})
	must[*ReviewRecord](t)(f.repo.Submit(""))
	must[*Comment](t)(f.repo.UpdateComment(c.ID, "status", Data{"status": "resolved"}))
	os.WriteFile(f.repo.Store.ArchivePath(), []byte("{not json"), 0o666)
	if _, err := f.repo.Clean(CleanOptions{}); err == nil || !strings.Contains(err.Error(), "archive.json") {
		t.Fatalf("got %v", err)
	}
	data, _ := os.ReadFile(f.repo.Store.ArchivePath())
	eq(t, string(data), "{not json")
	eq(t, len(f.state().Comments), 1) // nothing dropped
}

// archive reads archive.json as a list of objects.
func (f *fixture) archive() []map[string]any {
	f.T.Helper()
	var archive []map[string]any
	data, err := os.ReadFile(f.repo.Store.ArchivePath())
	if err != nil {
		f.T.Fatal(err)
	}
	if err := json.Unmarshal(data, &archive); err != nil {
		f.T.Fatal(err)
	}
	return archive
}

// archivedChat is the chat entries of archive.json, in order.
func (f *fixture) archivedChat() []map[string]any {
	out := []map[string]any{}
	for _, e := range f.archive() {
		if e["kind"] == "chat" {
			out = append(out, e)
		}
	}
	return out
}

func chatIDs(chat []*ChatMessage) []string {
	ids := []string{}
	for _, m := range chat {
		ids = append(ids, m.ID)
	}
	return ids
}

func TestCleanArchivesAnsweredChatAndKeepsUnanswered(t *testing.T) {
	f := setup(t)
	m1 := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "Why 42?", "ref": map[string]any{"file": "Foo.kt", "side": "new", "line": 6}}))
	a1 := must[*ChatMessage](t)(f.repo.PostAgentChat("It's the answer.", "agent", []string{"Name it"}))
	m2 := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "And 7?"}))
	a2 := must[*ChatMessage](t)(f.repo.PostAgentChat("Luck.", "agent", nil))
	m3 := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "Still there?"}))
	must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "Hello?"}))
	must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "Anyone?"}))
	must[any](t)(nil, f.repo.SetChatWorking())
	before := f.state()
	_, waitingBefore := Waiting(before)

	out := must[string](t)(f.repo.Clean(CleanOptions{DryRun: true}))
	contains(t, out, "\nWould archive 4 chat message(s), keep 3 unanswered.")
	eq(t, chatIDs(f.state().Chat), chatIDs(before.Chat)) // a dry run changes nothing
	if _, err := os.Stat(f.repo.Store.ArchivePath()); err == nil {
		t.Fatal("a dry run wrote the archive")
	}

	out = must[string](t)(f.repo.Clean(CleanOptions{}))
	contains(t, out, "\nArchived 4 chat message(s), kept 3 unanswered.")
	st := f.state()
	eq(t, chatIDs(st.Chat), chatIDs(before.Chat[4:])) // what the agent hasn't answered stays
	eq(t, st.Chat[0].ID, m3.ID)
	if st.ChatWorking == nil || *st.ChatWorking != *before.ChatWorking {
		t.Fatal("chat_working is for the messages still waiting: it stays")
	}
	if _, waiting := Waiting(st); waiting != waitingBefore {
		t.Fatalf("waiting %d, was %d", waiting, waitingBefore)
	}

	chat := f.archivedChat()
	eq(t, len(chat), 4)
	eq(t, len(f.archive()), 4) // no thread was resolved
	for i, want := range []*ChatMessage{m1, a1, m2, a2} {
		eq(t, chat[i]["id"], want.ID)
		eq(t, chat[i]["author"], want.Author)
		eq(t, chat[i]["body"], want.Body)
		eq(t, chat[i]["at"], want.At)
		if chat[i]["archived_at"] == nil || chat[i]["archived_at"] == "" {
			t.Fatal("archived_at missing")
		}
	}
	ref := chat[0]["ref"].(map[string]any)
	eq(t, ref["target"], map[string]any{"path": "Foo.kt", "rev": "worktree", "side": "new"})
	eq(t, ref["selector"].(map[string]any)["line"], 6)
	if _, annotated := ref["current_line"]; annotated {
		t.Fatal("the archive keeps the ref as state.json has it, without where it is now")
	}
	eq(t, chat[1]["suggestions"], []string{"Name it"})
	eq(t, chat[3]["suggestions"], []string{})

	// Nothing more is answered: a second clean archives no chat.
	contains(t, must[string](t)(f.repo.Clean(CleanOptions{})), "\nArchived 0 chat message(s), kept 3 unanswered.")
	eq(t, len(f.archivedChat()), 4)

	// The agent answers; the next clean archives the rest and the chat is empty.
	must[*ChatMessage](t)(f.repo.PostAgentChat("Yes.", "agent", nil))
	must[string](t)(f.repo.Clean(CleanOptions{}))
	eq(t, len(f.state().Chat), 0)
	eq(t, len(f.archivedChat()), 8)
	// An empty chat adds no line.
	notContains(t, must[string](t)(f.repo.Clean(CleanOptions{DryRun: true})), "chat")
}

func TestCleanClearsChatWorkingWithTheChatItIsAbout(t *testing.T) {
	f := setup(t)
	must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "q"}))
	must[*ChatMessage](t)(f.repo.PostAgentChat("a", "agent", nil))
	// Left over: marked working (by a watch, say) with no message after the answer.
	must[any](t)(nil, f.repo.SetChatWorking())
	must[string](t)(f.repo.Clean(CleanOptions{}))
	st := f.state()
	eq(t, len(st.Chat), 0)
	if st.ChatWorking != nil {
		t.Fatal("chat_working outlived the chat it was about")
	}

	// Only reviewer messages: nothing is answered, nothing archived, the indicator stays.
	must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "q2"}))
	must[any](t)(nil, f.repo.SetChatWorking())
	must[string](t)(f.repo.Clean(CleanOptions{}))
	st = f.state()
	eq(t, len(st.Chat), 1)
	if st.ChatWorking == nil {
		t.Fatal("chat_working dropped while its message still waits")
	}
}

func TestCleanAllEmptiesTheChat(t *testing.T) {
	f := setup(t)
	m1 := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "q"}))
	a1 := must[*ChatMessage](t)(f.repo.PostAgentChat("a", "agent", nil))
	m2 := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "unanswered"}))
	must[any](t)(nil, f.repo.SetChatWorking())

	// An unanswered message is the agent's pending work, like an open comment: --all needs --force.
	_, err := f.repo.Clean(CleanOptions{All: true})
	if err == nil || !strings.Contains(err.Error(), "1 unanswered chat message(s)") || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("got %v", err)
	}
	eq(t, len(f.state().Chat), 3)

	out := must[string](t)(f.repo.Clean(CleanOptions{All: true, Force: true, DryRun: true}))
	contains(t, out, "\nWould archive 3 chat message(s), keep 0 unanswered.")
	eq(t, len(f.state().Chat), 3)

	out = must[string](t)(f.repo.Clean(CleanOptions{All: true, Force: true}))
	contains(t, out, "\nArchived 3 chat message(s), kept 0 unanswered.")
	st := f.state()
	eq(t, len(st.Chat), 0)
	if st.ChatWorking != nil {
		t.Fatal("clean --all leaves chat_working set")
	}
	var ids []any
	for _, e := range f.archivedChat() {
		ids = append(ids, e["id"])
	}
	eq(t, ids, []string{m1.ID, a1.ID, m2.ID})
}

// An archive.json written before chat was archived (comments only) is read and appended to,
// its entries kept as they were.
func TestCleanAppendsChatToAnOlderArchive(t *testing.T) {
	f := setup(t)
	old := `[
  {
    "id": "c1a2b3c",
    "status": "resolved",
    "review_id": "r1",
    "created_at": "2026-01-01T00:00:00+00:00",
    "author": "reviewer",
    "body": "old",
    "replies": [],
    "target": null,
    "selector": null,
    "head": "h",
    "submitted_at": "2026-01-01T00:00:00+00:00",
    "archived_at": "2026-01-02T00:00:00+00:00"
  }
]`
	os.WriteFile(f.repo.Store.ArchivePath(), []byte(old), 0o666)
	c := f.add(Data{"body": "new"})
	must[*ReviewRecord](t)(f.repo.Submit(""))
	must[*Comment](t)(f.repo.UpdateComment(c.ID, "status", Data{"status": "resolved"}))
	m := must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "q"}))
	must[*ChatMessage](t)(f.repo.PostAgentChat("a", "agent", nil))
	must[string](t)(f.repo.Clean(CleanOptions{}))

	archive := f.archive()
	eq(t, len(archive), 4)
	var want []map[string]any
	json.Unmarshal([]byte(old), &want)
	eq(t, archive[0], want[0])
	eq(t, archive[1]["id"], c.ID)
	eq(t, archive[2]["id"], m.ID)
	eq(t, archive[2]["kind"], "chat")
	if _, ok := archive[1]["kind"]; ok {
		t.Fatal("a comment entry has no kind, as before")
	}
	if _, err := os.Stat(strings.TrimSuffix(f.repo.Store.ArchivePath(), ".json") + ".v1.bak.json"); err == nil {
		t.Fatal("a version 2 archive needs no backup")
	}
}

func TestPruneOrphans(t *testing.T) {
	f := setup(t)
	f.add(Data{"file": "Foo.kt", "side": "new", "line": 6, "body": "x"})
	r := must[*ReviewRecord](t)(f.repo.Submit(""))
	f.Git("update-ref", "refs/local-review/rdeadbe", f.repo.Git.Head())            // snapshot from a deleted worktree
	eq(t, must[[]string](t)(f.repo.PruneOrphans(false, OrphanMinAge)), []string{}) // too young to prune
	eq(t, must[[]string](t)(f.repo.PruneOrphans(false, 0)), []string{"refs/local-review/rdeadbe"})
	eq(t, f.refs(), []string{r.ID})
}

func TestPruneKeepsSnapshotsOfLinkedWorktrees(t *testing.T) {
	f := setup(t)
	wt := filepath.Join(t.TempDir(), "wt")
	f.Git("worktree", "add", "-q", wt, "main")
	other := must[*Repo](t)(Open(wt))
	if _, err := other.AddComment(Data{"body": "x"}); err != nil {
		t.Fatal(err)
	}
	r := must[*ReviewRecord](t)(other.Submit(""))
	eq(t, must[[]string](t)(f.repo.PruneOrphans(false, 0)), []string{})
	eq(t, f.refs(), []string{r.ID})
}

func TestStateWritesAreASCIIAndPythonShaped(t *testing.T) {
	f := setup(t)
	f.add(Data{"body": "héllo 🙂 <b>&"})
	data, _ := os.ReadFile(f.repo.Store.StatePath())
	for _, c := range data {
		if c >= 0x80 {
			t.Fatal("non-ASCII byte in state.json")
		}
	}
	contains(t, string(data), `"body": "h`+"\\"+`u00e9llo `+"\\"+`ud83d`+"\\"+`ude42 <b>&"`)
	contains(t, string(data), "{\n  \"version\": 2,\n")
}

// Stack fixture tests.

func setupStack(t *testing.T) (*fixture, *Stack) {
	fx := testutil.Stack(t)
	repo := must[*Repo](t)(Open(fx.Dir))
	stack := must[*Stack](t)(repo.LoadStack(""))
	return &fixture{fx, repo}, stack
}

func TestStackParentsChainFromTrunk(t *testing.T) {
	_, stack := setupStack(t)
	eq(t, stack.Trunk, "main")
	eq(t, stack.Phases, []Phase{{"A", "s1", "First change", "main"}, {"B", "s2", "Second change", "s1"}})
}

func TestStackEachBranchDiffsAgainstTheOneBelow(t *testing.T) {
	f, stack := setupStack(t)
	byPath := func(branch string) map[string][]string {
		v := f.diff(DiffOptions{Mode: "stack", Branch: branch, Stack: stack})
		out := map[string][]string{}
		for _, fd := range v.Files {
			out[*fd.Path] = []string{}
			for _, h := range fd.Hunks {
				for _, l := range h.Lines {
					if l.T != "ctx" {
						out[*fd.Path] = append(out[*fd.Path], l.S)
					}
				}
			}
		}
		return out
	}
	s1 := byPath("s1")
	eq(t, keys(s1), []string{"Foo.kt"}) // s1 is not checked out, so stack.conf is not in its view
	contains(t, strings.Join(s1["Foo.kt"], "\n"), "fun c() = 3")
	// s2 is checked out: its view is the working tree, so the uncommitted stack.conf shows here.
	s2 := byPath("s2")
	eq(t, s2["Foo.kt"], []string{"fun c() = 3", "fun c() = 30 // s2"})
	if _, ok := s2["stack.conf"]; !ok {
		t.Fatal("stack.conf missing from s2's view")
	}
}

func TestStackCommentOnAnotherBranchAnchorsToThatBranch(t *testing.T) {
	f, _ := setupStack(t)
	c := f.add(Data{"file": "Foo.kt", "side": "new", "line": 9, "branch": "s1", "body": "why 3?"})
	eq(t, c.Selector.LineText, "fun c() = 3")
	// The working tree (s2) rewrote that line, but the comment belongs to s1 and still lines up.
	cs := f.repo.AnnotateComments(f.state().Comments)
	eq(t, *cs[0].CurrentLine, 9)
	if cs[0].Outdated {
		t.Fatal("outdated")
	}
	eq(t, cs[0].Describe(), "[s1] Foo.kt:9")
}

func TestStackUnknownBranchIsAnError(t *testing.T) {
	f, stack := setupStack(t)
	if _, err := f.repo.ComputeDiff(DiffOptions{Mode: "stack", Base: "main", Context: 3, Branch: "nope", Stack: stack}); err == nil {
		t.Fatal("unknown branch accepted")
	}
}

func TestStateVersionChangesOnWrite(t *testing.T) {
	f := setup(t)
	eq(t, f.repo.Store.Version(), 0)
	f.add(Data{"body": "x"})
	v := f.repo.Store.Version()
	time.Sleep(10 * time.Millisecond)
	f.add(Data{"body": "y"})
	if f.repo.Store.Version() == v {
		t.Fatal("version unchanged")
	}
}
