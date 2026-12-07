package git

import (
	"crypto/sha1"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// NullInt is an int that encodes as null when unset.
type NullInt struct {
	V     int
	Valid bool
}

func (n NullInt) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}
	return strconv.AppendInt(nil, int64(n.V), 10), nil
}

func (n *NullInt) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*n = NullInt{}
		return nil
	}
	v, err := strconv.Atoi(string(b))
	*n = NullInt{V: v, Valid: err == nil}
	return err
}

// Line is one line of a hunk: t is "add", "del" or "ctx"; o and n are its old and new line numbers.
type Line struct {
	T string  `json:"t"`
	O NullInt `json:"o"`
	N NullInt `json:"n"`
	S string  `json:"s"`
}

// Hunk is one @@ section of a file's diff.
type Hunk struct {
	Header  string `json:"header"`
	Section string `json:"section"`
	Lines   []Line `json:"lines"`
}

// FileDiff is one file of a diff, as the UI shows it.
type FileDiff struct {
	OldPath   *string `json:"old_path"`
	NewPath   *string `json:"new_path"`
	Status    string  `json:"status"`
	Binary    bool    `json:"binary"`
	Hunks     []*Hunk `json:"hunks"`
	Additions int     `json:"additions"`
	Deletions int     `json:"deletions"`
	Hash      string  `json:"hash"`
	Path      *string `json:"path"`
	Kind      string  `json:"kind"`
	Test      bool    `json:"test"`
	// Secret is set for a secret-looking file, whose lines are left out (Hunks is empty).
	Secret bool `json:"secret,omitempty"`
}

var hunkRE = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)$`)

func stripPath(p string) *string {
	p = strings.TrimRight(p, "\t")
	if strings.HasPrefix(p, `"`) && strings.HasSuffix(p, `"`) {
		if len(p) >= 2 {
			p = p[1 : len(p)-1]
		} else {
			p = ""
		}
	}
	if p == "/dev/null" {
		return nil
	}
	if strings.HasPrefix(p, "a/") || strings.HasPrefix(p, "b/") {
		p = p[2:]
	}
	return &p
}

func str(s string) *string { return &s }

// ParseDiff parses `git diff` output (with a/ and b/ prefixes) into files and hunks.
func ParseDiff(text string) []*FileDiff {
	var files []*FileDiff
	var cur *FileDiff
	var raw []string
	orem, nrem, o, n := 0, 0, 0, 0

	finish := func() {
		if cur == nil {
			return
		}
		sum := sha1.Sum([]byte(strings.Join(raw, "\n")))
		cur.Hash = hex.EncodeToString(sum[:])[:16]
		if cur.NewPath != nil && *cur.NewPath != "" {
			cur.Path = cur.NewPath
		} else {
			cur.Path = cur.OldPath
		}
	}

	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "diff --git ") && orem <= 0 && nrem <= 0 {
			finish()
			raw = nil
			cur = &FileDiff{Status: "modified", Hunks: []*Hunk{}}
			files = append(files, cur)
			rest := line[len("diff --git "):]
			// Unambiguous when both sides are the same path (the common case, even with spaces).
			plen := (len(rest) - 5) / 2
			if len(rest) >= 5 && strings.HasPrefix(rest, "a/") && 5+plen <= len(rest) &&
				rest[2:2+plen] == rest[5+plen:] && rest[2+plen:5+plen] == " b/" {
				cur.OldPath, cur.NewPath = str(rest[2:2+plen]), str(rest[2:2+plen])
			}
			raw = append(raw, line)
			continue
		}
		if cur == nil {
			continue
		}
		raw = append(raw, line)
		if orem > 0 || nrem > 0 {
			tag, body := "", ""
			if line != "" {
				_, size := utf8.DecodeRuneInString(line)
				tag, body = line[:size], line[size:]
			}
			h := cur.Hunks[len(cur.Hunks)-1]
			switch tag {
			case "+":
				h.Lines = append(h.Lines, Line{T: "add", N: NullInt{n, true}, S: body})
				n++
				nrem--
				cur.Additions++
			case "-":
				h.Lines = append(h.Lines, Line{T: "del", O: NullInt{o, true}, S: body})
				o++
				orem--
				cur.Deletions++
			case `\`:
			default:
				h.Lines = append(h.Lines, Line{T: "ctx", O: NullInt{o, true}, N: NullInt{n, true}, S: body})
				o++
				n++
				orem--
				nrem--
			}
			continue
		}
		if m := hunkRE.FindStringSubmatch(line); m != nil {
			o, _ = strconv.Atoi(m[1])
			orem = 1
			if m[2] != "" {
				orem, _ = strconv.Atoi(m[2])
			}
			n, _ = strconv.Atoi(m[3])
			nrem = 1
			if m[4] != "" {
				nrem, _ = strconv.Atoi(m[4])
			}
			cur.Hunks = append(cur.Hunks, &Hunk{Header: line, Section: m[5], Lines: []Line{}})
		} else if strings.HasPrefix(line, "--- ") {
			cur.OldPath = stripPath(line[4:])
		} else if strings.HasPrefix(line, "+++ ") {
			cur.NewPath = stripPath(line[4:])
		} else if strings.HasPrefix(line, "new file mode") {
			cur.Status = "added"
		} else if strings.HasPrefix(line, "deleted file mode") {
			cur.Status = "deleted"
		} else if strings.HasPrefix(line, "rename from ") {
			cur.Status = "renamed"
			cur.OldPath = str(line[len("rename from "):])
		} else if strings.HasPrefix(line, "rename to ") {
			cur.NewPath = str(line[len("rename to "):])
		} else if strings.HasPrefix(line, "Binary files ") || strings.HasPrefix(line, "GIT binary patch") {
			cur.Binary = true
		}
	}
	finish()
	for _, f := range files {
		switch f.Status {
		case "added":
			f.OldPath = nil
		case "deleted":
			f.NewPath = nil
			f.Path = f.OldPath
		}
	}
	if files == nil {
		files = []*FileDiff{}
	}
	return files
}
