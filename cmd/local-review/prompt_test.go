package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPromptPrintsTheAgentInstructions(t *testing.T) {
	// Outside a repository too: the instructions are given before any review starts.
	r := cmd(t, context.Background(), "", "-C", t.TempDir(), "prompt")
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("prompt: %+v", r)
	}
	for _, want := range []string{
		"Run `local-review watch --once`\nin the background, not in the foreground",
		"then start it again in the background",
		"`local-review list`",
		"`local-review reply <id> -m \"...\"` (add --addressed when you changed the code)",
		"`local-review chat`",
		"`local-review chat -m \"...\"`",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("prompt has no %q:\n%s", want, r.stdout)
		}
	}
	if !strings.HasSuffix(r.stdout, ".\n") || strings.HasSuffix(r.stdout, "\n\n") {
		t.Errorf("prompt should end with one newline: %q", r.stdout)
	}
	if r := cmd(t, context.Background(), "", "prompt", "--format", "skill"); r.code != 2 {
		t.Errorf("prompt takes no options: %+v", r)
	}
	if r := cmd(t, context.Background(), "", "--help"); !strings.Contains(r.stdout, "\n  prompt     print the instructions") {
		t.Errorf("--help does not list prompt:\n%s", r.stdout)
	}
}

// Each README shows, in its one ```text block, the instructions `local-review prompt` prints, so
// that what the reviewer reads is what the agent gets. The block is the same English text in all
// three: it is the command's output, which is not translated.
func TestTheREADMEsShowThePrompt(t *testing.T) {
	want := cmd(t, context.Background(), "", "prompt").stdout
	for _, name := range []string{"README.md", "README_cn.md", "README_jp.md"} {
		data, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		_, rest, ok := strings.Cut(string(data), "\n```text\n")
		block, _, closed := strings.Cut(rest, "\n```\n")
		if !ok || !closed {
			t.Errorf("%s has no ```text block with the output of local-review prompt", name)
			continue
		}
		if strings.Contains(rest[len(block):], "\n```text\n") {
			t.Errorf("%s has more than one ```text block", name)
		}
		if block+"\n" != want {
			t.Errorf("%s shows\n%s\nbut local-review prompt prints\n%s", name, block, want)
		}
	}
}
