package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kouui/local-review/internal/testutil"
	"github.com/kouui/local-review/internal/workspace"
)

// at is a version 2 comment request.
func at(body, path, rev string, selector map[string]any) Data {
	target := map[string]any{"path": path}
	if rev != "" {
		target["rev"] = rev
	}
	return Data{"body": body, "target": target, "selector": selector}
}

func lines(start, end int) map[string]any {
	return map[string]any{"type": "lines", "start_line": start, "line": end}
}

var fileSel = map[string]any{"type": "file"}

func TestCommentsOnAnyFileInTheSnapshot(t *testing.T) {
	f := setup(t)
	main := f.Git("rev-parse", "main")
	f.Write("logo.png", "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	f.Write("docs/notes.txt", "one\ntwo\nthree\n")

	rng := f.add(at("Inline b()", "Foo.kt", "", lines(5, 7)))
	eq(t, rng.Target, &Target{Path: "Foo.kt", Rev: Worktree})
	eq(t, rng.Selector.Span, 3)
	png := f.add(at("Compress this", "logo.png", "worktree", fileSel))
	quote := f.add(at("Why magic?", "Foo.kt", "", map[string]any{"type": "text-quote", "exact": "42 // magic"}))
	eq(t, quote.Selector.Prefix, "eturn 1\n}\n\nfun b() {\n    return ") // 32 characters
	eq(t, quote.Selector.Position, 47)
	old := f.add(at("This was 2", "Foo.kt", "main", lines(6, 6)))
	eq(t, old.Target.Rev, main)
	eq(t, old.Selector.LineText, "    return 2")
	notes := f.add(at("Not in any diff", "docs/notes.txt", "", lines(2, 2)))
	for _, bad := range []Data{
		at("x", "Foo.kt", "", lines(9, 9)), at("x", "Foo.kt", "nope", fileSel), at("x", "Gone.txt", "", fileSel),
		at("x", "Foo.kt", "", map[string]any{"type": "text-quote", "exact": "not there"}),
		at("x", "Foo.kt", "", map[string]any{"type": "text-quote", "exact": ""}),
		at("x", "/etc/passwd", "", fileSel), at("x", "Foo.kt", "", nil), {"body": "x", "target": nil, "selector": fileSel},
		{"body": "x", "selector": fileSel}, // a selector without a target is not a general comment
	} {
		if _, err := f.repo.AddComment(bad); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	must[*ReviewRecord](t)(f.repo.Submit(""))

	out := f.list(ListOptions{})
	contains(t, out, rng.ID+" · open · Foo.kt:5-7\n")
	contains(t, out, png.ID+" · open · logo.png (file) · resource\n\n**reviewer:** Compress this") // no excerpt for a file
	contains(t, out, quote.ID+` · open · Foo.kt "42 // magic"`+"\n")
	contains(t, out, "> 6 |     return 42 // magic")
	contains(t, out, old.ID+" · open · Foo.kt:6 @"+main[:8]+"\n")
	contains(t, out, "> 6 |     return 2")
	contains(t, out, notes.ID+" · open · docs/notes.txt:2\n")

	// The agent inserts three lines at the top of each file and deletes the PNG.
	f.Write("Foo.kt", "// a\n// b\n// c\n"+testutil.FooV2)
	f.Write("docs/notes.txt", "zero\nzero\nzero\none\ntwo\nthree\n")
	os.Remove(filepath.Join(f.Dir, "logo.png"))
	out = f.list(ListOptions{})
	contains(t, out, rng.ID+" · open · Foo.kt:8-10\n")
	contains(t, out, quote.ID+` · open · Foo.kt "42 // magic"`)
	contains(t, out, ">  9 |     return 42 // magic")
	contains(t, out, old.ID+" · open · Foo.kt:6 @"+main[:8]+"\n") // a commit's file never changes
	contains(t, out, notes.ID+" · open · docs/notes.txt:5\n")
	contains(t, out, png.ID+" · open · logo.png (file; OUTDATED: the file has since been deleted)")

	// The quoted text goes: outdated, with the quote shown.
	f.Write("Foo.kt", strings.Replace(testutil.FooV2, "42 // magic", "ANSWER", 1))
	out = f.list(ListOptions{})
	contains(t, out, quote.ID+` · open · Foo.kt "42 // magic" (OUTDATED: that text has since changed)`+"\n\n```\n> 42 // magic\n```")

	// --json carries target and selector (and where each is now).
	var js []map[string]any
	if err := json.Unmarshal([]byte(f.list(ListOptions{JSON: true})), &js); err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]any{}
	for _, c := range js {
		byID[c["id"].(string)] = c
		for _, k := range []string{"file", "side", "anchor", "old_rev"} {
			if _, ok := c[k]; ok {
				t.Fatalf("version 1 member %s in %v", k, c)
			}
		}
	}
	eq(t, byID[png.ID]["target"], map[string]any{"path": "logo.png", "rev": "worktree", "side": nil})
	eq(t, byID[png.ID]["selector"], map[string]any{"type": "file"})
	eq(t, byID[png.ID]["outdated"], true)
	eq(t, byID[quote.ID]["selector"].(map[string]any)["exact"], "42 // magic")
	eq(t, byID[old.ID]["target"].(map[string]any)["rev"], main)
	eq(t, byID[old.ID]["current_line"], 6)
}

func TestLongQuotesAreCutInTheDescription(t *testing.T) {
	f := setup(t)
	f.Write("prose.md", "Intro.\n\nThe quick brown fox jumps over the lazy dog, and then\n  keeps running far away.\n")
	c := f.add(at("Too long", "prose.md", "", map[string]any{"type": "text-quote", "exact": "The quick brown fox jumps over the lazy dog, and then\n  keeps"}))
	must[*ReviewRecord](t)(f.repo.Submit(""))
	out := f.list(ListOptions{})
	contains(t, out, c.ID+` · open · prose.md "The quick brown fox jumps over the lazy…"`+"\n")
	contains(t, out, "> 3 | The quick brown fox")
	contains(t, out, "> 4 |   keeps running far away.")
	contains(t, out, "  2 | \n")
}

func TestChatAboutASnapshot(t *testing.T) {
	f := setup(t)
	main := f.Git("rev-parse", "main")
	must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "What was this?", "ref": map[string]any{
		"target": map[string]any{"path": "Foo.kt", "rev": "main"}, "selector": lines(5, 6)}}))
	must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "And this file?", "ref": map[string]any{
		"target": map[string]any{"path": "New File.md"}, "selector": fileSel}}))
	out := f.chat(ChatOptions{All: true})
	contains(t, out, "UNANSWERED about Foo.kt:5-6 @"+main[:8]+"\n\n```\n  2 |     return 1\n  3 | }\n  4 | \n> 5 | fun b() {\n> 6 |     return 2\n  7 | }\n```")
	contains(t, out, "UNANSWERED about New File.md (file)\n\nAnd this file?")
}

// readCounter is a workspace that records which files were read whole.
type readCounter struct {
	workspace.Workspace
	read []string
}

func (w *readCounter) ReadFile(rel string) ([]byte, error) {
	w.read = append(w.read, rel)
	return w.Workspace.ReadFile(rel)
}

// A whole-file comment on the live files is there while the file is: annotating it only checks
// that the file exists and never loads it (it may be big).
func TestFileCommentsDontReadTheFile(t *testing.T) {
	f := setup(t)
	f.Write("big.bin", strings.Repeat("\x00\xff", 1000))
	c := f.add(at("Too big", "big.bin", "", fileSel))
	w := &readCounter{Workspace: f.repo.WS}
	f.repo.WS = w
	f.repo.AnnotateComments([]*Comment{c})
	if c.Annotation == nil || c.Annotation.Outdated || len(w.read) != 0 {
		t.Fatalf("annotation %+v, read %v", c.Annotation, w.read)
	}
	if err := os.Remove(filepath.Join(f.Dir, "big.bin")); err != nil {
		t.Fatal(err)
	}
	f.repo.AnnotateComments([]*Comment{c})
	if !c.Annotation.Outdated || len(w.read) != 0 {
		t.Fatalf("annotation %+v, read %v", c.Annotation, w.read)
	}
}

// A quote made from another one (a chat reference turned into a comment) is the same occurrence
// even when the file has moved since: its context picks it, not its old position.
func TestQuoteFromAQuoteKeepsItsOccurrence(t *testing.T) {
	f := setup(t)
	f.Write("notes.txt", "alpha TODO one\nbeta TODO two\n")
	ref := f.add(at("x", "notes.txt", "", map[string]any{"type": "text-quote", "exact": "TODO", "position": 20})).Selector.Quote
	eq(t, ref.Position, 20)
	// Lines above push the second TODO past where the first one is now.
	f.Write("notes.txt", "a much longer first line\nalpha TODO one\nbeta TODO two\n")
	again := func(sel map[string]any) *Comment { return f.add(at("y", "notes.txt", "", sel)) }
	q := again(map[string]any{"type": "text-quote", "exact": ref.Exact, "prefix": ref.Prefix, "suffix": ref.Suffix, "position": ref.Position})
	eq(t, q.Selector.Suffix[:4], " two")
	// Without the context the old position decides, which is the other occurrence now.
	eq(t, again(map[string]any{"type": "text-quote", "exact": ref.Exact, "position": ref.Position}).Selector.Suffix[:4], " one")
	if _, err := f.repo.AddComment(at("z", "notes.txt", "", map[string]any{"type": "text-quote", "exact": "TODO", "prefix": 3})); err == nil {
		t.Fatal("accepted a prefix that isn't a string")
	}
}
