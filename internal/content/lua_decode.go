package content

import (
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
)

// normalizeLuaKey ASCII-folds key and strips '_' so snake_case aliases match
// flat retail TDF/FBI keys cleanly.
func normalizeLuaKey(key string) string {
	var b strings.Builder
	b.Grow(len(key))
	for i := 0; i < len(key); i++ {
		c := key[i]
		if c == '_' {
			continue
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}

// lookupLuaField looks up key first by exact ASCII fold, then by underscore-stripped
// ASCII fold (snake_case alias) in deterministic insertion order.
func lookupLuaField(t *luadata.Table, key string) (luadata.Entry, bool) {
	if t == nil {
		return luadata.Entry{}, false
	}
	if e, ok := t.GetFolded(key); ok && !e.Value.IsNil() {
		return e, true
	}
	want := normalizeLuaKey(key)
	for _, e := range t.Entries() {
		if e.Value.IsNil() || e.Key.Kind() != luadata.KindString {
			continue
		}
		if normalizeLuaKey(e.Key.String()) == want {
			return e, true
		}
	}
	return luadata.Entry{}, false
}

func luaString(t *luadata.Table, key, def string) (string, bool) {
	e, ok := lookupLuaField(t, key)
	if !ok || e.Value.IsNil() {
		return def, false
	}
	switch e.Value.Kind() {
	case luadata.KindString:
		s, _ := e.Value.AsString()
		return s, true
	case luadata.KindInt, luadata.KindFloat, luadata.KindBool:
		return e.Value.String(), true
	default:
		return def, false
	}
}

func luaLanguageString(t *luadata.Table, language, key, def string) (string, bool) {
	if language != "" {
		if v, ok := luaString(t, language+key, ""); ok {
			return v, true
		}
	}
	return luaString(t, key, def)
}

func luaRawString(t *luadata.Table, key string) (string, bool) {
	e, ok := lookupLuaField(t, key)
	if !ok || e.Value.IsNil() {
		return "", false
	}
	switch e.Value.Kind() {
	case luadata.KindString:
		s, _ := e.Value.AsString()
		return s, true
	case luadata.KindBool:
		b, _ := e.Value.AsBool()
		if b {
			return "1", true
		}
		return "0", true
	case luadata.KindInt, luadata.KindFloat:
		return e.Value.String(), true
	default:
		return "", false
	}
}

func luaValueInt32(v luadata.Value) int32 {
	switch v.Kind() {
	case luadata.KindInt:
		i, _ := v.AsInt64()
		return int32(i)
	case luadata.KindFloat:
		f, _ := v.AsFloat64()
		return numeric.TruncateFloat64ToLow32(f)
	case luadata.KindBool:
		b, _ := v.AsBool()
		if b {
			return 1
		}
		return 0
	case luadata.KindString:
		s, _ := v.AsString()
		return formats.ParseTDFInteger(s)
	default:
		return 0
	}
}

func luaInt32(t *luadata.Table, key string, def int32) int32 {
	e, ok := lookupLuaField(t, key)
	if !ok || e.Value.IsNil() {
		return def
	}
	return luaValueInt32(e.Value)
}

func luaValueFloat64(v luadata.Value) float64 {
	switch v.Kind() {
	case luadata.KindInt, luadata.KindFloat:
		f, _ := v.AsFloat64()
		return f
	case luadata.KindString:
		s, _ := v.AsString()
		return formats.ParseTDFFloat(s)
	default:
		return 0
	}
}

func luaFloat64(t *luadata.Table, key string, def float64) float64 {
	e, ok := lookupLuaField(t, key)
	if !ok || e.Value.IsNil() {
		return def
	}
	return luaValueFloat64(e.Value)
}

func luaFixed(t *luadata.Table, key string, def int32) int32 {
	e, ok := lookupLuaField(t, key)
	if !ok || e.Value.IsNil() {
		return def
	}
	return numeric.TruncateFloat64ToLow32(luaValueFloat64(e.Value) * 65536.0)
}

func luaFlag(t *luadata.Table, key string, def bool) bool {
	e, ok := lookupLuaField(t, key)
	if !ok || e.Value.IsNil() {
		return def
	}
	switch e.Value.Kind() {
	case luadata.KindBool:
		b, _ := e.Value.AsBool()
		return b
	case luadata.KindInt:
		i, _ := e.Value.AsInt64()
		return i&1 != 0
	case luadata.KindFloat:
		f, _ := e.Value.AsFloat64()
		return numeric.TruncateFloat64ToLow32(f)&1 != 0
	case luadata.KindString:
		s, _ := e.Value.AsString()
		trimmed := strings.TrimSpace(s)
		folded := asciiFoldContent(trimmed)
		if folded == "true" {
			return true
		}
		if folded == "false" {
			return false
		}
		return formats.ParseTDFInteger(s)&1 != 0
	default:
		return false
	}
}

func luaUnknown(t *luadata.Table, known map[string]struct{}, exclude ...string) map[string]string {
	if t == nil {
		return nil
	}
	knownNorm := make(map[string]struct{}, len(known)+len(exclude))
	for k := range known {
		knownNorm[normalizeLuaKey(k)] = struct{}{}
	}
	for _, ex := range exclude {
		if ex != "" {
			knownNorm[normalizeLuaKey(ex)] = struct{}{}
		}
	}
	unknown := make(map[string]string)
	for _, e := range t.Entries() {
		if e.Value.IsNil() || e.Key.Kind() != luadata.KindString {
			continue
		}
		origKey := e.Key.String()
		if _, ok := knownNorm[normalizeLuaKey(origKey)]; ok {
			continue
		}
		var val string
		switch e.Value.Kind() {
		case luadata.KindString:
			val, _ = e.Value.AsString()
		case luadata.KindBool:
			b, _ := e.Value.AsBool()
			if b {
				val = "1"
			} else {
				val = "0"
			}
		case luadata.KindInt, luadata.KindFloat:
			val = e.Value.String()
		default:
			continue
		}
		unknown[origKey] = val
	}
	if len(unknown) == 0 {
		return nil
	}
	return unknown
}

func luaValueTokenString(v luadata.Value) string {
	switch v.Kind() {
	case luadata.KindString:
		s, _ := v.AsString()
		return s
	case luadata.KindInt:
		i, _ := v.AsInt64()
		return strconv.FormatInt(i, 10)
	case luadata.KindFloat:
		f, _ := v.AsFloat64()
		return strconv.FormatFloat(f, 'g', -1, 64)
	case luadata.KindBool:
		b, _ := v.AsBool()
		if b {
			return "1"
		}
		return "0"
	default:
		return ""
	}
}
