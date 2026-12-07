package watch

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kouui/local-review/internal/review"
	"github.com/kouui/local-review/internal/testutil"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func setup(t *testing.T) *review.Repo {
	fx := testutil.Standard(t)
	repo, err := review.Open(fx.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

// watchOnce starts `watch --once`, runs act once it is watching, and returns its output.
func watchOnce(t *testing.T, repo *review.Repo, act func()) string {
	t.Helper()
	out := &syncBuf{}
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() { done <- Run(ctx, repo, out, true, 100*time.Millisecond) }()
	time.Sleep(300 * time.Millisecond)
	act()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watcher did not exit")
	}
	if ctx.Err() != nil {
		t.Fatal("watcher timed out instead of seeing the event")
	}
	return out.String()
}

func TestWakesOnASubmittedReview(t *testing.T) {
	repo := setup(t)
	if _, err := repo.AddComment(review.Data{"file": "Foo.kt", "side": "new", "line": 6, "body": "x"}); err != nil {
		t.Fatal(err)
	}
	var r *review.ReviewRecord
	out := watchOnce(t, repo, func() {
		var err error
		if r, err = repo.Submit(""); err != nil {
			t.Error(err)
		}
	})
	want := "local-review: review " + r.ID + " submitted with 1 comment(s) in " + repo.Root() + ". Run `local-review list`.\n"
	if out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
}

func TestWakesOnAReviewerReply(t *testing.T) {
	repo := setup(t)
	c, _ := repo.AddComment(review.Data{"file": "Foo.kt", "side": "new", "line": 6, "body": "why 42?"})
	repo.Submit("")
	repo.UpdateComment(c.ID, "reply", review.Data{"body": "first"})
	repo.Reply(c.ID, "done", review.Agent, false) // answered before watching: not waiting
	out := watchOnce(t, repo, func() {
		if _, err := repo.UpdateComment(c.ID, "reply", review.Data{"body": "go ahead"}); err != nil {
			t.Error(err)
		}
	})
	want := "local-review: reviewer replied on " + c.ID + " in " + repo.Root() + ". Run `local-review list`.\n"
	if out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
}

func TestWakesOnAChatMessageAndMarksItPickedUp(t *testing.T) {
	repo := setup(t)
	repo.AddChat(review.Data{"body": "before watching"})
	repo.PostAgentChat("answered", review.Agent, nil) // answered before watching: not waiting
	out := watchOnce(t, repo, func() {
		if !repo.Store.Watching() {
			t.Error("the watcher's heartbeat shows in the UI")
		}
		if st, _ := repo.Store.Load(); st.ChatWorking != nil {
			t.Error("chat_working set too early")
		}
		repo.AddChat(review.Data{"body": "why 42?"})
	})
	want := "local-review: reviewer sent 1 chat message(s) in " + repo.Root() + ". Run `local-review chat`.\n"
	if out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
	if st, _ := repo.Store.Load(); st.ChatWorking == nil {
		t.Fatal("picked up: the UI shows the agent working")
	}
	if repo.Store.Watching() {
		t.Fatal("the heartbeat goes when the watcher exits")
	}
}

func TestReportsEveryEventOfABatchInOrder(t *testing.T) {
	repo := setup(t)
	c, _ := repo.AddComment(review.Data{"body": "general"})
	repo.Submit("")
	repo.Reply(c.ID, "ok", review.Agent, false)
	out := watchOnce(t, repo, func() {
		repo.Store.Update(func(st *review.State) error {
			st.Comments[0].Replies = append(st.Comments[0].Replies, review.Reply{Author: review.Reviewer, Body: "b", At: review.Now()})
			st.Reviews = append(st.Reviews, review.ReviewRecord{ID: "rnew001", CommentCount: 2})
			st.Chat = append(st.Chat, &review.ChatMessage{ID: "m000001", Author: review.Reviewer, Body: "x"},
				&review.ChatMessage{ID: "m000002", Author: review.Reviewer, Body: "y"})
			return nil
		})
	})
	root := repo.Root()
	want := "local-review: review rnew001 submitted with 2 comment(s) in " + root + ". Run `local-review list`.\n" +
		"local-review: reviewer replied on " + c.ID + " in " + root + ". Run `local-review list`.\n" +
		"local-review: reviewer sent 2 chat message(s) in " + root + ". Run `local-review chat`.\n"
	if out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
}

// A version the watcher could not read is read again on the next poll, even when nothing else
// writes the state in the meantime.
func TestRetriesAVersionItCouldNotRead(t *testing.T) {
	repo := setup(t)
	path := repo.Store.StatePath()
	if _, err := repo.AddComment(review.Data{"file": "Foo.kt", "side": "new", "line": 6, "body": "x"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := repo.Submit("")
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, before, 0o666); err != nil { // the watcher starts before the submit
		t.Fatal(err)
	}
	out := watchOnce(t, repo, func() {
		// The submit lands unreadable at first (the watcher sees a new version and fails to
		// load it), then becomes readable without the version changing.
		if err := os.WriteFile(path, append(append([]byte{}, submitted...), "junk"...), 0o666); err != nil {
			t.Error(err)
		}
		fi, _ := os.Stat(path)
		time.Sleep(400 * time.Millisecond)
		if err := os.WriteFile(path, submitted, 0o666); err != nil {
			t.Error(err)
		}
		if err := os.Chtimes(path, fi.ModTime(), fi.ModTime()); err != nil {
			t.Error(err)
		}
	})
	want := "local-review: review " + r.ID + " submitted with 1 comment(s) in " + repo.Root() + ". Run `local-review list`.\n"
	if out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
}

// A review submitted between the watcher loading a chat message and marking the chat as picked
// up is still reported, without waiting for another write.
func TestReportsAReviewSubmittedWhileMarkingTheChat(t *testing.T) {
	repo := setup(t)
	if _, err := repo.AddComment(review.Data{"file": "Foo.kt", "side": "new", "line": 6, "body": "x"}); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	var r *review.ReviewRecord
	afterLoad = func() {
		once.Do(func() {
			var err error
			if r, err = repo.Submit(""); err != nil {
				t.Error(err)
			}
		})
	}
	t.Cleanup(func() { afterLoad = func() {} })
	out := &syncBuf{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, repo, out, false, 100*time.Millisecond) }()
	time.Sleep(300 * time.Millisecond)
	if _, err := repo.AddChat(review.Data{"body": "hello"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(out.String(), "submitted with") {
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	want := "local-review: reviewer sent 1 chat message(s) in " + repo.Root() + ". Run `local-review chat`.\n" +
		"local-review: review " + r.ID + " submitted with 1 comment(s) in " + repo.Root() + ". Run `local-review list`.\n"
	if got := out.String(); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// watchAtStart runs `watch --once` and expects it to report and exit without any write.
func watchAtStart(t *testing.T, repo *review.Repo) string {
	t.Helper()
	out := &syncBuf{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, repo, out, true, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Fatalf("watcher waited for an event instead of reporting what was waiting; got %q", out.String())
	}
	return out.String()
}

// What reached the reviewer's side while no watch ran (the gap between one `watch --once`
// exiting and the next starting) is reported at once. Drafts are still the reviewer's.
func TestReportsWhatIsWaitingAtStartAndExits(t *testing.T) {
	repo := setup(t)
	repo.AddComment(review.Data{"file": "Foo.kt", "side": "new", "line": 6, "body": "x"})
	repo.AddComment(review.Data{"body": "general"})
	repo.Submit("")
	repo.AddComment(review.Data{"body": "a draft"})
	repo.PostAgentChat("hello", review.Agent, nil)
	repo.AddChat(review.Data{"body": "one"})
	repo.AddChat(review.Data{"body": "two"})
	out := watchAtStart(t, repo)
	root := repo.Root()
	want := "local-review: 2 open review comment(s) waiting in " + root + ". Run `local-review list`.\n" +
		"local-review: 2 unanswered chat message(s) waiting in " + root + ". Run `local-review chat`.\n"
	if out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
	if st, _ := repo.Store.Load(); st.ChatWorking == nil {
		t.Fatal("picked up: the UI shows the agent working")
	}
}

func TestReportsAThreadReopenedByAReviewerReply(t *testing.T) {
	repo := setup(t)
	c, _ := repo.AddComment(review.Data{"body": "general"})
	repo.Submit("")
	repo.Reply(c.ID, "done", review.Agent, true)
	repo.UpdateComment(c.ID, "reply", review.Data{"body": "not quite"})
	want := "local-review: 1 open review comment(s) waiting in " + repo.Root() + ". Run `local-review list`.\n"
	if out := watchAtStart(t, repo); out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
}

// Once the agent has answered everything, a restarted watch waits for the reviewer, and the
// agent's own writes while it waits (a reply, a chat answer, `chat --working`) don't wake it.
func TestWaitsOnceEverythingIsAnswered(t *testing.T) {
	repo := setup(t)
	c, _ := repo.AddComment(review.Data{"body": "general"})
	repo.Submit("")
	repo.AddComment(review.Data{"body": "a draft"})
	repo.Reply(c.ID, "done", review.Agent, true)
	repo.AddChat(review.Data{"body": "why?"})
	repo.PostAgentChat("because", review.Agent, nil)
	out := watchOnce(t, repo, func() {
		repo.SetChatWorking()
		repo.PostAgentChat("one more thing", review.Agent, nil)
		repo.Reply(c.ID, "also this", review.Agent, true)
		time.Sleep(300 * time.Millisecond)
		repo.AddChat(review.Data{"body": "thanks"})
	})
	want := "local-review: reviewer sent 1 chat message(s) in " + repo.Root() + ". Run `local-review chat`.\n"
	if out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
}

// Without --once, what is waiting is reported once at the start; after that only new events are,
// and marking the waiting chat as picked up is not one.
func TestReportsWhatIsWaitingOnlyOnceWithoutOnce(t *testing.T) {
	repo := setup(t)
	c, _ := repo.AddComment(review.Data{"body": "general"})
	repo.Submit("")
	repo.AddChat(review.Data{"body": "hi"})
	out := &syncBuf{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, repo, out, false, 100*time.Millisecond) }()
	time.Sleep(400 * time.Millisecond)
	repo.UpdateComment(c.ID, "reply", review.Data{"body": "and?"})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(out.String(), "replied on") {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	root := repo.Root()
	want := "local-review: 1 open review comment(s) waiting in " + root + ". Run `local-review list`.\n" +
		"local-review: 1 unanswered chat message(s) waiting in " + root + ". Run `local-review chat`.\n" +
		"local-review: reviewer replied on " + c.ID + " in " + root + ". Run `local-review list`.\n"
	if got := out.String(); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// clean archives the answered chat and keeps what is unanswered: a waiting watch is not woken
// by it, and a watch started after it still hears about the messages that wait.
func TestCleanNeitherWakesTheWatchNorHidesWhatWaits(t *testing.T) {
	repo := setup(t)
	repo.AddChat(review.Data{"body": "why?"})
	repo.PostAgentChat("because", review.Agent, nil)
	out := watchOnce(t, repo, func() {
		if _, err := repo.Clean(review.CleanOptions{}); err != nil {
			t.Error(err)
		}
		time.Sleep(300 * time.Millisecond)
		repo.AddChat(review.Data{"body": "and now?"})
	})
	want := "local-review: reviewer sent 1 chat message(s) in " + repo.Root() + ". Run `local-review chat`.\n"
	if out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
	if _, err := repo.Clean(review.CleanOptions{}); err != nil {
		t.Fatal(err)
	}
	want = "local-review: 1 unanswered chat message(s) waiting in " + repo.Root() + ". Run `local-review chat`.\n"
	if out := watchAtStart(t, repo); out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
}
