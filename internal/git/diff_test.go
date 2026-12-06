package git

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/kouui/local-review/internal/textutil"
)

// sample.json is what the Python version's parse_diff made of sample.diff (renames, binary
// files, a mode change, a missing final newline, quoted and non-UTF-8 paths and content).
func TestParseDiffMatchesPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/sample.diff")
	if err != nil {
		t.Fatal(err)
	}
	files := ParseDiff(textutil.DecodeUTF8(raw))
	for _, f := range files {
		f.Kind, f.Test = "", false
	}
	got, _ := json.Marshal(files)
	want, _ := os.ReadFile("testdata/sample.json")
	var g, w []map[string]any
	json.Unmarshal(got, &g)
	json.Unmarshal(want, &w)
	for _, f := range g { // kind/test are added by the caller, not parse_diff
		delete(f, "kind")
		delete(f, "test")
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestParseDiffOfNothing(t *testing.T) {
	if files := ParseDiff(""); files == nil || len(files) != 0 {
		t.Fatalf("got %v", files)
	}
}
