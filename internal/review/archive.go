package review

// Reading archive.json, for `list --archived` and the UI's archived view. Nothing here writes it:
// only clean does (see appendArchive).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/kouui/local-review/internal/anchor"
	"github.com/kouui/local-review/internal/textutil"
)

// ArchivedClean is what one clean archived: its threads, then the chat it archived in the order
// the messages were sent. Threads carry their archived_at; the chat's is the clean's.
type ArchivedClean struct {
	ArchivedAt string         `json:"archived_at"`
	Threads    []*Comment     `json:"threads"`
	Chat       []*ChatMessage `json:"chat"`
}

// Archive is archive.json as read: its entries as stored (those archived from a version 1 state
// converted to version 2, in memory only), and the same grouped by the clean that archived them,
// oldest first. Ids are unique within a worktree's state, not across cleans: an archived id may
// come back in a later clean, or be in use in state.json.
type Archive struct {
	Path    string
	Entries []json.RawMessage
	Cleans  []*ArchivedClean
}

// ReadArchive reads archive.json under the state's shared lock, which clean's write holds while
// it appends to it. A missing or empty file is an empty archive; a malformed one is an error.
func (r *Repo) ReadArchive() (*Archive, error) {
	path := r.Store.ArchivePath()
	a := &Archive{Path: path, Entries: []json.RawMessage{}, Cleans: []*ArchivedClean{}}
	unlock, err := lockFile(r.Store.LockPath(), false)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	unlock()
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return a, nil
	}
	fail := func(err error) (*Archive, error) { return nil, fmt.Errorf("cannot read %s: %v", path, err) }
	if err := textutil.DecodeOne(data, &a.Entries, false); err != nil {
		return fail(err)
	}
	if a.Entries == nil { // null
		return fail(errors.New("it is not a list of entries"))
	}
	var group *ArchivedClean
	for i, raw := range a.Entries {
		var head struct {
			Kind       *string `json:"kind"`
			ArchivedAt string  `json:"archived_at"`
		}
		if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) || json.Unmarshal(raw, &head) != nil {
			return fail(fmt.Errorf("entry %d is not an object with an archived_at", i+1))
		}
		var thread *Comment
		var msg *ChatMessage
		switch {
		case head.Kind == nil:
			out, _, err := migrateArchived(raw)
			if err != nil {
				return fail(fmt.Errorf("entry %d: %v", i+1, err))
			}
			a.Entries[i] = out
			thread = &Comment{}
			if err := checkThread(out); err != nil {
				return fail(fmt.Errorf("entry %d: %v", i+1, err))
			}
			if err := json.Unmarshal(out, thread); err != nil {
				return fail(fmt.Errorf("entry %d: %v", i+1, err))
			}
			thread.Annotation = archivedAnnotation(&thread.Location)
		case *head.Kind == "chat":
			msg = &ChatMessage{}
			if err := checkChat(raw); err != nil {
				return fail(fmt.Errorf("entry %d: %v", i+1, err))
			}
			if err := json.Unmarshal(raw, msg); err != nil {
				return fail(fmt.Errorf("entry %d: %v", i+1, err))
			}
			if ref := msg.Ref.Value; ref != nil {
				ref.Annotation = archivedAnnotation(&ref.Location)
			}
		default:
			return fail(fmt.Errorf("entry %d is of a kind this local-review doesn't know (%q); update local-review", i+1, *head.Kind))
		}
		// A clean appends its threads, then its chat, all with one archived_at: a thread after
		// chat, or another archived_at, is the next clean.
		if group == nil || head.ArchivedAt != group.ArchivedAt || (thread != nil && len(group.Chat) > 0) {
			group = &ArchivedClean{ArchivedAt: head.ArchivedAt, Threads: []*Comment{}, Chat: []*ChatMessage{}}
			a.Cleans = append(a.Cleans, group)
		}
		if thread != nil {
			group.Threads = append(group.Threads, thread)
		} else {
			group.Chat = append(group.Chat, msg)
		}
	}
	return a, nil
}

// checkThread and checkChat refuse an entry (a thread as version 2) that lacks a member
// docs/schema/archive-v2.schema.json requires, or has null where it allows none: json.Unmarshal
// would read either as a zero value, which list and the archived view then trip over (a lines
// selector without its before and after, say). Members of the wrong type Unmarshal refuses.
func checkThread(raw json.RawMessage) error {
	m, err := object(raw, "", "id", "status", "review_id?", "created_at", "author", "body", "replies", "target?",
		"selector?", "head", "archived_at")
	if err != nil {
		return err
	}
	var replies []json.RawMessage
	if err := json.Unmarshal(m["replies"], &replies); err != nil {
		return errors.New("its replies are not a list")
	}
	for _, r := range replies {
		if _, err := object(r, "reply", "author", "body", "at"); err != nil {
			return err
		}
	}
	return checkPlace(m)
}

func checkChat(raw json.RawMessage) error {
	m, err := object(raw, "", "kind", "id", "author", "body", "at", "archived_at")
	if err != nil {
		return err
	}
	if v, ok := m["suggestions"]; ok && isNull(v) {
		return errors.New("its suggestions are null")
	}
	if v, ok := m["ref"]; ok && !isNull(v) {
		ref, err := object(v, "ref", "target?", "selector?")
		if err != nil {
			return err
		}
		return checkPlace(ref)
	}
	return nil
}

// checkPlace checks a thread's or ref's target and selector: both null (general), or a target
// and a selector with the members its type needs.
func checkPlace(m map[string]json.RawMessage) error {
	if isNull(m["target"]) != isNull(m["selector"]) {
		return errors.New("it has a target without a selector, or a selector without a target")
	}
	if isNull(m["target"]) {
		return nil
	}
	if _, err := object(m["target"], "target", "path", "rev", "side?"); err != nil {
		return err
	}
	sel, err := object(m["selector"], "selector", "type")
	if err != nil {
		return err
	}
	var typ string
	if json.Unmarshal(sel["type"], &typ) != nil {
		return errors.New("its selector's type is not a string")
	}
	need, ok := map[string][]string{
		anchor.TypeLines:       {"line", "line_text", "before", "after"},
		anchor.TypeTextQuote:   {"exact", "prefix", "suffix", "position"},
		anchor.TypeHTMLElement: {"css", "tag", "text"},
		anchor.TypeFile:        {},
	}[typ]
	if !ok {
		return fmt.Errorf("its selector is of a type this local-review doesn't know (%q)", typ)
	}
	_, err = object(m["selector"], typ+" selector", need...)
	return err
}

// object decodes raw as a JSON object that has each of members, none of them null unless its
// name ends in "?". what names the object in errors ("" for the entry itself).
func object(raw json.RawMessage, what string, members ...string) (map[string]json.RawMessage, error) {
	it, its := "it", "its "
	if what != "" {
		it, its = "its "+what, "its "+what+"'s "
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, fmt.Errorf("%s is not an object", it)
	}
	for _, k := range members {
		name, nullable := strings.CutSuffix(k, "?")
		v, ok := m[name]
		if !ok {
			return nil, fmt.Errorf("%s%s is missing", its, name)
		}
		if !nullable && isNull(v) {
			return nil, fmt.Errorf("%s%s is null", its, name)
		}
	}
	return m, nil
}

func isNull(v json.RawMessage) bool { return string(bytes.TrimSpace(v)) == "null" }

// archivedAnnotation is where an archived location was when it was made: archived threads are
// history, not anchored to the files as they are now. Like annotate, it leaves out what the
// location keeps of a file that is never shown (see redact).
func archivedAnnotation(loc *Location) *Annotation {
	loc.redact()
	ann := &Annotation{}
	if loc.Type() == anchor.TypeLines && loc.Selector.Anchor != nil {
		a := loc.Selector.Anchor
		ann.CurrentStart, ann.CurrentLine = ip(a.Line-a.Lines()+1), ip(a.Line)
	}
	return ann
}

// dateLabel is a stored timestamp as local "2006-01-02 15:04".
func dateLabel(iso string) string {
	if t, err := time.Parse(time.RFC3339, iso); err == nil {
		return t.Local().Format("2006-01-02 15:04")
	}
	if t, err := time.ParseInLocation("2006-01-02T15:04:05", iso, time.Local); err == nil {
		return t.Format("2006-01-02 15:04")
	}
	return iso
}

// ListArchived prints archive.json: with JSON its entries as stored (see
// docs/schema/archive-v2.schema.json), otherwise each clean's threads and chat, oldest clean
// first, like list and chat print them. It never writes the archive.
func (r *Repo) ListArchived(w io.Writer, asJSON bool) error {
	a, err := r.ReadArchive()
	if err != nil {
		return err
	}
	if asJSON {
		out, err := textutil.JSONIndent(a.Entries, "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(w, string(out))
		return nil
	}
	if len(a.Cleans) == 0 {
		fmt.Fprintf(w, "Nothing archived yet: `local-review clean` archives resolved threads and answered chat to %s.\n", a.Path)
		return nil
	}
	threads, chat := 0, 0
	for _, g := range a.Cleans {
		threads += len(g.Threads)
		chat += len(g.Chat)
	}
	fmt.Fprintf(w, "# Archive of %s: %d thread(s), %d chat message(s) from %d clean(s), oldest first\n\n",
		r.Root(), threads, chat, len(a.Cleans))
	fmt.Fprint(w, "Read-only: `local-review clean` archived these; they can't be answered any more.\n\n")
	for _, g := range a.Cleans {
		fmt.Fprintf(w, "## Archived %s · %d thread(s), %d chat message(s)\n\n", g.ArchivedAt, len(g.Threads), len(g.Chat))
		for _, c := range g.Threads {
			fmt.Fprintf(w, "### %s · %s · %s\n\n", c.ID, c.Status, c.Describe())
			if ex := r.excerpt(&c.Location, c.Branch.Get(), nil); ex != "" {
				fmt.Fprintf(w, "```\n%s\n```\n\n", ex)
			}
			fmt.Fprintf(w, "**%s:** %s\n\n", c.Author, c.Body)
			for _, rp := range c.Replies {
				fmt.Fprintf(w, "**%s:** %s\n\n", rp.Author, rp.Body)
			}
		}
		for _, m := range g.Chat {
			about := ""
			if ref := m.Ref.Value; ref != nil {
				branch := ref.Branch.Get()
				if !ref.Branch.Present {
					branch = m.Branch.Get()
				}
				about = " about " + describe(&ref.Location, branch, ref.Annotation)
			} else if b := m.Branch.Get(); b != "" {
				about = " [" + b + "]"
			}
			fmt.Fprintf(w, "### chat · %s · %s · %s%s\n\n", m.Author, m.ID, dateLabel(m.At), about)
			if ref := m.Ref.Value; ref != nil {
				branch := ref.Branch.Get()
				if !ref.Branch.Present {
					branch = m.Branch.Get()
				}
				if ex := r.excerpt(&ref.Location, branch, nil); ex != "" {
					fmt.Fprintf(w, "```\n%s\n```\n\n", ex)
				}
			}
			fmt.Fprint(w, m.Body+"\n\n")
			if m.Suggestions != nil && len(*m.Suggestions) > 0 {
				fmt.Fprintf(w, "Suggested follow-ups: %s\n\n", strings.Join(*m.Suggestions, " | "))
			}
		}
	}
	return nil
}
