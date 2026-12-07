package main

import (
	"context"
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
