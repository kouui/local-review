package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kouui/local-review/internal/textutil"
)

// OrphanMinAge is how old a snapshot must be before it can be pruned: another worktree may be
// mid-submit.
const OrphanMinAge = time.Hour

// SnapshotRef is a ref under refs/local-review/ (shared by all worktrees of a repository).
type SnapshotRef struct {
	Ref, ReviewID string
	Time          int64 // committer date, unix seconds
}

// SnapshotRefs lists every snapshot ref.
func (r *Repo) SnapshotRefs() ([]SnapshotRef, error) {
	out, err := r.Git.Run("for-each-ref", "--format=%(refname) %(committerdate:unix)", "refs/local-review/")
	if err != nil {
		return nil, err
	}
	var refs []SnapshotRef
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		ref, ts := line, ""
		if i := strings.LastIndex(line, " "); i >= 0 {
			ref, ts = line[:i], line[i+1:]
		}
		t, _ := strconv.ParseInt(ts, 10, 64)
		refs = append(refs, SnapshotRef{Ref: ref, ReviewID: ref[strings.LastIndex(ref, "/")+1:], Time: t})
	}
	return refs, nil
}

// referencedReviewIDs is the review ids still recorded in any worktree's state (the main
// checkout and linked worktrees).
func (r *Repo) referencedReviewIDs() (map[string]bool, error) {
	common, err := r.run1("rev-parse", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(r.Root(), common)
	}
	paths := []string{filepath.Join(common, "local-review", "state.json")}
	more, _ := filepath.Glob(filepath.Join(common, "worktrees", "*", "local-review", "state.json"))
	paths = append(paths, more...)
	ids := map[string]bool{}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var st struct {
			Reviews []struct {
				ID string `json:"id"`
			} `json:"reviews"`
		}
		if json.Unmarshal(data, &st) != nil {
			continue
		}
		for _, rv := range st.Reviews {
			ids[rv.ID] = true
		}
	}
	return ids, nil
}

// PruneOrphans deletes snapshot refs no worktree refers to anymore (e.g. the worktree was
// removed), once they are older than minAge. It returns the refs (that would be) removed.
func (r *Repo) PruneOrphans(dryRun bool, minAge time.Duration) ([]string, error) {
	keep, err := r.referencedReviewIDs()
	if err != nil {
		return nil, err
	}
	refs, err := r.SnapshotRefs()
	if err != nil {
		return nil, err
	}
	cutoff := float64(time.Now().UnixNano())/1e9 - minAge.Seconds()
	removed := []string{}
	for _, ref := range refs {
		if !keep[ref.ReviewID] && float64(ref.Time) <= cutoff {
			removed = append(removed, ref.Ref)
		}
	}
	if !dryRun {
		for _, ref := range removed {
			r.Git.Try("update-ref", "-d", ref)
		}
	}
	return removed, nil
}

// CleanOptions are clean's flags.
type CleanOptions struct {
	All, Force, DryRun bool
}

// Clean archives resolved threads (all threads with All) to archive.json, and the answered chat
// (all of it with All), drops every snapshot but the latest (all of them with All) and empties
// the trash of deleted files. It returns what to print.
//
// The answered chat is every message up to and including the agent's last one. The reviewer's
// messages after it are unanswered (see Unanswered): they stay, so what waits for the agent, and
// with it Waiting, watch and status --hook, is the same after a clean as before it. chat_working
// stays while they do, and goes with the chat it was about.
func (r *Repo) Clean(o CleanOptions) (string, error) {
	archivePath := r.Store.ArchivePath()
	var dropped []*Comment
	var dropReviews []ReviewRecord
	var chatDropped, chatKept []*ChatMessage
	body := func(st *State) error {
		dropIDs := map[string]bool{}
		if o.All {
			pending := 0
			for _, c := range st.Comments {
				if c.Status == "draft" || c.Status == "open" {
					pending++
				}
			}
			// An unanswered message is waiting for the agent just as an open comment is.
			unanswered := len(Unanswered(st.Chat))
			if (pending > 0 || unanswered > 0) && !o.Force {
				var what []string
				if pending > 0 {
					what = append(what, fmt.Sprintf("%d draft/open comment(s)", pending))
				}
				if unanswered > 0 {
					what = append(what, fmt.Sprintf("%d unanswered chat message(s)", unanswered))
				}
				return fmt.Errorf("%s would be discarded; pass --force to do it anyway", strings.Join(what, " and "))
			}
			for _, c := range st.Comments {
				dropIDs[c.ID] = true
			}
			dropReviews = append([]ReviewRecord{}, st.Reviews...)
			chatDropped, chatKept = st.Chat, []*ChatMessage{}
		} else {
			for _, c := range st.Comments {
				if c.Status == "resolved" {
					dropIDs[c.ID] = true
				}
			}
			// The latest snapshot stays so "Since last review" still works next session.
			if len(st.Reviews) > 0 {
				dropReviews = append([]ReviewRecord{}, st.Reviews[:len(st.Reviews)-1]...)
			}
			answered := len(st.Chat) - len(Unanswered(st.Chat))
			chatDropped, chatKept = st.Chat[:answered], st.Chat[answered:]
		}
		for _, c := range st.Comments {
			if dropIDs[c.ID] {
				dropped = append(dropped, c)
			}
		}
		if o.DryRun {
			return nil
		}
		if len(dropped) > 0 || len(chatDropped) > 0 {
			if err := appendArchive(archivePath, dropped, chatDropped); err != nil {
				return err
			}
		}
		dropRev := map[string]bool{}
		for _, rv := range dropReviews {
			r.Git.Try("update-ref", "-d", "refs/local-review/"+rv.ID)
			dropRev[rv.ID] = true
		}
		comments := []*Comment{}
		for _, c := range st.Comments {
			if !dropIDs[c.ID] {
				comments = append(comments, c)
			}
		}
		reviews := []ReviewRecord{}
		for _, rv := range st.Reviews {
			if !dropRev[rv.ID] {
				reviews = append(reviews, rv)
			}
		}
		st.Comments, st.Reviews = comments, reviews
		st.Chat = append([]*ChatMessage{}, chatKept...)
		if len(st.Chat) == 0 {
			st.ChatWorking = nil
		}
		return nil
	}
	var err error
	if o.DryRun {
		err = r.Store.Read(body)
	} else {
		err = r.Store.Update(body)
	}
	if err != nil {
		return "", err
	}
	orphans, err := r.PruneOrphans(o.DryRun, OrphanMinAge)
	if err != nil {
		return "", err
	}
	trashed, err := r.EmptyTrash(o.DryRun)
	if err != nil {
		return "", err
	}
	verb := "Removed"
	if o.DryRun {
		verb = "Would remove"
	}
	out := fmt.Sprintf("%s %d thread(s) (archived to %s), %d old snapshot(s), %d orphaned snapshot(s).",
		verb, len(dropped), archivePath, len(dropReviews), len(orphans))
	if len(chatDropped)+len(chatKept) > 0 {
		// Like the trash's, a line of its own, only when there is a chat.
		format := "\nArchived %d chat message(s), kept %d unanswered."
		if o.DryRun {
			format = "\nWould archive %d chat message(s), keep %d unanswered."
		}
		out += fmt.Sprintf(format, len(chatDropped), len(chatKept))
	}
	if trashed > 0 {
		// A line of its own, only when there was something in the trash: the first line reads as it always has.
		verb = "Emptied"
		if o.DryRun {
			verb = "Would empty"
		}
		out += fmt.Sprintf("\n%s the trash: %d deleted file(s) or folder(s) gone for good.", verb, trashed)
	}
	return out, nil
}

// archivedChat is a chat message as archive.json keeps it: as state.json has it (its ref
// without where it is now), marked "kind": "chat" (a comment's entry has no kind), with when
// it was archived. Its id, author and at keep the archived conversation in order.
type archivedChat struct {
	Kind string `json:"kind"`
	*ChatMessage
	ArchivedAt string `json:"archived_at"`
}

// appendArchive adds comments and chat messages to archive.json, in that order (archive.json is
// a list of entries; see docs/schema/archive-v2.schema.json). An archive that exists but can't
// be read is an error, never overwritten. Entries archived by a version 1 state are migrated to
// version 2 (see migrate.go) as the archive is rewritten, after a copy of it is kept in
// archive.v1.bak.json.
func appendArchive(path string, comments []*Comment, chat []*ChatMessage) error {
	archive := []json.RawMessage{}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return fmt.Errorf("cannot read %s (%v); fix or move it, then run clean again", path, err)
	default:
		if err := json.Unmarshal(data, &archive); err != nil {
			return fmt.Errorf("cannot read %s (%v); fix or move it, then run clean again", path, err)
		}
	}
	migrated := false
	for i, raw := range archive {
		out, ok, err := migrateArchived(raw)
		if err != nil {
			return fmt.Errorf("cannot read %s (%v); fix or move it, then run clean again", path, err)
		}
		if ok {
			archive[i], migrated = out, true
		}
	}
	if migrated {
		backup := strings.TrimSuffix(path, ".json") + ".v1.bak.json"
		if err := writeNew(backup, data); err != nil && !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("cannot back up %s before migrating it: %v", path, err)
		}
	}
	at := Now()
	for _, c := range comments {
		cc := *c
		cc.Annotation = nil
		cc.ArchivedAt = at
		raw, err := textutil.JSON(&cc)
		if err != nil {
			return err
		}
		archive = append(archive, raw)
	}
	for _, m := range chat {
		mm := *m
		if ref := mm.Ref.Value; ref != nil {
			rr := *ref
			rr.Annotation = nil
			mm.Ref.Value = &rr
		}
		raw, err := textutil.JSON(archivedChat{Kind: "chat", ChatMessage: &mm, ArchivedAt: at})
		if err != nil {
			return err
		}
		archive = append(archive, raw)
	}
	out, err := textutil.JSONIndent(archive, "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, out)
}
