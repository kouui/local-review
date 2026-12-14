package git

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	"github.com/kouui/local-review/internal/textutil"
)

// Blobs reads files of one commit in a batch, through one `git cat-file --batch` for all of
// them, so reading many files doesn't start a few git processes for each as RevFile does. A
// Blobs is for one goroutine at a time, and must be closed.
type Blobs struct {
	r      *Repo
	commit string
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	stderr bytes.Buffer
	// skip is what is left unread of the last object's content (with the newline after it),
	// read past before the next one.
	skip int64
	// err is set once the batch has failed or been closed: every read after it fails with it.
	err error
}

var errClosed = errors.New("closed")

// Blobs starts reading files at a revision, verified and resolved to its commit first (so a
// caller can pass one straight from a request).
func (r *Repo) Blobs(rev string) (*Blobs, error) {
	sha := r.Rev(rev)
	if sha == "" {
		return nil, fmt.Errorf("%w: %s", ErrUnknownRev, rev)
	}
	b := &Blobs{r: r, commit: sha, cmd: command(r.Root, "cat-file", "--batch")}
	b.cmd.Stderr = &b.stderr
	in, err := b.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := b.cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err := b.cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, fmt.Errorf("git cat-file --batch failed: %w", err)
	}
	b.in, b.out = in, bufio.NewReaderSize(out, 64<<10)
	return b, nil
}

// File reads a file at the commit as RevFile does: the blob's size, and its content only when
// the size is at most limit (nil otherwise); ok is false when the commit has no such file
// (nothing there, or a folder or submodule). An error is the batch's own failure, and every
// read after it fails too (Err).
//
// cat-file reads one name a line, and drops a carriage return at the end of one: a path with a
// line break or carriage return in it can't be asked for that way, so it is read on its own,
// with RevFile.
func (b *Blobs) File(path string, limit int64) (data []byte, size int64, ok bool, err error) {
	if b.err != nil {
		return nil, 0, false, b.err
	}
	if strings.ContainsAny(path, "\n\r") {
		data, size, ok, err = b.r.RevFile(b.commit, path, limit)
		if err != nil {
			// RevFile's failure is this file's, as when every file is read that way.
			return nil, 0, false, nil
		}
		return data, size, ok, nil
	}
	data, size, ok, err = b.read(path, limit)
	if err != nil {
		// Its stderr is copied in until the process is waited for: read only once stopped.
		b.stop()
		b.err = fmt.Errorf("git cat-file --batch failed: %w %s", err, textutil.Strip(textutil.DecodeUTF8(b.stderr.Bytes())))
		return nil, 0, false, b.err
	}
	return data, size, ok, nil
}

func (b *Blobs) read(path string, limit int64) (data []byte, size int64, ok bool, err error) {
	if b.skip > 0 {
		if _, err := io.CopyN(io.Discard, b.out, b.skip); err != nil {
			return nil, 0, false, err
		}
		b.skip = 0
	}
	spec := b.commit + ":" + path
	if _, err := io.WriteString(b.in, spec+"\n"); err != nil {
		return nil, 0, false, err
	}
	line, err := b.out.ReadString('\n')
	if err != nil {
		return nil, 0, false, err
	}
	line = strings.TrimSuffix(line, "\n")
	// Nothing there: git says so with the name asked for.
	if line == spec+" missing" || line == spec+" ambiguous" {
		return nil, 0, false, nil
	}
	// Otherwise "<object id> <type> <size>", then the content and a newline.
	f := strings.Split(line, " ")
	if len(f) != 3 || !isObjectID(f[0]) {
		return nil, 0, false, fmt.Errorf("unexpected output %q for %q", line, spec)
	}
	if size, err = strconv.ParseInt(f[2], 10, 64); err != nil || size < 0 {
		return nil, 0, false, fmt.Errorf("unexpected output %q for %q", line, spec)
	}
	if f[1] != "blob" {
		b.skip = size + 1
		return nil, 0, false, nil
	}
	if size > limit {
		// Read past later, if anything else is read: not held in memory to be refused.
		b.skip = size + 1
		return nil, size, true, nil
	}
	data = make([]byte, size+1)
	if _, err := io.ReadFull(b.out, data); err != nil {
		return nil, 0, false, err
	}
	if data[size] != '\n' {
		return nil, 0, false, fmt.Errorf("no newline after %q", spec)
	}
	return data[:size], size, true, nil
}

func isObjectID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// Err is the batch's failure, or nil while it works (or once closed without failing).
func (b *Blobs) Err() error {
	if b.err == errClosed {
		return nil
	}
	return b.err
}

// Close stops the batch's git process, whatever it was doing, and waits for it to end.
func (b *Blobs) Close() error {
	if b.err == nil {
		b.err = errClosed
	}
	b.stop()
	return nil
}

func (b *Blobs) stop() {
	if b.cmd == nil {
		return
	}
	b.in.Close()
	// Killed rather than left to finish: it may be stuck writing a big object nobody reads.
	b.cmd.Process.Kill()
	b.cmd.Wait()
	b.cmd = nil
}
