// Package testutil builds throwaway git repositories for tests.
package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// FooV1 and FooV2 are the two versions of Foo.kt in the standard fixture.
const (
	FooV1 = "fun a() {\n    return 1\n}\n\nfun b() {\n    return 2\n}\n"
	FooV2 = "fun a() {\n    return 1\n}\n\nfun b() {\n    return 42 // magic\n}\n"
)

// Repo is a temporary git repository.
type Repo struct {
	T   testing.TB
	Dir string
}

// Init creates an empty repository on branch main with a committer identity.
func Init(t testing.TB) *Repo {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Repo{T: t, Dir: dir}
	r.Git("init", "-q", "-b", "main")
	r.Git("config", "user.email", "t@t")
	r.Git("config", "user.name", "t")
	return r
}

// Standard is the fixture most tests use: main has Foo.kt (v1) and Gone.txt; the checked-out
// branch feature changes Foo.kt to v2 and deletes Gone.txt in one commit; "New File.md" is
// untracked.
func Standard(t testing.TB) *Repo {
	r := Init(t)
	r.Write("Foo.kt", FooV1)
	r.Write("Gone.txt", "old stuff\n")
	r.Git("add", "-A")
	r.Git("commit", "-qm", "base")
	r.Git("checkout", "-qb", "feature")
	r.Write("Foo.kt", FooV2)
	r.Git("rm", "-q", "Gone.txt")
	r.Git("commit", "-qam", "feat")
	r.Write("New File.md", "untracked new\n")
	return r
}

// Stack is a two-branch stack on main: s1 adds a line to Foo.kt, s2 (checked out) changes that
// line, and an uncommitted stack.conf lists both.
func Stack(t testing.TB) *Repo {
	r := Init(t)
	r.Write("Foo.kt", FooV1)
	r.Git("add", "-A")
	r.Git("commit", "-qm", "base")
	r.Git("checkout", "-qb", "s1")
	r.Write("Foo.kt", FooV1+"\nfun c() = 3\n")
	r.Git("commit", "-qam", "s1")
	r.Git("checkout", "-qb", "s2")
	r.Write("Foo.kt", FooV1+"\nfun c() = 30 // s2\n")
	r.Git("commit", "-qam", "s2")
	r.Write("stack.conf", "trunk = main   # inline comments are ignored\nA | s1 | First change\nB | s2 | Second change\n")
	return r
}

// Write writes a file relative to the repository.
func (r *Repo) Write(name, text string) {
	r.T.Helper()
	p := filepath.Join(r.Dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		r.T.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		r.T.Fatal(err)
	}
}

// Git runs git in the repository and returns its trimmed output; failure fails the test.
func (r *Repo) Git(args ...string) string {
	r.T.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.Dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.T.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}
