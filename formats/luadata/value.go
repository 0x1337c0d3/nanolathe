package luadata

import (
	"math"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
)

// Kind identifies the runtime type of a Lua Value.
type Kind uint8

const (
	KindNil Kind = iota
	KindBool
	KindInt
	KindFloat
	KindString
	KindTable
	KindFunction
)

// String returns the Lua type name for k.
func (k Kind) String() string {
	switch k {
	case KindNil:
		return "nil"
	case KindBool:
		return "boolean"
	case KindInt, KindFloat:
		return "number"
	case KindString:
		return "string"
	case KindTable:
		return "table"
	case KindFunction:
		return "function"
	default:
		return "unknown"
	}
}

type luaFunc struct {
	name   string
	goFn   func(args []Value) ([]Value, error)
	params []string
	vararg bool
	body   *block
	env    *envFrame
	path   string
	src    []byte
}

// Value represents an immutable Lua value (with mutable *Table or function reference).
type Value struct {
	kind Kind
	b    bool
	i    int64
	f    float64
	s    string
	t    *Table
	fn   *luaFunc
}

// Nil returns the Lua nil value.
func Nil() Value { return Value{kind: KindNil} }

// Bool returns a Lua boolean value.
func Bool(v bool) Value { return Value{kind: KindBool, b: v} }

// Int64 returns a Lua integer value.
func Int64(v int64) Value { return Value{kind: KindInt, i: v} }

// Float64 returns a Lua floating-point number value.
func Float64(v float64) Value { return Value{kind: KindFloat, f: v} }

// String returns a Lua string value.
func String(v string) Value { return Value{kind: KindString, s: v} }

// TableValue wraps a *Table as a Value (returning Nil if t is nil).
func TableValue(t *Table) Value {
	if t == nil {
		return Nil()
	}
	return Value{kind: KindTable, t: t}
}

// GoFunc wraps a host Go function as a Lua callable Value for caller globals.
func GoFunc(fn func(args []Value) ([]Value, error)) Value {
	if fn == nil {
		return Nil()
	}
	return Value{kind: KindFunction, fn: &luaFunc{name: "go", goFn: fn}}
}

// Kind returns the runtime Kind of v.
func (v Value) Kind() Kind { return v.kind }

// IsNil reports whether v is Lua nil.
func (v Value) IsNil() bool { return v.kind == KindNil }

// Truthy returns Lua truthiness: false only for nil and boolean false.
func (v Value) Truthy() bool {
	if v.kind == KindNil {
		return false
	}
	if v.kind == KindBool {
		return v.b
	}
	return true
}

// AsBool extracts a strict Lua boolean value.
func (v Value) AsBool() (bool, bool) {
	if v.kind != KindBool {
		return false, false
	}
	return v.b, true
}

// AsFlag extracts a boolean or TDF-style truthy flag (bool, int!=0, float!=0,
// or string "true"/"false"/integer).
func (v Value) AsFlag() (bool, bool) {
	switch v.kind {
	case KindBool:
		return v.b, true
	case KindInt:
		return v.i != 0, true
	case KindFloat:
		if math.IsNaN(v.f) {
			return false, false
		}
		return v.f != 0, true
	case KindString:
		trimmed := strings.TrimSpace(v.s)
		folded := foldASCII(trimmed)
		if folded == "true" {
			return true, true
		}
		if folded == "false" {
			return false, true
		}
		if n, ok := parseDecimalIntPrefix(trimmed); ok {
			return n != 0, true
		}
		return false, false
	default:
		return false, false
	}
}

// AsInt64 extracts an exact int64 value from KindInt or an exact integer KindFloat.
func (v Value) AsInt64() (int64, bool) {
	switch v.kind {
	case KindInt:
		return v.i, true
	case KindFloat:
		return floatToExactInt64(v.f)
	default:
		return 0, false
	}
}

// AsInt32 extracts an exact int32 value if v fits in [math.MinInt32, math.MaxInt32].
func (v Value) AsInt32() (int32, bool) {
	n, ok := v.AsInt64()
	if !ok || n < math.MinInt32 || n > math.MaxInt32 {
		return 0, false
	}
	return int32(n), true
}

// AsFloat64 extracts a float64 from KindFloat or KindInt.
func (v Value) AsFloat64() (float64, bool) {
	switch v.kind {
	case KindFloat:
		return v.f, true
	case KindInt:
		return float64(v.i), true
	default:
		return 0, false
	}
}

// AsString extracts a string from KindString.
func (v Value) AsString() (string, bool) {
	if v.kind != KindString {
		return "", false
	}
	return v.s, true
}

// AsTable extracts a *Table from KindTable.
func (v Value) AsTable() (*Table, bool) {
	if v.kind != KindTable || v.t == nil {
		return nil, false
	}
	return v.t, true
}

// String formats v deterministically using Lua 5.4 tostring rules.
func (v Value) String() string {
	switch v.kind {
	case KindNil:
		return "nil"
	case KindBool:
		if v.b {
			return "true"
		}
		return "false"
	case KindInt:
		return strconv.FormatInt(v.i, 10)
	case KindFloat:
		return formatLuaFloat(v.f)
	case KindString:
		return v.s
	case KindTable:
		return "table"
	case KindFunction:
		return "function"
	default:
		return "unknown"
	}
}

func formatLuaFloat(f float64) string {
	if math.IsNaN(f) {
		return "nan"
	}
	if math.IsInf(f, 1) {
		return "inf"
	}
	if math.IsInf(f, -1) {
		return "-inf"
	}
	s := strconv.FormatFloat(f, 'g', 14, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}

func valuesEqual(a, b Value) bool {
	switch a.kind {
	case KindNil:
		return b.kind == KindNil
	case KindBool:
		return b.kind == KindBool && a.b == b.b
	case KindInt:
		switch b.kind {
		case KindInt:
			return a.i == b.i
		case KindFloat:
			c, ok := cmpIntFloat(a.i, b.f)
			return ok && c == 0
		default:
			return false
		}
	case KindFloat:
		switch b.kind {
		case KindFloat:
			return a.f == b.f
		case KindInt:
			c, ok := cmpIntFloat(b.i, a.f)
			return ok && c == 0
		default:
			return false
		}
	case KindString:
		return b.kind == KindString && a.s == b.s
	case KindTable:
		return b.kind == KindTable && a.t == b.t
	case KindFunction:
		return b.kind == KindFunction && a.fn == b.fn
	default:
		return false
	}
}

func foldASCII(value string) string {
	for i := 0; i < len(value); i++ {
		if value[i] >= 'A' && value[i] <= 'Z' {
			out := []byte(value)
			for j := i; j < len(out); j++ {
				if out[j] >= 'A' && out[j] <= 'Z' {
					out[j] += 'a' - 'A'
				}
			}
			return string(out)
		}
	}
	return value
}

func parseDecimalIntPrefix(s string) (int32, bool) {
	if s == "" {
		return 0, false
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0, false
	}
	n, err := strconv.ParseInt(s[:i], 10, 64)
	if err != nil {
		if s[0] == '-' {
			return math.MinInt32, true
		}
		return math.MaxInt32, true
	}
	if n > math.MaxInt32 {
		return math.MaxInt32, true
	}
	if n < math.MinInt32 {
		return math.MinInt32, true
	}
	return int32(n), true
}

// Keep numeric import used cleanly across value.go if needed.
var _ = numeric.TruncateFloat64ToInt64
