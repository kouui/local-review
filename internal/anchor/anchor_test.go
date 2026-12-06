package anchor

import (
	"reflect"
	"testing"
)

func TestGenericLineNeedsContext(t *testing.T) {
	if got := Locate([]string{"x", "}", "y"}, &Anchor{Line: 2, LineText: "}", Before: []string{"a"}, After: []string{"b"}}); got != 0 {
		t.Fatalf("got %d", got)
	}
	if got := Locate([]string{"a", "}", "b"}, &Anchor{Line: 9, LineText: "}", Before: []string{"a"}, After: []string{"b"}}); got != 2 {
		t.Fatalf("got %d", got)
	}
}

func TestLocatePrefersContextThenNearness(t *testing.T) {
	lines := []string{"x = 1", "a", "x = 1", "b", "x = 1  "}
	if got := Locate(lines, &Anchor{Line: 1, LineText: "x = 1", Before: []string{"a"}, After: []string{"b"}}); got != 3 {
		t.Fatalf("context: got %d", got)
	}
	if got := Locate(lines, &Anchor{Line: 5, LineText: "x = 1", Before: []string{}, After: []string{}}); got != 5 {
		t.Fatalf("nearness and trailing whitespace: got %d", got)
	}
}

func TestAtStoresContextAndRange(t *testing.T) {
	lines := []string{"1", "2", "3", "4", "5", "6", "7", "8"}
	a, err := At(lines, true, "f", 4, 5)
	if err != nil {
		t.Fatal(err)
	}
	want := &Anchor{Line: 5, LineText: "5", Before: []string{"2", "3", "4"}, After: []string{"6", "7", "8"}, Span: 2, RangeText: []string{"4", "5"}}
	if !reflect.DeepEqual(a, want) {
		t.Fatalf("got %+v", a)
	}
	if a, _ := At(lines, true, "f", 1, 1); len(a.Before) != 0 || a.Before == nil || a.Lines() != 1 {
		t.Fatalf("got %+v", a)
	}
	for _, c := range [][2]int{{1, 9}, {1, 0}, {6, 5}, {0, 5}} {
		if _, err := At(lines, true, "f", c[0], c[1]); err == nil {
			t.Fatalf("accepted %v", c)
		}
	}
	if _, err := At(nil, false, "f", 1, 1); err == nil || err.Error() != "f:1 does not exist" {
		t.Fatalf("got %v", err)
	}
}
