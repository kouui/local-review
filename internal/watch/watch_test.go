package watch

import (
	"bytes"
	"context"
	"os"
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
	repo.UpdateComment(c.ID, "reply", review.Data{"body": "first"}) // before watching: not an event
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
	repo.AddChat(review.Data{"body": "before watching"}) // not an event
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
