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
// What is already waiting when it starts (open comments and unanswered chat, as `status --hook`
// counts them) is reported first, as one line each, and with once Run returns straight away.
// So an agent that restarts `watch --once` after handling a batch hears about whatever arrived
// while no watch was running; and since its own reply or chat answer stops a thing waiting, it
// isn't woken again for what it has handled. Without once, the waiting things are reported
// at the start only, and later only new events are.
//
// Replies and chat messages count as well as submissions: both post immediately, with no
// Submit, and are just as much the agent's turn as a fresh review. While it runs, the watcher
// touches a heartbeat file so the UI can show that an agent is listening; when it reports a
// chat message it marks the chat as being worked on, so the reviewer sees it was picked up
// before the agent's answer arrives.
func Run(ctx context.Context, repo *review.Repo, w io.Writer, once bool, interval time.Duration) error {
	store := repo.Store
	// The version before the load: a write that lands in between is read again by the first
	// poll, where the seen sets below keep it from being reported twice.
	last := store.Version()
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
	type event struct{ text, cmd string }
	report := func(events []event) {
		for _, e := range events {
			fmt.Fprintf(w, "local-review: %s in %s. Run `local-review %s`.\n", e.text, repo.Root(), e.cmd)
		}
	}
	var waiting []event
	open, chat := review.Waiting(st)
	if open > 0 {
		waiting = append(waiting, event{fmt.Sprintf("%d open review comment(s) waiting", open), "list"})
	}
	if chat > 0 {
		waiting = append(waiting, event{fmt.Sprintf("%d unanswered chat message(s) waiting", chat), "chat"})
		if err := markChatWorking(store); err != nil {
			return err
		}
	}
	report(waiting)
	if len(waiting) > 0 && once {
		return nil
	}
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
			if err := markChatWorking(store); err != nil {
				return err
			}
			// Leave last at the version read above: something written after that load (a
			// review submitted while this marked the chat) is only seen by reading again. The
			// next poll does; events already reported are in the seen sets, so nothing repeats.
		}
		report(events)
		if len(events) > 0 && once {
			return nil
		}
	}
}

// markChatWorking shows the reviewer that the chat was picked up, unless it already shows that.
func markChatWorking(store *review.Store) error {
	return store.Update(func(st *review.State) error {
		if st.ChatWorking == nil {
			now := review.Now()
			st.ChatWorking = &now
		}
		return nil
	})
}
