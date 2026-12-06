// Package watch tells an agent when the reviewer needs it: a submitted review, a reply in a
// thread, or a chat message. The lines it prints are a contract with agents and must not change.
package watch

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/kouui/local-review/internal/review"
)

// afterLoad runs after each poll loads a new state version; tests use it to write in between.
var afterLoad = func() {}

type replyKey struct {
	id  string
	idx int
}

// reviewerReplies is every reply the reviewer has left on a submitted thread.
func reviewerReplies(st *review.State) map[replyKey]bool {
	out := map[replyKey]bool{}
	for _, c := range st.Comments {
		for i, r := range c.Replies {
			if r.Author == review.Reviewer {
				out[replyKey{c.ID, i}] = true
			}
		}
	}
	return out
}

// Run prints one line per newly submitted review, reviewer reply or chat message until ctx is
// done; with once, it returns after the first batch of events.
//
// Replies and chat messages count as well as submissions: both post immediately, with no
// Submit, and are just as much the agent's turn as a fresh review. While it runs, the watcher
// touches a heartbeat file so the UI can show that an agent is listening; when it reports a
// chat message it marks the chat as being worked on, so the reviewer sees it was picked up
// before the agent's answer arrives.
func Run(ctx context.Context, repo *review.Repo, w io.Writer, once bool, interval time.Duration) error {
	store := repo.Store
	st, err := store.Load()
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, r := range st.Reviews {
		seen[r.ID] = true
	}
	seenReplies := reviewerReplies(st)
	seenChat := map[string]bool{}
	for _, m := range st.Chat {
		seenChat[m.ID] = true
	}
	last := store.Version()
	beat := store.HeartbeatPath()
	defer os.Remove(beat)
	pid := []byte(strconv.Itoa(os.Getpid()))
	for {
		// Only feeds the UI's "agent watching" label, so a failed write (disk full) mustn't stop the watch.
		_ = os.WriteFile(beat, pid, 0o666)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
		v := store.Version()
		if v == last {
			continue
		}
		st, err := store.Load()
		if err != nil {
			continue // unreadable for now: leave last alone so the next poll reads this version again
		}
		last = v
		afterLoad()
		type event struct{ text, cmd string }
		var events []event
		for _, r := range st.Reviews {
			if !seen[r.ID] {
				seen[r.ID] = true
				events = append(events, event{fmt.Sprintf("review %s submitted with %d comment(s)", r.ID, r.CommentCount), "list"})
			}
		}
		replies := reviewerReplies(st)
		idSet := map[string]bool{}
		for k := range replies {
			if !seenReplies[k] {
				idSet[k.id] = true
			}
		}
		ids := make([]string, 0, len(idSet))
		for id := range idSet {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			events = append(events, event{"reviewer replied on " + id, "list"})
		}
		seenReplies = replies
		newChat := 0
		for _, m := range st.Chat {
			if !seenChat[m.ID] && m.Author == review.Reviewer {
				newChat++
			}
		}
		seenChat = map[string]bool{}
		for _, m := range st.Chat {
			seenChat[m.ID] = true
		}
		if newChat > 0 {
			events = append(events, event{fmt.Sprintf("reviewer sent %d chat message(s)", newChat), "chat"})
			if err := store.Update(func(st *review.State) error {
				if st.ChatWorking == nil {
					now := review.Now()
					st.ChatWorking = &now
				}
				return nil
			}); err != nil {
				return err
			}
			// Leave last at the version read above: something written after that load (a
			// review submitted while this marked the chat) is only seen by reading again. The
			// next poll does; events already reported are in the seen sets, so nothing repeats.
		}
		for _, e := range events {
			fmt.Fprintf(w, "local-review: %s in %s. Run `local-review %s`.\n", e.text, repo.Root(), e.cmd)
		}
		if len(events) > 0 && once {
			return nil
		}
	}
}
