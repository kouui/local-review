package textutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// DecodeOne parses data as exactly one JSON value into v, like Python's json.loads: anything
// but whitespace after the value is an error. With useNumber, numbers decode as json.Number.
func DecodeOne(data []byte, v any, useNumber bool) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if useNumber {
		dec.UseNumber()
	}
	if err := dec.Decode(v); err != nil {
		return err
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("extra data after the JSON value at offset %d", dec.InputOffset())
	}
	return nil
}

// JSON encodes v compactly, without HTML escaping and with every non-ASCII character escaped
// as \uXXXX, like Python's json.dumps (ensure_ascii). ASCII-only output reads back the same
// whatever the reader's locale encoding is.
func JSON(v any) ([]byte, error) { return encode(v, "") }

// JSONIndent encodes v like JSON, indented by indent per level (json.dumps(v, indent=N)).
func JSONIndent(v any, indent string) ([]byte, error) { return encode(v, indent) }

func encode(v any, indent string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return asciiEscape(bytes.TrimSuffix(buf.Bytes(), []byte("\n"))), nil
}

// asciiEscape rewrites every non-ASCII rune in encoded JSON as a \u escape. Non-ASCII bytes can
// only occur inside strings, so no tokenizing is needed.
func asciiEscape(b []byte) []byte {
	ascii := true
	for _, c := range b {
		if c >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return b
	}
	out := make([]byte, 0, len(b)+64)
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		switch {
		case r < 0x80 && size == 1 && b[0] < 0x80:
			out = append(out, b[0])
		case r > 0xffff:
			r -= 0x10000
			out = fmt.Appendf(out, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		default:
			out = fmt.Appendf(out, `\u%04x`, r)
		}
		b = b[size:]
	}
	return out
}

// Field is a JSON object member that can be absent, null or set. Use it with `json:",omitzero"`
// where the Python version leaves a key out of some objects but writes null in others.
type Field[T any] struct {
	Present bool
	Value   *T
}

// Set returns a present field holding v.
func Set[T any](v T) Field[T] { return Field[T]{Present: true, Value: &v} }

// Null returns a present field holding null.
func Null[T any]() Field[T] { return Field[T]{Present: true} }

// IsZero reports an absent field, so omitzero leaves it out.
func (f Field[T]) IsZero() bool { return !f.Present }

// Get returns the value, or the zero value when absent or null.
func (f Field[T]) Get() T {
	if f.Value == nil {
		var zero T
		return zero
	}
	return *f.Value
}

func (f Field[T]) MarshalJSON() ([]byte, error) {
	if f.Value == nil {
		return []byte("null"), nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(*f.Value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func (f *Field[T]) UnmarshalJSON(b []byte) error {
	f.Present = true
	if string(bytes.TrimSpace(b)) == "null" {
		f.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	f.Value = &v
	return nil
}
