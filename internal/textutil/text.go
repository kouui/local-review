// Package textutil has the small string rules the review state and CLI output depend on. They
// follow the Python version (str.strip, str.split, utf-8 "replace" decoding, json.dumps) so that
// state files, anchors and printed output stay identical between the two.
package textutil

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// IsSpace reports whether r is whitespace as Python's str.isspace defines it: Unicode white
// space plus the ASCII separators U+001C..U+001F.
func IsSpace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

// Strip trims leading and trailing whitespace (Python str.strip()).
func Strip(s string) string { return strings.TrimFunc(s, IsSpace) }

// Rstrip trims trailing whitespace (Python str.rstrip()).
func Rstrip(s string) string { return strings.TrimRightFunc(s, IsSpace) }

// Fields splits on runs of whitespace (Python str.split()).
func Fields(s string) []string { return strings.FieldsFunc(s, IsSpace) }

// Prefix returns the first n characters of s (Python s[:n]).
func Prefix(s string, n int) string {
	i := 0
	for k := range s {
		if i == n {
			return s[:k]
		}
		i++
	}
	return s
}

// SplitLines splits file content into lines: on "\n" only, without a final empty line.
func SplitLines(text string) []string {
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// DecodeUTF8 decodes bytes as UTF-8, replacing each maximal invalid subsequence with U+FFFD the
// way Python's bytes.decode("utf-8", errors="replace") does.
func DecodeUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	sb.Grow(len(b) + 16)
	n := len(b)
	for i := 0; i < n; {
		b0 := b[i]
		if b0 < 0x80 {
			sb.WriteByte(b0)
			i++
			continue
		}
		need, lo, hi := 0, byte(0x80), byte(0xBF)
		switch {
		case b0 >= 0xC2 && b0 <= 0xDF:
			need = 1
		case b0 == 0xE0:
			need, lo = 2, 0xA0
		case (b0 >= 0xE1 && b0 <= 0xEC) || b0 == 0xEE || b0 == 0xEF:
			need = 2
		case b0 == 0xED:
			need, hi = 2, 0x9F
		case b0 == 0xF0:
			need, lo = 3, 0x90
		case b0 >= 0xF1 && b0 <= 0xF3:
			need = 3
		case b0 == 0xF4:
			need, hi = 3, 0x8F
		default:
			sb.WriteRune(utf8.RuneError)
			i++
			continue
		}
		j := i + 1
		for k := 0; k < need && j < n; k++ {
			c := b[j]
			if k == 0 {
				if c < lo || c > hi {
					break
				}
			} else if c < 0x80 || c > 0xBF {
				break
			}
			j++
		}
		if j-i == need+1 {
			sb.Write(b[i:j])
		} else {
			sb.WriteRune(utf8.RuneError)
		}
		i = j
	}
	return sb.String()
}

// Repr quotes a string the way Python's repr() does, for error messages.
func Repr(s string) string {
	quote := byte('\'')
	if strings.ContainsRune(s, '\'') && !strings.ContainsRune(s, '"') {
		quote = '"'
	}
	var sb strings.Builder
	sb.WriteByte(quote)
	for _, r := range s {
		switch {
		case r == '\\':
			sb.WriteString(`\\`)
		case r == rune(quote):
			sb.WriteByte('\\')
			sb.WriteRune(r)
		case r == '\n':
			sb.WriteString(`\n`)
		case r == '\r':
			sb.WriteString(`\r`)
		case r == '\t':
			sb.WriteString(`\t`)
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			sb.WriteString(`\x`)
			sb.WriteString(hex2(int(r)))
		case !unicode.IsPrint(r) && r != ' ':
			if r <= 0xffff {
				sb.WriteString(`\u`)
				sb.WriteString(hex2(int(r>>8)) + hex2(int(r&0xff)))
			} else {
				sb.WriteString(`\U`)
				sb.WriteString(hex2(int(r>>24)) + hex2(int(r>>16&0xff)) + hex2(int(r>>8&0xff)) + hex2(int(r&0xff)))
			}
		default:
			sb.WriteRune(r)
		}
	}
	sb.WriteByte(quote)
	return sb.String()
}

func hex2(v int) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[v>>4&0xf], digits[v&0xf]})
}
