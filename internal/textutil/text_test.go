package textutil

import (
	"reflect"
	"testing"
)

func runes(s string) []rune { return []rune(s) }

func TestDecodeUTF8MatchesPythonReplace(t *testing.T) {
	const R = 0xfffd
	cases := []struct {
		in   string
		want []rune
	}{
		{"a\xffb", []rune{'a', R, 'b'}},
		{"\xe2\x82A", []rune{R, 'A'}},
		{"\xf0\x80", []rune{R, R}},
		{"\xed\xa0\x80", []rune{R, R, R}},
		{"\xe2\x82", []rune{R}},
		{"\xc3\xa9", []rune{0xe9}},
		{"\xf4\x90\x80\x80", []rune{R, R, R, R}},
		{"\xc0\xaf", []rune{R, R}},
	}
	for _, c := range cases {
		if got := runes(DecodeUTF8([]byte(c.in))); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %x, want %x", c.in, got, c.want)
		}
	}
}

func TestStripUsesPythonWhitespace(t *testing.T) {
	if got := Strip("\x1c  x 　\x1f"); got != "x" {
		t.Fatalf("got %q", got)
	}
	if got := Fields(" a\x1eb  c "); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("got %q", got)
	}
	if got := SplitLines("a\n\nb\n"); !reflect.DeepEqual(got, []string{"a", "", "b"}) {
		t.Fatalf("got %q", got)
	}
	if got := Prefix("héllo", 2); got != "hé" {
		t.Fatalf("got %q", got)
	}
}

func TestJSONIsASCIIWithoutHTMLEscapes(t *testing.T) {
	b, err := JSON(map[string]any{"s": "é<>&\U0001F642 ", "f": Null[string](), "g": Set("x")})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"f":null,"g":"x","s":"` + "\\u00e9<>&\\ud83d\\ude42\\u2028" + `"}`
	if string(b) != want {
		t.Fatalf("got %s\nwant %s", b, want)
	}
	type obj struct {
		A Field[string] `json:"a,omitzero"`
	}
	if b, _ := JSON(obj{}); string(b) != "{}" {
		t.Fatalf("absent field encoded: %s", b)
	}
}

func TestRepr(t *testing.T) {
	for in, want := range map[string]string{"abc": "'abc'", "it's": `"it's"`, "a\nb": `'a\nb'`, `x"'`: `'x"\''`} {
		if got := Repr(in); got != want {
			t.Errorf("Repr(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestDecodeOneRefusesTrailingData(t *testing.T) {
	var v any
	for _, ok := range []string{`{"a":1}`, "{\"a\":1}\n  \t", ` [1,2] `} {
		if err := DecodeOne([]byte(ok), &v, false); err != nil {
			t.Errorf("DecodeOne(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{`{"a":1}garbage`, `{"a":1}{"b":2}`, `{"a":1} 1`, `{"a":`, ``} {
		if err := DecodeOne([]byte(bad), &v, false); err == nil {
			t.Errorf("DecodeOne(%q) accepted it", bad)
		}
	}
}
