package review

// A running conversation with the agent, separate from review threads: messages post
// immediately (no drafts, no Submit) and nothing is resolved. A reviewer message can reference a
// part of a file (a line or range, say), anchored like a comment. The agent answers with
// `local-review chat -m`, optionally offering follow-ups the reviewer can send with one click.

import (
	"errors"

	"github.com/kouui/local-review/internal/textutil"
)

// AddChat posts a reviewer message, with an optional ref: a location as comments take it (see
// locationFrom).
func (r *Repo) AddChat(data Data) (*ChatMessage, error) {
	body, err := data.Str("body")
	if err != nil {
		return nil, err
	}
	if body = textutil.Strip(body); body == "" {
		return nil, errors.New("message is empty")
	}
	branch, err := data.Str("branch")
	if err != nil {
		return nil, err
	}
	msg := &ChatMessage{Author: Reviewer, Body: body, At: Now(), Branch: optString(branch), Ref: textutil.Null[Ref]()}
	refData, err := data.Obj("ref")
	if err != nil {
		return nil, err
	}
	if refData != nil {
		loc, err := r.locationFrom(refData, branch)
		if err != nil {
			return nil, err
		}
		msg.Ref = textutil.Set(Ref{Location: loc, Branch: optString(branch)})
	}
	err = r.Store.Update(func(st *State) error {
		msg.ID = newID(st, "m")
		st.Chat = append(st.Chat, msg)
		return nil
	})
	return msg, err
}

// PostAgentChat posts the agent's answer and clears the "working" indicator.
func (r *Repo) PostAgentChat(body, author string, suggestions []string) (*ChatMessage, error) {
	if body = textutil.Strip(body); body == "" {
		return nil, errors.New("message is empty")
	}
	var msg *ChatMessage
	err := r.Store.Update(func(st *State) error {
		sugg := []string{}
		for _, s := range suggestions {
			if s = textutil.Strip(s); s != "" {
				sugg = append(sugg, s)
			}
		}
		msg = &ChatMessage{ID: newID(st, "m"), Author: author, Body: body, At: Now(), Suggestions: &sugg}
		st.Chat = append(st.Chat, msg)
		st.ChatWorking = nil
		return nil
	})
	return msg, err
}

// SetChatWorking shows the reviewer that the agent has picked up the chat.
func (r *Repo) SetChatWorking() error {
	return r.Store.Update(func(st *State) error {
		st.ChatWorking = strp(Now())
		return nil
	})
}

// Unanswered is the reviewer's messages since the agent last wrote in the chat.
func Unanswered(chat []*ChatMessage) []*ChatMessage {
	var out []*ChatMessage
	for _, m := range chat {
		if m.Author == Reviewer {
			out = append(out, m)
		} else {
			out = nil
		}
	}
	return out
}
