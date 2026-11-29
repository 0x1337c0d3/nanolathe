package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nanolathe-gg/nanolathe/formats"
)

var luaKeywords = map[string]bool{
	"and": true, "break": true, "do": true, "else": true,
	"elseif": true, "end": true, "false": true, "for": true,
	"function": true, "goto": true, "if": true, "in": true,
	"local": true, "nil": true, "not": true, "or": true,
	"repeat": true, "return": true, "then": true, "true": true,
	"until": true, "while": true,
}

func isLuaIdent(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i == 0 {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_') {
				return false
			}
		} else {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
				return false
			}
		}
	}
	return !luaKeywords[s]
}

func formatLuaKey(k string) string {
	if isLuaIdent(k) {
		return k
	}
	return "[" + formatLuaString(k) + "]"
}

// formatLuaString encodes s as a double-quoted Lua 5.4 string literal.
// Valid UTF-8 printable runes are emitted directly; control characters and
// non-UTF-8 bytes (such as Windows-1252 / Latin-1 descriptions in retail FBIs)
// are escaped using Lua 5.4 \xNN hex escapes so the output file remains valid
// UTF-8 while decoding back to the exact raw bytes in formats/luadata.
func formatLuaString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	if utf8.ValidString(s) {
		for _, r := range s {
			switch r {
			case '\\':
				b.WriteString(`\\`)
			case '"':
				b.WriteString(`\"`)
			case '\a':
				b.WriteString(`\a`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			case '\v':
				b.WriteString(`\v`)
			default:
				if r < 0x20 || r == 0x7f {
					fmt.Fprintf(&b, `\x%02x`, r)
				} else {
					b.WriteRune(r)
				}
			}
		}
	} else {
		for i := 0; i < len(s); i++ {
			c := s[i]
			switch c {
			case '\\':
				b.WriteString(`\\`)
			case '"':
				b.WriteString(`\"`)
			case '\a':
				b.WriteString(`\a`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			case '\v':
				b.WriteString(`\v`)
			default:
				if c < 0x20 || c >= 0x7f {
					fmt.Fprintf(&b, `\x%02x`, c)
				} else {
					b.WriteByte(c)
				}
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func trimTDFSpace(s string) string {
	return formats.TrimASCIIFunc(s, func(b byte) bool {
		return b == ' ' || b == '\t' || b == '\r' || b == '\n'
	})
}

func isCleanLuaFloatLiteral(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[i] == '-' {
		i++
		if i >= len(s) {
			return false
		}
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		digits++
		i++
	}
	if i < len(s) && s[i] == '.' {
		i++
		fracDigits := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			fracDigits++
			digits++
			i++
		}
		if digits == 0 || (i == 1 && fracDigits == 0) {
			return false
		}
	}
	if digits == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expDigits := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			expDigits++
			i++
		}
		if expDigits == 0 {
			return false
		}
	}
	return i == len(s)
}

func formatLuaInt(raw string) string {
	trimmed := trimTDFSpace(raw)
	if trimmed == "" {
		return formatLuaString(raw)
	}
	i, err := strconv.ParseInt(trimmed, 10, 64)
	if err == nil && strconv.FormatInt(i, 10) == trimmed {
		return trimmed
	}
	return formatLuaString(raw)
}

func formatLuaFloat(raw string) string {
	trimmed := trimTDFSpace(raw)
	if !isCleanLuaFloatLiteral(trimmed) {
		return formatLuaString(raw)
	}
	f, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return formatLuaString(raw)
	}
	if f != formats.ParseTDFFloat(raw) {
		return formatLuaString(raw)
	}
	// Preserve exact int64 representation if no decimal/exponent and within int64.
	if !strings.ContainsAny(trimmed, ".eE") {
		if i, err := strconv.ParseInt(trimmed, 10, 64); err == nil && strconv.FormatInt(i, 10) == trimmed {
			return trimmed
		}
		return formatLuaString(raw)
	}
	// formats/luadata lexer accepts ".5" and "5.", so any clean float literal works.
	return trimmed
}

func formatLuaFlag(raw string) string {
	trimmed := trimTDFSpace(raw)
	switch trimmed {
	case "1":
		return "true"
	case "0":
		return "false"
	}
	if i, err := strconv.ParseInt(trimmed, 10, 64); err == nil && strconv.FormatInt(i, 10) == trimmed {
		return trimmed
	}
	return formatLuaString(raw)
}

type luaKV struct {
	key     string
	valExpr string
	comment string
}

func writeAlignedKVBlock(b *strings.Builder, indent string, header string, items []luaKV) {
	if len(items) == 0 {
		return
	}
	if header != "" {
		b.WriteString(indent)
		b.WriteString("-- ")
		b.WriteString(header)
		b.WriteByte('\n')
	}
	maxKey := 0
	formattedKeys := make([]string, len(items))
	for i, it := range items {
		fk := formatLuaKey(it.key)
		formattedKeys[i] = fk
		if len(fk) > maxKey {
			maxKey = len(fk)
		}
	}
	for i, it := range items {
		b.WriteString(indent)
		b.WriteString(formattedKeys[i])
		if pad := maxKey - len(formattedKeys[i]); pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
		b.WriteString(" = ")
		b.WriteString(it.valExpr)
		b.WriteByte(',')
		if it.comment != "" {
			b.WriteString(" -- ")
			b.WriteString(it.comment)
		}
		b.WriteByte('\n')
	}
}
