package review

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/kouui/local-review/internal/textutil"
)

// Data is a decoded JSON request body (numbers as json.Number). Its accessors follow the
// Python version's `data.get(key) or default` rules: null, "", 0, false, [] and {} all count
// as missing.
type Data map[string]any

// DecodeData parses a JSON object request body; an empty body is {}.
func DecodeData(body []byte) (Data, error) {
	if len(strings.TrimSpace(string(body))) == 0 {
		return Data{}, nil
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("invalid JSON: %v", err)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("request body must be a JSON object")
	}
	return Data(m), nil
}

// Truthy is Python's truth test for a decoded JSON value.
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case json.Number:
		f, err := x.Float64()
		return err != nil || f != 0
	case float64:
		return x != 0
	case int:
		return x != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

// Str is `data.get(key) or ""` for a string member.
func (d Data) Str(key string) (string, error) {
	v := d[key]
	if !Truthy(v) {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", key)
	}
	return s, nil
}

// Obj is a nested object member, or nil when missing.
func (d Data) Obj(key string) (Data, error) {
	v := d[key]
	if !Truthy(v) {
		return nil, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an object", key)
	}
	return Data(m), nil
}

func pyTypeName(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case []any:
		return "list"
	case map[string]any:
		return "dict"
	}
	return fmt.Sprintf("%T", v)
}

// PyInt converts a value the way Python's int() does.
func PyInt(v any) (int, error) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	case json.Number:
		if i, err := strconv.Atoi(string(x)); err == nil {
			return i, nil
		}
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil || math.IsInf(f, 0) {
			return 0, fmt.Errorf("cannot convert float infinity to integer")
		}
		return clampInt(new(big.Float).SetFloat64(math.Trunc(f))), nil
	case float64:
		return int(math.Trunc(x)), nil
	case int:
		return x, nil
	case string:
		return ParseIntString(x)
	}
	return 0, fmt.Errorf("int() argument must be a string, a bytes-like object or a real number, not '%s'", pyTypeName(v))
}

// ParseIntString is int(s) for a string: surrounding whitespace, a sign and single underscores
// between digits are allowed. Values beyond the int range saturate.
func ParseIntString(s string) (int, error) {
	bad := fmt.Errorf("invalid literal for int() with base 10: %s", textutil.Repr(s))
	t := textutil.Strip(s)
	neg := false
	if t != "" && (t[0] == '+' || t[0] == '-') {
		neg = t[0] == '-'
		t = t[1:]
	}
	if t == "" || t[0] == '_' || t[len(t)-1] == '_' || strings.Contains(t, "__") {
		return 0, bad
	}
	t = strings.ReplaceAll(t, "_", "")
	for _, c := range t {
		if c < '0' || c > '9' {
			return 0, bad
		}
	}
	n, _ := new(big.Int).SetString(t, 10)
	if neg {
		n.Neg(n)
	}
	return clampInt(new(big.Float).SetInt(n)), nil
}

func clampInt(f *big.Float) int {
	if f.Cmp(big.NewFloat(math.MaxInt32)) > 0 {
		return math.MaxInt32
	}
	if f.Cmp(big.NewFloat(math.MinInt32)) < 0 {
		return math.MinInt32
	}
	i, _ := f.Int64()
	return int(i)
}
