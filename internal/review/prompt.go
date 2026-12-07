package review

import _ "embed"

// AgentPrompt is what `local-review prompt` prints: the instructions the reviewer gives the agent
// at the start of a review, so that it runs the watch and answers with list, reply and chat. It
// is kept in this one file; the READMEs show it as it is (cmd/local-review tests that they do).
//
//go:embed agent-prompt.txt
var AgentPrompt string
