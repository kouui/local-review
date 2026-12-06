// Package anchor ties a comment to a place in a file, so it can follow the file when it is
// edited. A Selector says what the place is: a line or range of lines (an Anchor, found again by
// its text and surrounding context), a quoted piece of text (a Quote), an element of an HTML page
// (an Element, see html.go), or the whole file.
package anchor

import (
	"fmt"
	"strings"

	"github.com/kouui/local-review/internal/textutil"
)

// ContextLines is how many lines either side of the anchored line are stored with it.
const ContextLines = 3

// Anchor is the stored position of a comment: its last line, that line's text, the context
// around it and, for a range, how many lines it spans and their text.
type Anchor struct {
	Line      int      `json:"line"`
	LineText  string   `json:"line_text"`
	Before    []string `json:"before"`
	After     []string `json:"after"`
	Span      int      `json:"span,omitempty"`
	RangeText []string `json:"range_text,omitempty"`
}

// Lines is how many lines the anchor covers, ending on Line; 1 for single-line anchors.
func (a *Anchor) Lines() int {
	if a == nil || a.Span == 0 {
		return 1
	}
	return a.Span
}

// At builds the anchor for lines start..line (1-based) of a file. path is only used in errors.
func At(lines []string, ok bool, path string, start, line int) (*Anchor, error) {
	if !ok || line < 1 || line > len(lines) {
		return nil, fmt.Errorf("%s:%d does not exist", path, line)
	}
	if start < 1 || start > line {
		return nil, fmt.Errorf("start_line %d must be between 1 and line %d", start, line)
	}
	i := line - 1
	a := &Anchor{
		Line:     line,
		LineText: lines[i],
		Before:   append([]string{}, lines[max(0, i-ContextLines):i]...),
		After:    append([]string{}, lines[i+1:min(len(lines), i+1+ContextLines)]...),
	}
	if start < line {
		a.Span = line - start + 1
		a.RangeText = append([]string{}, lines[start-1:line]...)
	}
	return a, nil
}

// Locate finds the anchored line in (possibly edited) file content. It returns the 1-based line,
// or 0 when the line is gone.
func Locate(lines []string, a *Anchor) int {
	target := textutil.Rstrip(a.LineText)
	type key struct{ score, dist int }
	best, bestLine := key{}, 0
	for i, text := range lines {
		if textutil.Rstrip(text) != target {
			continue
		}
		score := 0
		for k := range a.Before {
			b := a.Before[len(a.Before)-1-k]
			if j := i - 1 - k; j >= 0 && textutil.Rstrip(lines[j]) == textutil.Rstrip(b) {
				score++
			}
		}
		for k, after := range a.After {
			if j := i + 1 + k; j < len(lines) && textutil.Rstrip(lines[j]) == textutil.Rstrip(after) {
				score++
			}
		}
		k := key{score, -abs(i + 1 - a.Line)}
		if bestLine == 0 || k.score > best.score || (k.score == best.score && k.dist > best.dist) {
			best, bestLine = k, i+1
		}
	}
	if bestLine == 0 {
		return 0
	}
	// Short/blank lines like "}" occur everywhere; without any matching context we can't trust the match.
	if len([]rune(strings.TrimFunc(target, textutil.IsSpace))) <= 3 && best.score == 0 && (len(a.Before) > 0 || len(a.After) > 0) {
		return 0
	}
	return bestLine
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
