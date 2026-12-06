package kinds

import (
	"regexp"
	"strings"
	"sync"
)

var (
	globMu    sync.Mutex
	globCache = map[string]*regexp.Regexp{}
)

// fnmatch reports whether name matches the shell glob pat, as Python's fnmatch.fnmatchcase
// does: `*` matches anything (slashes included), `?` one character, `[...]` a set (`[!...]`
// negated), and an unclosed `[` is literal.
func fnmatch(name, pat string) bool {
	globMu.Lock()
	re, ok := globCache[pat]
	if !ok {
		re, _ = regexp.Compile(translate(pat)) // nil (never matches) if the set is malformed
		globCache[pat] = re
	}
	globMu.Unlock()
	return re != nil && re.MatchString(name)
}

// translate is a port of Python's fnmatch.translate.
func translate(pat string) string {
	p := []rune(pat)
	n := len(p)
	var res strings.Builder
	res.WriteString(`^(?s:`)
	for i := 0; i < n; {
		c := p[i]
		i++
		switch c {
		case '*':
			for i < n && p[i] == '*' {
				i++
			}
			res.WriteString(`.*`)
		case '?':
			res.WriteString(`.`)
		case '[':
			j := i
			if j < n && p[j] == '!' {
				j++
			}
			if j < n && p[j] == ']' {
				j++
			}
			for j < n && p[j] != ']' {
				j++
			}
			if j >= n {
				res.WriteString(`\[`)
				continue
			}
			stuff := string(p[i:j])
			if !strings.Contains(stuff, "-") {
				stuff = strings.ReplaceAll(stuff, `\`, `\\`)
			} else {
				var chunks []string
				k := i + 1
				if p[i] == '!' {
					k = i + 2
				}
				for {
					idx := -1
					for q := k; q < j; q++ {
						if p[q] == '-' {
							idx = q
							break
						}
					}
					if idx < 0 {
						break
					}
					chunks = append(chunks, string(p[i:idx]))
					i = idx + 1
					k = idx + 3
				}
				if chunk := string(p[i:j]); chunk != "" {
					chunks = append(chunks, chunk)
				} else if len(chunks) > 0 {
					chunks[len(chunks)-1] += "-"
				}
				// Remove empty ranges.
				for k := len(chunks) - 1; k > 0; k-- {
					prev, next := []rune(chunks[k-1]), []rune(chunks[k])
					if len(prev) > 0 && len(next) > 0 && prev[len(prev)-1] > next[0] {
						chunks[k-1] = string(prev[:len(prev)-1]) + string(next[1:])
						chunks = append(chunks[:k], chunks[k+1:]...)
					}
				}
				for k, s := range chunks {
					chunks[k] = strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), "-", `\-`)
				}
				stuff = strings.Join(chunks, "-")
			}
			for _, op := range []string{"&", "~", "|"} {
				stuff = strings.ReplaceAll(stuff, op, `\`+op)
			}
			i = j + 1
			switch {
			case stuff == "":
				res.WriteString(`[^\x00-\x{10FFFF}]`) // never matches
			case stuff == "!":
				res.WriteString(`.`)
			default:
				if stuff[0] == '!' {
					stuff = "^" + stuff[1:]
				} else if stuff[0] == '^' || stuff[0] == '[' {
					stuff = `\` + stuff
				}
				res.WriteString("[" + escapeClass(stuff) + "]")
			}
		default:
			res.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	res.WriteString(`)\z`)
	return res.String()
}

// escapeClass escapes a literal `[` inside a set, which Go's regexp reads as the start of a
// character class name like [:alpha:].
func escapeClass(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for k, r := range rs {
		if r == '[' && (k == 0 || rs[k-1] != '\\') {
			b.WriteString(`\[`)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
