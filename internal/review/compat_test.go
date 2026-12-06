package review

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

// state.json v1 is shared with the Python version: either may read and write what the other wrote.

func canonical(t *testing.T, data []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestReadsAndRewritesPythonStateLosslessly(t *testing.T) {
	f := setup(t)
	py, err := os.ReadFile("testdata/python-state-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f.repo.Store.StatePath(), py, 0o666)
	st := f.state()
	if len(st.Comments) != 5 || len(st.Chat) != 4 || st.ChatWorking == nil || st.Reviews[0].CommentCount != 4 {
		t.Fatalf("loaded %+v", st)
	}
	summary := st.Comments[3]
	if summary.Branch.Present || !st.Comments[0].Branch.Present || st.Comments[0].Branch.Value != nil {
		t.Fatal("branch: absent on the summary comment, null on the others")
	}
	if st.Comments[1].Anchor.Lines() != 3 || (*st.Chat[2].Suggestions)[0] != "Rename it" {
		t.Fatal("range or suggestions lost")
	}
	if st.Chat[2].Ref.Present || !st.Chat[0].Ref.Present {
		t.Fatal("ref: absent on agent messages, null on reviewer messages")
	}

	// A write that changes nothing must give back the same JSON.
	if err := f.repo.Store.Update(func(*State) error { return nil }); err != nil {
		t.Fatal(err)
	}
	goData, _ := os.ReadFile(f.repo.Store.StatePath())
	if !reflect.DeepEqual(canonical(t, py), canonical(t, goData)) {
		t.Fatalf("rewrite changed the state:\n%s", goData)
	}

	// And Go can work on it.
	if _, err := f.repo.Reply(st.Comments[0].ID, "Renamed to ANSWER.", Agent, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.Submit(""); err != nil { // submits the Python-written draft
		t.Fatal(err)
	}
	out := f.list(ListOptions{All: true})
	contains(t, out, "**agent:** Renamed to ANSWER.")
	contains(t, out, "Name this constant — é")
	contains(t, out, "Foo.kt:5-7")
	contains(t, f.status(false), "draft=0 open=3 replied=0 addressed=1 resolved=1 chat=1")
}

// pythonCLI runs the Python version's CLI against dir, or skips the test when it can't.
func pythonCLI(t *testing.T) func(dir string, args ...string) string {
	t.Helper()
	py, err := exec.LookPath("python3")
	_, self, _, _ := runtime.Caller(0)
	script := filepath.Join(filepath.Dir(self), "..", "..", "local_review.py")
	if _, serr := os.Stat(script); err != nil || serr != nil {
		t.Skip("python3 or local_review.py not available")
	}
	return func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command(py, append([]string{script, "-C", dir}, args...)...)
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("python %v: %v\n%s", args, err, stderr.String())
		}
		return out.String()
	}
}

func TestPythonAndGoShareTheStateBothWays(t *testing.T) {
	python := pythonCLI(t)
	f := setup(t)
	same := func(what string) {
		t.Helper()
		var chat bytes.Buffer
		f.repo.ShowChat(&chat, ChatOptions{All: true})
		for _, c := range []struct{ name, py, gov string }{
			{"list --all", python(f.Dir, "list", "--all"), f.list(ListOptions{All: true})},
			{"chat --all", python(f.Dir, "chat", "--all"), chat.String()},
			{"status", python(f.Dir, "status"), f.status(false)},
		} {
			if c.py != c.gov {
				t.Fatalf("%s: %s differs\npython:\n%s\ngo:\n%s", what, c.name, c.py, c.gov)
			}
		}
		var a, b any
		json.Unmarshal([]byte(python(f.Dir, "list", "--all", "--json")), &a)
		json.Unmarshal([]byte(f.list(ListOptions{All: true, JSON: true})), &b)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("%s: list --json differs", what)
		}
	}

	// Go writes, Python reads and modifies.
	c := f.add(Data{"file": "Foo.kt", "side": "new", "start_line": 5, "line": 6, "body": "Go wrote this — ü"})
	must[*ReviewRecord](t)(f.repo.Submit("Go summary"))
	must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "from Go", "ref": map[string]any{"file": "Foo.kt", "side": "new", "line": 6}}))
	same("after Go writes")
	if out := python(f.Dir, "reply", c.ID, "--addressed", "-m", "Python replied"); out != c.ID+": addressed\n" {
		t.Fatalf("python reply: %q", out)
	}
	python(f.Dir, "chat", "-m", "Python answered", "--suggest", "Next")

	// Go reads what Python wrote, and modifies it again.
	f.Write("Foo.kt", "// header\n\n"+string(must[[]byte](t)(os.ReadFile(filepath.Join(f.Dir, "Foo.kt")))))
	same("after Python writes")
	contains(t, f.list(ListOptions{All: true}), "**agent:** Python replied")
	must[*Comment](t)(f.repo.UpdateComment(c.ID, "status", Data{"status": "resolved"}))
	must[*ChatMessage](t)(f.repo.AddChat(Data{"body": "Go again"}))
	same("after Go modifies Python's state")
	contains(t, python(f.Dir, "status"), "resolved=1")
	contains(t, python(f.Dir, "chat"), "UNANSWERED")
}
