package luadata

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
)

// --- Case-folded TDF/FBI-compatible accessors ---

// FoldedString looks up key case-insensitively (ASCII folding) in t.
func FoldedString(t *Table, key, def string) (string, bool) {
	entry, ok := t.GetFolded(key)
	if !ok || entry.Value.IsNil() {
		return def, false
	}
	switch entry.Value.kind {
	case KindString:
		return entry.Value.s, true
	case KindInt, KindFloat, KindBool:
		return entry.Value.String(), true
	default:
		return def, false
	}
}

// FoldedLanguageString tries `<language><key>` first, then `<key>`, matching
// TDF's LanguageString behavior.
func FoldedLanguageString(t *Table, language, key, def string) (string, bool) {
	if language != "" {
		if v, ok := FoldedString(t, language+key, ""); ok {
			return v, true
		}
	}
	return FoldedString(t, key, def)
}

// FoldedInt32 looks up key case-insensitively and narrows to int32 (returning
// def when absent, and 0 for unparsable text matching TDF IntValue).
func FoldedInt32(t *Table, key string, def int32) int32 {
	entry, ok := t.GetFolded(key)
	if !ok || entry.Value.IsNil() {
		return def
	}
	switch entry.Value.kind {
	case KindInt:
		if entry.Value.i > math.MaxInt32 {
			return math.MaxInt32
		}
		if entry.Value.i < math.MinInt32 {
			return math.MinInt32
		}
		return int32(entry.Value.i)
	case KindFloat:
		return numeric.TruncateFloat64ToLow32(entry.Value.f)
	case KindBool:
		if entry.Value.b {
			return 1
		}
		return 0
	case KindString:
		if n, ok := parseDecimalIntPrefix(strings.TrimSpace(entry.Value.s)); ok {
			return n
		}
		return 0
	default:
		return 0
	}
}

// FoldedFloat64 looks up key case-insensitively and returns float64 (def when absent).
func FoldedFloat64(t *Table, key string, def float64) float64 {
	entry, ok := t.GetFolded(key)
	if !ok || entry.Value.IsNil() {
		return def
	}
	if f, ok := entry.Value.AsFloat64(); ok {
		return f
	}
	if entry.Value.kind == KindString {
		if f, err := strconv.ParseFloat(strings.TrimSpace(entry.Value.s), 64); err == nil {
			return f
		}
		return 0
	}
	return 0
}

// FoldedFixed looks up key case-insensitively and converts authored units to
// 16.16 fixed-point via TruncateFloat64ToLow32(v * 65536.0).
func FoldedFixed(t *Table, key string, def int32) int32 {
	entry, ok := t.GetFolded(key)
	if !ok || entry.Value.IsNil() {
		return def
	}
	var f float64
	if fv, ok := entry.Value.AsFloat64(); ok {
		f = fv
	} else if entry.Value.kind == KindString {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(entry.Value.s), 64); err == nil {
			f = parsed
		}
	}
	return numeric.TruncateFloat64ToLow32(f * 65536.0)
}

// FoldedFlag looks up key case-insensitively and interprets it as a flag.
func FoldedFlag(t *Table, key string, def bool) bool {
	entry, ok := t.GetFolded(key)
	if !ok || entry.Value.IsNil() {
		return def
	}
	flag, ok := entry.Value.AsFlag()
	if !ok {
		return false
	}
	return flag
}

// FoldedTable looks up a nested table case-insensitively.
func FoldedTable(t *Table, key string) (*Table, bool) {
	entry, ok := t.GetFolded(key)
	if !ok || entry.Value.IsNil() {
		return nil, false
	}
	return entry.Value.AsTable()
}

// --- Strict schema validation helpers (with line:column diagnostics) ---

func typeErrAt(t *Table, key string, line, col int, msg string) error {
	err := &Error{
		Kind:   ErrType,
		Line:   line,
		Column: col,
		Msg:    fmt.Sprintf("field %q: %s", key, msg),
	}
	if t != nil {
		if t.sourcePath != "" {
			err.LogicalPath = t.sourcePath
		}
		if line > 0 && len(t.source) > 0 {
			err.Snippet = extractSnippet(t.source, line)
		}
	}
	return err
}

// RequireTable requires t[key] to exist and be a table.
func RequireTable(t *Table, key string) (*Table, error) {
	if t == nil {
		return nil, typeErrAt(t, key, 0, 0, "parent table is nil")
	}
	v, line, col, ok := t.GetWithPos(String(key))
	if !ok || v.IsNil() {
		return nil, typeErrAt(t, key, 0, 0, "required table missing")
	}
	tbl, ok := v.AsTable()
	if !ok {
		return nil, typeErrAt(t, key, line, col, fmt.Sprintf("expected table, got %s", v.Kind()))
	}
	return tbl, nil
}

// RequireString requires t[key] to exist and be a string.
func RequireString(t *Table, key string) (string, error) {
	if t == nil {
		return "", typeErrAt(t, key, 0, 0, "parent table is nil")
	}
	v, line, col, ok := t.GetWithPos(String(key))
	if !ok || v.IsNil() {
		return "", typeErrAt(t, key, 0, 0, "required string missing")
	}
	s, ok := v.AsString()
	if !ok {
		return "", typeErrAt(t, key, line, col, fmt.Sprintf("expected string, got %s", v.Kind()))
	}
	return s, nil
}

// RequireInt32 requires t[key] to exist and be an exact int32.
func RequireInt32(t *Table, key string) (int32, error) {
	if t == nil {
		return 0, typeErrAt(t, key, 0, 0, "parent table is nil")
	}
	v, line, col, ok := t.GetWithPos(String(key))
	if !ok || v.IsNil() {
		return 0, typeErrAt(t, key, 0, 0, "required int32 missing")
	}
	n, ok := v.AsInt32()
	if !ok {
		return 0, typeErrAt(t, key, line, col, fmt.Sprintf("expected int32, got %s (%s)", v.Kind(), v.String()))
	}
	return n, nil
}

// RequireInt64 requires t[key] to exist and be an exact int64.
func RequireInt64(t *Table, key string) (int64, error) {
	if t == nil {
		return 0, typeErrAt(t, key, 0, 0, "parent table is nil")
	}
	v, line, col, ok := t.GetWithPos(String(key))
	if !ok || v.IsNil() {
		return 0, typeErrAt(t, key, 0, 0, "required int64 missing")
	}
	n, ok := v.AsInt64()
	if !ok {
		return 0, typeErrAt(t, key, line, col, fmt.Sprintf("expected int64, got %s (%s)", v.Kind(), v.String()))
	}
	return n, nil
}

// TableOr returns t[key] as a *Table, def if absent/nil, or ErrType if non-table.
func TableOr(t *Table, key string, def *Table) (*Table, error) {
	if t == nil {
		return def, nil
	}
	v, line, col, ok := t.GetWithPos(String(key))
	if !ok || v.IsNil() {
		return def, nil
	}
	tbl, ok := v.AsTable()
	if !ok {
		return nil, typeErrAt(t, key, line, col, fmt.Sprintf("expected table, got %s", v.Kind()))
	}
	return tbl, nil
}

// StringOr returns t[key] as a string, def if absent/nil, or ErrType if non-string.
func StringOr(t *Table, key, def string) (string, error) {
	if t == nil {
		return def, nil
	}
	v, line, col, ok := t.GetWithPos(String(key))
	if !ok || v.IsNil() {
		return def, nil
	}
	s, ok := v.AsString()
	if !ok {
		return "", typeErrAt(t, key, line, col, fmt.Sprintf("expected string, got %s", v.Kind()))
	}
	return s, nil
}

// Int32Or returns t[key] as an exact int32, def if absent/nil, or ErrType on mismatch.
func Int32Or(t *Table, key string, def int32) (int32, error) {
	if t == nil {
		return def, nil
	}
	v, line, col, ok := t.GetWithPos(String(key))
	if !ok || v.IsNil() {
		return def, nil
	}
	n, ok := v.AsInt32()
	if !ok {
		return 0, typeErrAt(t, key, line, col, fmt.Sprintf("expected int32, got %s (%s)", v.Kind(), v.String()))
	}
	return n, nil
}

// Int64Or returns t[key] as an exact int64, def if absent/nil, or ErrType on mismatch.
func Int64Or(t *Table, key string, def int64) (int64, error) {
	if t == nil {
		return def, nil
	}
	v, line, col, ok := t.GetWithPos(String(key))
	if !ok || v.IsNil() {
		return def, nil
	}
	n, ok := v.AsInt64()
	if !ok {
		return 0, typeErrAt(t, key, line, col, fmt.Sprintf("expected int64, got %s (%s)", v.Kind(), v.String()))
	}
	return n, nil
}

// Float64Or returns t[key] as float64, def if absent/nil, or ErrType on mismatch.
func Float64Or(t *Table, key string, def float64) (float64, error) {
	if t == nil {
		return def, nil
	}
	v, line, col, ok := t.GetWithPos(String(key))
	if !ok || v.IsNil() {
		return def, nil
	}
	f, ok := v.AsFloat64()
	if !ok {
		return 0, typeErrAt(t, key, line, col, fmt.Sprintf("expected number, got %s", v.Kind()))
	}
	return f, nil
}

// BoolOr returns t[key] as a strict bool, def if absent/nil, or ErrType on mismatch.
func BoolOr(t *Table, key string, def bool) (bool, error) {
	if t == nil {
		return def, nil
	}
	v, line, col, ok := t.GetWithPos(String(key))
	if !ok || v.IsNil() {
		return def, nil
	}
	b, ok := v.AsBool()
	if !ok {
		return false, typeErrAt(t, key, line, col, fmt.Sprintf("expected boolean, got %s", v.Kind()))
	}
	return b, nil
}

// Int32Range returns t[key] as an exact int32 (or def if absent/nil) and validates
// that it lies within [minVal, maxVal].
func Int32Range(t *Table, key string, minVal, maxVal, def int32) (int32, error) {
	if minVal > maxVal {
		return 0, typeErrAt(t, key, 0, 0, fmt.Sprintf("invalid range [%d, %d]", minVal, maxVal))
	}
	if t == nil {
		if def < minVal || def > maxVal {
			return 0, typeErrAt(t, key, 0, 0, fmt.Sprintf("value %d out of range [%d, %d]", def, minVal, maxVal))
		}
		return def, nil
	}
	v, line, col, ok := t.GetWithPos(String(key))
	if !ok || v.IsNil() {
		if def < minVal || def > maxVal {
			return 0, typeErrAt(t, key, 0, 0, fmt.Sprintf("default %d out of range [%d, %d]", def, minVal, maxVal))
		}
		return def, nil
	}
	n, ok := v.AsInt32()
	if !ok {
		return 0, typeErrAt(t, key, line, col, fmt.Sprintf("expected int32, got %s (%s)", v.Kind(), v.String()))
	}
	if n < minVal || n > maxVal {
		return 0, typeErrAt(t, key, line, col, fmt.Sprintf("value %d out of range [%d, %d]", n, minVal, maxVal))
	}
	return n, nil
}
