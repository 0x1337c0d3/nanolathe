// The AI profile compiler.

package content

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/formats/luadata"
	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
	"github.com/nanolathe-gg/nanolathe/vfs"
)

// AIProfile is a compiled AI profile from ai/*.txt [08 "Computer-controlled players"] [PLAN 02 Discovery].
// DefinitionHeader must be the first field per catalog convention [02 §5].
// Each profile is gated by plan any/easy/medium/hard — weight and limit lines before the first
// plan do not apply [08 "Computer-controlled players"] [PLAN 11 C4].
type AIProfile struct {
	DefinitionHeader
	Name  string             // basename without extension, e.g. "default"
	Plans map[string]*AIPlan // key is lowercased plan name: any, easy, medium, hard
	Raw   string             // raw text retained for diagnostics (not hashed)
}

// AIPlan holds the per-plan weight/limit tables [08 "Computer-controlled players"] [PLAN 11 C4].
// Defaults are weight 100 and limit -1 unlimited [08 "Computer-controlled players"].
type AIPlan struct {
	Weights map[string]int32 // CanonicalKey(type) -> weight clamped [0,100], default 100
	Limits  map[string]int32 // CanonicalKey(type) -> limit, default -1
}

// AIDirective is one directive of the profile grammar in source order. The
// keyword table is exactly `plan`, `weight` and `limit`; every other token is
// ignored [08 R-AI-01 §12]. Args holds the arguments after the keyword with
// their authored order and spelling intact, because the grammar's gate rule
// distinguishes argument positions.
type AIDirective struct {
	Keyword string
	Args    []string
}

// Directive keywords of the profile grammar [08 R-AI-01 §12].
const (
	AIDirectivePlan   = "plan"
	AIDirectiveWeight = "weight"
	AIDirectiveLimit  = "limit"
)

// ParseAIDirectives tokenizes profile text — a whole ai/*.txt file or the
// fragment authored in a definition's ai_weight field — into the ordered
// directive stream of the three-keyword table [08 R-AI-01 §12]. Order is
// preserved because `weight` multiplies the running per-type value, so two
// directives naming one type do not commute. Unknown keywords and lines with no
// arguments are dropped; the applier owns the gate, the name matcher and the
// lock vectors.
func ParseAIDirectives(data []byte) []AIDirective {
	var out []AIDirective
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(rawLine, "\r")
		line = trimContentCWhitespace(strings.TrimSuffix(trimContentCWhitespace(line), ";"))
		parts := aiLineTokens(line)
		if len(parts) == 0 {
			continue
		}
		keyword := asciiFoldContent(parts[0])
		switch keyword {
		case AIDirectivePlan, AIDirectiveWeight, AIDirectiveLimit:
		default:
			continue
		}
		args := make([]string, len(parts)-1)
		copy(args, parts[1:])
		out = append(out, AIDirective{Keyword: keyword, Args: args})
	}
	return out
}

// ApplyAIWeightFactor applies one `weight` directive's factor token to a
// running per-type weight and returns the stored result
// [08 R-AI-01 §12] [08 R-AI-01 §20]: the token is read by the runtime's atof
// (an absent argument is ""), the product of the running weight and the factor
// is truncated toward zero by the runtime's float-to-integer routine, and the
// clamp is "at or below zero becomes zero, at or above 100 becomes 100". A
// product outside the signed 32-bit range or not a number is that routine's
// integer-indefinite value, which the clamp stores as 0.
//
// This is the whole store — token in, stored weight out — because the profile
// grammar has two readers, ParseAIProfile here and the catalog-aware applier in
// internal/ai, and neither may keep its own copy of the conversion, the
// product's width or the clamp. The directive applies with whatever atof
// produced; nothing conditions the write on the token converting, so a caller
// must not gate on parseAIWeightFactor's flag.
func ApplyAIWeightFactor(current int32, factorToken string) int32 {
	factor, _ := parseAIWeightFactor(factorToken)
	return aiWeightStore(current, factor)
}

// ParseAILimitValue reads a `limit` directive's second argument through the
// integer accessor, which takes a decimal integer and ignores trailing junk
// [02 §4]. The established default when the argument is absent is 0
// [08 R-AI-01 §12]; -1 means unlimited.
func ParseAILimitValue(value string) int32 {
	return formats.ParseTDFInteger(value)
}

// aiDirectiveTypeAndValue reads the type-name and value arguments of a
// `weight` or `limit` directive's Args, exactly as both dispatchers of
// [08 R-AI-01 §18] read them: only the type name (Args[0]) is required, and
// the value argument (Args[1]) falls back to "" when absent so the caller
// applies the established default instead of dropping the directive — retail
// dispatches a definition's `ai_weight` fragment "exactly as a line of
// ai\default.txt is dispatched", with no argument-conversion gate. Both
// ParseAIProfile and the applier in internal/ai read through this so the two
// readers cannot drift apart on what counts as "no argument".
func aiDirectiveTypeAndValue(args []string) (typeName, valueStr string, ok bool) {
	if len(args) == 0 {
		return "", "", false // no name argument: nothing for the matcher to expand
	}
	typeName = args[0]
	if len(args) >= 2 {
		valueStr = args[1]
	}
	return typeName, valueStr, true
}

// parseAIWeightFactor is the runtime `atof` read of [08 R-AI-01 §20]; the
// flag reports whether the token contributed at least one digit.
func parseAIWeightFactor(value string) (float64, bool) {
	return crtAtof(value)
}

// crtAtof converts s the way the C runtime's atof does [08 R-AI-01 §20]:
// leading whitespace is skipped, then the longest prefix of the form
// `[+-]digits[.digits][(e|E|d|D)[+-]digits]` is converted and everything
// after it is ignored. A prefix with no digit (including an empty string)
// is 0.0. There is no hexadecimal form and no `inf`/`nan` token; an
// exponent that overflows yields the runtime's overflow value (±Inf), which
// the weight store then turns into 0 (aiWeightStore). The second result is
// whether a digit was consumed — informational only, the grammar never
// conditions a directive on it.
func crtAtof(s string) (float64, bool) {
	i := 0
	for i < len(s) && (s[i] == ' ' || (s[i] >= '\t' && s[i] <= '\r')) {
		i++ // C isspace: space, \t \n \v \f \r
	}
	start := i
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return 0, false
	}
	mant := s[start:i]
	exp := ""
	if i < len(s) && (s[i] == 'e' || s[i] == 'E' || s[i] == 'd' || s[i] == 'D') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		k := j
		for k < len(s) && s[k] >= '0' && s[k] <= '9' {
			k++
		}
		if k > j {
			exp = "e" + s[i+1:k] // the runtime accepts d/D as exponent letters; Go does not
		}
	}
	f, err := strconv.ParseFloat(mant+exp, 64)
	if err != nil {
		// ParseFloat returns ±Inf (and a range error) on overflow and 0 on
		// underflow, which is the runtime's result too; any other error is
		// impossible for a string of this shape.
		var ne *strconv.NumError
		if !errors.As(err, &ne) || ne.Err != strconv.ErrRange {
			return 0, false
		}
	}
	return f, true
}

// aiWeightStore is the `weight` directive's store [08 R-AI-01 §12]
// [08 R-AI-01 §20]: the product of the running weight and the factor is
// factor is first stored as float32, then the product is truncated by the
// shared signed-64 helper. The clamp is "at or below zero becomes zero, at or
// above 100 becomes 100" [01 R-DET-01 §1].
func aiWeightStore(cur int32, factor float64) int32 {
	product := float64(cur) * float64(float32(factor))
	newWeight := numeric.TruncateFloat64ToLow32(product)
	if newWeight < 0 {
		newWeight = 0
	} else if newWeight > 100 {
		newWeight = 100
	}
	return newWeight
}

// aiLineTokens splits one profile line the way retail's directive tokenizer
// does [08 R-AI-01 §20]: a `#` ends the line (whether it starts a token or
// sits inside one), tokens are separated by runtime whitespace, and at most
// twenty tokens are kept. `//` is not a comment introducer.
func aiLineTokens(line string) []string {
	if idx := strings.IndexByte(line, '#'); idx >= 0 {
		line = line[:idx]
	}
	parts := contentASCIIFields(line)
	if len(parts) > 20 {
		parts = parts[:20]
	}
	return parts
}

// aiPlanNames is the difficulty vocabulary of the plan gate [08 R-AI-01 §12].
var aiPlanNames = map[string]struct{}{
	"any":    {},
	"easy":   {},
	"medium": {},
	"hard":   {},
}

// aiPlanTableNames returns the per-difficulty table names a `plan` directive
// opens, given its arguments.
//
// [08 R-AI-01 §12] establishes the gate itself: the directive clears the gate,
// walks its arguments from the first to the last, and for each argument
// compares the FIRST argument against `any` and the CURRENT argument against
// the active difficulty's keyword. `any` in a later position is therefore
// inert. A directive with no arguments runs no iterations and leaves the gate
// clear, disabling every directive after it until the next `plan`.
//
// The per-difficulty tables of AIProfile are Nanolathe's lookup index over one
// parse, not a retail structure: retail knows the active difficulty while it
// parses. This helper indexes a multi-argument directive under each difficulty
// it names, and keeps `any` as its own table entry only in the first argument
// position, so the position quirk is visible here too. The authoritative gate
// evaluation against a chosen difficulty lives with the profile applier.
func aiPlanTableNames(args []string) []string {
	var names []string
	for i, arg := range args {
		name := CanonicalKey(arg)
		if _, ok := aiPlanNames[name]; !ok {
			continue
		}
		if name == "any" && i != 0 {
			continue
		}
		duplicate := false
		for _, have := range names {
			if have == name {
				duplicate = true
				break
			}
		}
		if !duplicate {
			names = append(names, name)
		}
	}
	return names
}

// Weight returns the weight for a type under a plan, or the default 100 when absent
// [08 "Computer-controlled players"]. The type key is folded via CanonicalKey [02 §5].
func (p *AIProfile) Weight(plan, typeName string) int32 {
	if p == nil || p.Plans == nil {
		return 100
	}
	pl := p.Plans[CanonicalKey(plan)]
	if pl == nil || pl.Weights == nil {
		return 100
	}
	if v, ok := pl.Weights[CanonicalKey(typeName)]; ok {
		return v
	}
	return 100
}

// Limit returns the limit for a type under a plan, or -1 unlimited when absent
// [08 "Computer-controlled players"]. The type key is folded via CanonicalKey [02 §5].
func (p *AIProfile) Limit(plan, typeName string) int32 {
	if p == nil || p.Plans == nil {
		return -1
	}
	pl := p.Plans[CanonicalKey(plan)]
	if pl == nil || pl.Limits == nil {
		return -1
	}
	if v, ok := pl.Limits[CanonicalKey(typeName)]; ok {
		return v
	}
	return -1
}

// PlansSorted returns the plan names in sorted order for deterministic iteration (I1).
func (p *AIProfile) PlansSorted() []string {
	if p == nil || p.Plans == nil {
		return nil
	}
	keys := make([]string, 0, len(p.Plans))
	for k := range p.Plans {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// WeightKeysSorted returns weight type keys for a plan in sorted order for hash stability (I1).
func (a *AIPlan) WeightKeysSorted() []string {
	if a == nil || a.Weights == nil {
		return nil
	}
	keys := make([]string, 0, len(a.Weights))
	for k := range a.Weights {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// LimitKeysSorted returns limit type keys for a plan in sorted order for hash stability (I1).
func (a *AIPlan) LimitKeysSorted() []string {
	if a == nil || a.Limits == nil {
		return nil
	}
	keys := make([]string, 0, len(a.Limits))
	for k := range a.Limits {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ParseAIProfile parses a single AI profile text into an AIProfile
// [08 R-AI-01 §12] [PLAN 11 C4].
// The input is the raw file bytes. It implements the plan gate: weight and
// limit lines before the first plan do not apply [PLAN 11 C4]. Weight lines
// multiply the stored per-type weight and clamp to [0,100]; limit lines store
// the limit; the defaults are weight 100 and limit -1 [08 R-AI-01 §12].
//
// A `plan` may carry several arguments; aiPlanTableNames owns that rule and
// the first-position `any` quirk [08 R-AI-01 §12].
//
// The per-plan tables this builds are a lookup index over one parse, keyed by
// the difficulty vocabulary. They do not carry the grammar's name matcher or
// its two lock vectors, both of which need the definition catalog: the
// catalog-aware applier that owns them consumes ParseAIDirectives instead
// (internal/ai, [08 R-AI-01 §12]).
type aiProfileBuilder struct {
	profile      *AIProfile
	currentPlans []string
}

func newAIProfileBuilder(name string, prov Provenance, raw string) *aiProfileBuilder {
	return &aiProfileBuilder{
		profile: &AIProfile{
			DefinitionHeader: DefinitionHeader{
				CanonicalKey: CanonicalKey(name),
				Provenance:   prov,
			},
			Name:  name,
			Plans: make(map[string]*AIPlan),
			Raw:   raw,
		},
	}
}

func (b *aiProfileBuilder) applyDirective(cmd string, args []string) {
	switch cmd {
	case AIDirectivePlan:
		b.currentPlans = aiPlanTableNames(args)
		for _, planName := range b.currentPlans {
			if _, ok := b.profile.Plans[planName]; !ok {
				b.profile.Plans[planName] = &AIPlan{
					Weights: make(map[string]int32),
					Limits:  make(map[string]int32),
				}
			}
		}
	case AIDirectiveWeight:
		if len(b.currentPlans) == 0 {
			return
		}
		typeName, factorStr, ok := aiDirectiveTypeAndValue(args)
		if !ok {
			return
		}
		ck := CanonicalKey(typeName)
		for _, planName := range b.currentPlans {
			pl := b.profile.Plans[planName]
			if pl == nil {
				pl = &AIPlan{Weights: make(map[string]int32), Limits: make(map[string]int32)}
				b.profile.Plans[planName] = pl
			}
			cur := int32(100)
			if v, ok := pl.Weights[ck]; ok {
				cur = v
			}
			pl.Weights[ck] = ApplyAIWeightFactor(cur, factorStr)
		}
	case AIDirectiveLimit:
		if len(b.currentPlans) == 0 {
			return
		}
		typeName, valueStr, ok := aiDirectiveTypeAndValue(args)
		if !ok {
			return
		}
		val := formats.ParseTDFInteger(valueStr)
		ck := CanonicalKey(typeName)
		for _, planName := range b.currentPlans {
			pl := b.profile.Plans[planName]
			if pl == nil {
				pl = &AIPlan{Weights: make(map[string]int32), Limits: make(map[string]int32)}
				b.profile.Plans[planName] = pl
			}
			pl.Limits[ck] = val
		}
	}
}

func (b *aiProfileBuilder) finish() *AIProfile {
	var buf strings.Builder
	fmt.Fprintf(&buf, "%s|", b.profile.CanonicalKey)
	planKeys := make([]string, 0, len(b.profile.Plans))
	for k := range b.profile.Plans {
		planKeys = append(planKeys, k)
	}
	sort.Strings(planKeys)
	for _, pk := range planKeys {
		pl := b.profile.Plans[pk]
		fmt.Fprintf(&buf, "plan:%s|", pk)
		for _, tk := range pl.WeightKeysSorted() {
			fmt.Fprintf(&buf, "w:%s=%d|", tk, pl.Weights[tk])
		}
		for _, tk := range pl.LimitKeysSorted() {
			fmt.Fprintf(&buf, "l:%s=%d|", tk, pl.Limits[tk])
		}
	}
	b.profile.Hash = HashDefinition([]byte(buf.String()))
	return b.profile
}

func ParseAIProfile(data []byte, name string, prov Provenance) (*AIProfile, error) {
	text := string(data)
	builder := newAIProfileBuilder(name, prov, text)
	lines := strings.Split(text, "\n")
	for _, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		parts := aiLineTokens(line)
		if len(parts) == 0 {
			continue
		}
		cmd := asciiFoldContent(parts[0])
		switch cmd {
		case AIDirectivePlan, AIDirectiveWeight, AIDirectiveLimit:
			builder.applyDirective(cmd, parts[1:])
		default:
			continue
		}
	}
	return builder.finish(), nil
}

func ParseLuaAIProfile(fs vfs.FSOps, tbl *luadata.Table, logicalPath, name string, prov Provenance) (*AIProfile, []AIDirective, string, error) {
	var directives []AIDirective
	lastPlan := ""
	if dirEntry, ok := lookupLuaField(tbl, "directives"); ok && !dirEntry.Value.IsNil() {
		dirTbl, isTbl := dirEntry.Value.AsTable()
		if !isTbl {
			return nil, nil, "", luaTableContext(fs, tbl, &luadata.Error{
				Kind:        luadata.ErrType,
				LogicalPath: logicalPath,
				Line:        dirEntry.Line,
				Column:      dirEntry.Column,
				Msg:         fmt.Sprintf("field %q must be a table, got %s", "directives", dirEntry.Value.Kind()),
			}, logicalPath)
		}
		for _, item := range dirTbl.IPairs() {
			rowTbl, isTbl := item.Value.AsTable()
			if !isTbl {
				return nil, nil, "", luaTableContext(fs, dirTbl, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        item.Line,
					Column:      item.Column,
					Msg:         fmt.Sprintf("directive entry must be a table, got %s", item.Value.Kind()),
				}, logicalPath)
			}
			var tokens []string
			for _, tok := range rowTbl.IPairs() {
				tokens = append(tokens, luaValueTokenString(tok.Value))
			}
			if len(tokens) == 0 {
				continue
			}
			kw := asciiFoldContent(tokens[0])
			switch kw {
			case AIDirectivePlan, AIDirectiveWeight, AIDirectiveLimit:
			default:
				return nil, nil, "", luaTableContext(fs, dirTbl, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        item.Line,
					Column:      item.Column,
					Msg:         fmt.Sprintf("unknown AI directive keyword %q", tokens[0]),
				}, logicalPath)
			}
			directives = append(directives, AIDirective{Keyword: kw, Args: tokens[1:]})
			if kw == AIDirectivePlan && len(tokens) >= 2 {
				cand := asciiFoldContent(tokens[1])
				if _, ok := aiPlanNames[cand]; ok {
					lastPlan = cand
				}
			}
		}
	} else {
		for _, e := range tbl.Entries() {
			if e.Value.IsNil() || e.Key.Kind() != luadata.KindString {
				continue
			}
			planKey := asciiFoldContent(e.Key.String())
			if _, ok := aiPlanNames[planKey]; !ok {
				continue
			}
			planTbl, isTbl := e.Value.AsTable()
			if !isTbl {
				return nil, nil, "", luaTableContext(fs, tbl, &luadata.Error{
					Kind:        luadata.ErrType,
					LogicalPath: logicalPath,
					Line:        e.Line,
					Column:      e.Column,
					Msg:         fmt.Sprintf("AI plan %q must be a table, got %s", planKey, e.Value.Kind()),
				}, logicalPath)
			}
			lastPlan = planKey
			directives = append(directives, AIDirective{Keyword: AIDirectivePlan, Args: []string{planKey}})
			if wEntry, ok := lookupLuaField(planTbl, "weights"); ok && !wEntry.Value.IsNil() {
				wTbl, isTbl := wEntry.Value.AsTable()
				if !isTbl {
					return nil, nil, "", luaTableContext(fs, planTbl, &luadata.Error{
						Kind:        luadata.ErrType,
						LogicalPath: logicalPath,
						Line:        wEntry.Line,
						Column:      wEntry.Column,
						Msg:         fmt.Sprintf("AI plan %q weights must be a table, got %s", planKey, wEntry.Value.Kind()),
					}, logicalPath)
				}
				for _, we := range wTbl.Entries() {
					if we.Value.IsNil() {
						continue
					}
					switch we.Key.Kind() {
					case luadata.KindString:
						directives = append(directives, AIDirective{
							Keyword: AIDirectiveWeight,
							Args:    []string{we.Key.String(), luaValueTokenString(we.Value)},
						})
					case luadata.KindInt:
						itemTbl, isTbl := we.Value.AsTable()
						if !isTbl {
							return nil, nil, "", luaTableContext(fs, wTbl, &luadata.Error{
								Kind:        luadata.ErrType,
								LogicalPath: logicalPath,
								Line:        we.Line,
								Column:      we.Column,
								Msg:         fmt.Sprintf("weight item must be a table, got %s", we.Value.Kind()),
							}, logicalPath)
						}
						var typeName, factorStr string
						if v, ok := itemTbl.GetInt(1); ok && !v.IsNil() {
							typeName = luaValueTokenString(v)
						} else if tn, ok := luaString(itemTbl, "type", ""); ok {
							typeName = tn
						} else if tn, ok := luaString(itemTbl, "unit", ""); ok {
							typeName = tn
						}
						if v, ok := itemTbl.GetInt(2); ok && !v.IsNil() {
							factorStr = luaValueTokenString(v)
						} else if fe, ok := lookupLuaField(itemTbl, "factor"); ok && !fe.Value.IsNil() {
							factorStr = luaValueTokenString(fe.Value)
						} else if fe, ok := lookupLuaField(itemTbl, "weight"); ok && !fe.Value.IsNil() {
							factorStr = luaValueTokenString(fe.Value)
						}
						if typeName != "" {
							directives = append(directives, AIDirective{
								Keyword: AIDirectiveWeight,
								Args:    []string{typeName, factorStr},
							})
						}
					}
				}
			}
			if lEntry, ok := lookupLuaField(planTbl, "limits"); ok && !lEntry.Value.IsNil() {
				lTbl, isTbl := lEntry.Value.AsTable()
				if !isTbl {
					return nil, nil, "", luaTableContext(fs, planTbl, &luadata.Error{
						Kind:        luadata.ErrType,
						LogicalPath: logicalPath,
						Line:        lEntry.Line,
						Column:      lEntry.Column,
						Msg:         fmt.Sprintf("AI plan %q limits must be a table, got %s", planKey, lEntry.Value.Kind()),
					}, logicalPath)
				}
				for _, le := range lTbl.Entries() {
					if le.Value.IsNil() {
						continue
					}
					switch le.Key.Kind() {
					case luadata.KindString:
						directives = append(directives, AIDirective{
							Keyword: AIDirectiveLimit,
							Args:    []string{le.Key.String(), luaValueTokenString(le.Value)},
						})
					case luadata.KindInt:
						itemTbl, isTbl := le.Value.AsTable()
						if !isTbl {
							return nil, nil, "", luaTableContext(fs, lTbl, &luadata.Error{
								Kind:        luadata.ErrType,
								LogicalPath: logicalPath,
								Line:        le.Line,
								Column:      le.Column,
								Msg:         fmt.Sprintf("limit item must be a table, got %s", le.Value.Kind()),
							}, logicalPath)
						}
						var typeName, limitStr string
						if v, ok := itemTbl.GetInt(1); ok && !v.IsNil() {
							typeName = luaValueTokenString(v)
						} else if tn, ok := luaString(itemTbl, "type", ""); ok {
							typeName = tn
						} else if tn, ok := luaString(itemTbl, "unit", ""); ok {
							typeName = tn
						}
						if v, ok := itemTbl.GetInt(2); ok && !v.IsNil() {
							limitStr = luaValueTokenString(v)
						} else if fe, ok := lookupLuaField(itemTbl, "limit"); ok && !fe.Value.IsNil() {
							limitStr = luaValueTokenString(fe.Value)
						} else if fe, ok := lookupLuaField(itemTbl, "value"); ok && !fe.Value.IsNil() {
							limitStr = luaValueTokenString(fe.Value)
						}
						if typeName != "" {
							directives = append(directives, AIDirective{
								Keyword: AIDirectiveLimit,
								Args:    []string{typeName, limitStr},
							})
						}
					}
				}
			}
		}
	}

	builder := newAIProfileBuilder(name, prov, "")
	for _, d := range directives {
		builder.applyDirective(d.Keyword, d.Args)
	}
	return builder.finish(), directives, lastPlan, nil
}

// LoadedAIProfile holds the result of loading ai/<name>.lua or ai/<name>.txt
// (with fallback to ai/default.lua or ai/default.txt).
type LoadedAIProfile struct {
	Profile     *AIProfile
	Directives  []AIDirective
	LastPlan    string
	UsedName    string
	PrimaryPath string
	UsedPath    string
	Fallback    bool
	IsLua       bool
	Deps        []string
	RawBytes    []byte
}

// LoadAIProfileFromFS resolves and loads an AI profile from fs using dual-format
// precedence (.lua > .txt at equal mount) and falling back to ai/default.*.
func LoadAIProfileFromFS(fs vfs.FSOps, name string) (LoadedAIProfile, error) {
	if fs == nil {
		return LoadedAIProfile{}, fmt.Errorf("content: nil VFS")
	}
	clean := strings.TrimSpace(name)
	if clean == "" {
		clean = "default"
	}
	lowerClean := strings.ToLower(clean)
	hadTxtExt := strings.HasSuffix(lowerClean, ".txt")
	hadLuaExt := strings.HasSuffix(lowerClean, ".lua")
	if hadTxtExt || hadLuaExt {
		clean = strings.TrimSpace(clean[:len(clean)-4])
		if clean == "" {
			clean = "default"
		}
	}
	primaryLua := path.Join("ai", clean+".lua")
	primaryTxt := path.Join("ai", clean+".txt")
	const fallbackLua = "ai/default.lua"
	const fallbackTxt = "ai/default.txt"

	chosenPath, info, isLua, found := resolveDualFile(fs, primaryLua, primaryTxt)
	usedName := clean
	isFallback := false
	if !found && !strings.EqualFold(clean, "default") {
		chosenPath, info, isLua, found = resolveDualFile(fs, fallbackLua, fallbackTxt)
		if found {
			isFallback = true
			usedName = "default"
		}
	}

	primaryKey := primaryTxt
	if hadLuaExt || (!hadTxtExt && isLua) {
		primaryKey = primaryLua
	}
	if !found {
		if !strings.EqualFold(clean, "default") {
			return LoadedAIProfile{PrimaryPath: primaryKey, UsedPath: primaryKey}, fmt.Errorf("%s: %w (fallback %s/%s: %v)", primaryKey, vfs.ErrNotFound, fallbackLua, fallbackTxt, vfs.ErrNotFound)
		}
		return LoadedAIProfile{PrimaryPath: primaryKey, UsedPath: primaryKey}, fmt.Errorf("%s: %w", primaryKey, vfs.ErrNotFound)
	}

	prov := ProvenanceFrom(info)
	if isLua {
		tbl, deps, err := evalLuaTableWithDeps(fs, chosenPath, defaultLuaEvalOptions())
		if err != nil {
			return LoadedAIProfile{PrimaryPath: primaryKey, UsedPath: chosenPath, Fallback: isFallback, IsLua: true}, err
		}
		cprof, directives, lastPlan, err := ParseLuaAIProfile(fs, tbl, chosenPath, usedName, prov)
		if err != nil {
			return LoadedAIProfile{PrimaryPath: primaryKey, UsedPath: chosenPath, Fallback: isFallback, IsLua: true}, err
		}
		allDeps := append([]string{chosenPath}, deps...)
		return LoadedAIProfile{
			Profile:     cprof,
			Directives:  directives,
			LastPlan:    lastPlan,
			UsedName:    usedName,
			PrimaryPath: primaryKey,
			UsedPath:    chosenPath,
			Fallback:    isFallback,
			IsLua:       true,
			Deps:        allDeps,
		}, nil
	}

	data, err := fs.ReadFileLimit(chosenPath, 1<<20)
	if err != nil {
		return LoadedAIProfile{PrimaryPath: primaryKey, UsedPath: chosenPath, Fallback: isFallback}, fmt.Errorf("%s: %w", chosenPath, err)
	}
	cprof, err := ParseAIProfile(data, usedName, prov)
	if err != nil {
		return LoadedAIProfile{PrimaryPath: primaryKey, UsedPath: chosenPath, Fallback: isFallback}, fmt.Errorf("%s: %w", chosenPath, err)
	}
	return LoadedAIProfile{
		Profile:     cprof,
		Directives:  ParseAIDirectives(data),
		UsedName:    usedName,
		PrimaryPath: primaryKey,
		UsedPath:    chosenPath,
		Fallback:    isFallback,
		IsLua:       false,
		Deps:        []string{chosenPath},
		RawBytes:    data,
	}, nil
}

// CompileAIProfiles compiles AI profiles from ai/*.lua and ai/*.txt [08 "Computer-controlled players"] [PLAN 02 Discovery].
// It returns a map keyed by CanonicalKey(basename without extension) [02 §5].
func CompileAIProfiles(fs vfs.FSOps) (map[string]*AIProfile, error) {
	if fs == nil {
		return nil, fmt.Errorf("content: nil VFS")
	}
	rawEntries, err := fs.ReadDir("ai")
	if err != nil {
		return nil, fmt.Errorf("content: ai: %w", err)
	}
	selected := selectDualEntries(rawEntries, ".txt")
	// ReadDir is sorted by Path [vfs.ReadDir] (I1).
	result := make(map[string]*AIProfile)
	for _, e := range selected {
		prov := ProvenanceFrom(e)
		lower := asciiFoldContent(e.Path)
		displayName := baseNameWithoutExtAI(e.OriginalPath)
		if isLuaPath(e.Path) {
			base := strings.TrimSuffix(strings.TrimPrefix(lower, "ai/"), ".lua")
			if displayName == "" {
				displayName = base
			}
			tbl, err := evalLuaTable(fs, e.Path, defaultLuaEvalOptions())
			if err != nil {
				return nil, err
			}
			prof, _, _, err := ParseLuaAIProfile(fs, tbl, e.Path, displayName, prov)
			if err != nil {
				return nil, err
			}
			key := CanonicalKey(base)
			prof.CanonicalKey = key
			result[key] = prof
			continue
		}
		base := strings.TrimSuffix(strings.TrimPrefix(lower, "ai/"), ".txt")
		if displayName == "" {
			displayName = base
		}
		data, err := fs.ReadFileLimit(e.Path, 1<<20)
		if err != nil {
			// Skip unreadable entries but keep deterministic iteration; do not fail whole compile
			// unless it's default.txt which is expected. Missing alias is handled by fallback elsewhere
			// [08 "Computer-controlled players"] — fallback ai/default.txt.
			continue
		}
		prof, err := ParseAIProfile(data, displayName, prov)
		if err != nil {
			return nil, fmt.Errorf("content: %s: %w", e.Path, err)
		}
		key := CanonicalKey(base)
		// Normalize canonical to base lowercased; display name kept as Name field.
		prof.CanonicalKey = key
		// Hash already includes canonical; ensure consistent.
		result[key] = prof
	}
	// Ensure default exists — it is the fallback for mission aiprofile [08 "Computer-controlled players"].
	// Explicit diagnostic for missing selected profile [P0-07] ON-06 F-P0-007: never silently produce passive manager.
	if _, ok := result[CanonicalKey("default")]; !ok {
		return nil, fmt.Errorf("content: ai/default.txt: not found (missing selected AI profile fallback) [P0-07]")
	}
	return result, nil
}

// baseNameWithoutExtAI extracts the basename without extension from a path,
// preserving case for display name; AI profiles are case-insensitive [02 §5] but
// the Name field keeps the authored case for diagnostics.
func baseNameWithoutExtAI(path string) string {
	base := path
	if idx := strings.LastIndex(base, "/"); idx >= 0 {
		base = base[idx+1:]
	}
	if idx := strings.LastIndex(base, "\\"); idx >= 0 {
		base = base[idx+1:]
	}
	if dot := strings.LastIndex(base, "."); dot >= 0 {
		base = base[:dot]
	}
	return base
}
