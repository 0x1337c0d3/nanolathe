package luadata

import "math"

// Entry is a live key-value entry in a Table together with the source location
// where the key was authored (zero when constructed programmatically).
type Entry struct {
	Key    Value
	Value  Value
	Line   int
	Column int
}

type tableEntry struct {
	Key    Value
	Val    Value
	Line   int
	Column int
	Alive  bool
}

type tableKey struct {
	kind  Kind
	b     bool
	i     int64
	fBits uint64
	s     string
	ptr   any
}

// Table is an insertion-ordered Lua table supporting deterministic pairs(),
// ipairs(), O(1) lookup, and O(log N) #t sequence length.
type Table struct {
	entries    []tableEntry
	byKey      map[tableKey]int
	deadCount  int
	activeIter int
}

// NewTable allocates an empty ordered Lua table.
func NewTable() *Table {
	return &Table{
		byKey: make(map[tableKey]int),
	}
}

func makeTableKey(key Value) (tableKey, Value, bool) {
	switch key.kind {
	case KindNil:
		return tableKey{}, Value{}, false
	case KindBool:
		return tableKey{kind: KindBool, b: key.b}, key, true
	case KindInt:
		return tableKey{kind: KindInt, i: key.i}, key, true
	case KindFloat:
		if math.IsNaN(key.f) {
			return tableKey{}, Value{}, false
		}
		if i, ok := floatToExactInt64(key.f); ok {
			return tableKey{kind: KindInt, i: i}, Int64(i), true
		}
		return tableKey{kind: KindFloat, fBits: math.Float64bits(key.f)}, key, true
	case KindString:
		return tableKey{kind: KindString, s: key.s}, key, true
	case KindTable:
		if key.t == nil {
			return tableKey{}, Value{}, false
		}
		return tableKey{kind: KindTable, ptr: key.t}, key, true
	case KindFunction:
		if key.fn == nil {
			return tableKey{}, Value{}, false
		}
		return tableKey{kind: KindFunction, ptr: key.fn}, key, true
	default:
		return tableKey{}, Value{}, false
	}
}

// Get returns the value associated with key, or Nil() if absent.
func (t *Table) Get(key Value) Value {
	if t == nil {
		return Nil()
	}
	tk, _, ok := makeTableKey(key)
	if !ok {
		return Nil()
	}
	idx, exists := t.byKey[tk]
	if !exists || !t.entries[idx].Alive {
		return Nil()
	}
	return t.entries[idx].Val
}

// GetWithPos returns the value and authored source location for key.
func (t *Table) GetWithPos(key Value) (Value, int, int, bool) {
	if t == nil {
		return Nil(), 0, 0, false
	}
	tk, _, ok := makeTableKey(key)
	if !ok {
		return Nil(), 0, 0, false
	}
	idx, exists := t.byKey[tk]
	if !exists || !t.entries[idx].Alive {
		return Nil(), 0, 0, false
	}
	e := t.entries[idx]
	return e.Val, e.Line, e.Column, true
}

// GetString looks up a string key.
func (t *Table) GetString(key string) (Value, bool) {
	if t == nil {
		return Nil(), false
	}
	idx, exists := t.byKey[tableKey{kind: KindString, s: key}]
	if !exists || !t.entries[idx].Alive {
		return Nil(), false
	}
	return t.entries[idx].Val, true
}

// GetInt looks up an integer key.
func (t *Table) GetInt(idx int64) (Value, bool) {
	if t == nil {
		return Nil(), false
	}
	pos, exists := t.byKey[tableKey{kind: KindInt, i: idx}]
	if !exists || !t.entries[pos].Alive {
		return Nil(), false
	}
	return t.entries[pos].Val, true
}

// GetFolded finds the first live string-keyed entry matching key under ASCII
// case folding, preserving insertion order.
func (t *Table) GetFolded(key string) (Entry, bool) {
	if t == nil {
		return Entry{}, false
	}
	folded := foldASCII(key)
	for i := 0; i < len(t.entries); i++ {
		e := t.entries[i]
		if !e.Alive || e.Key.kind != KindString {
			continue
		}
		if foldASCII(e.Key.s) == folded {
			return Entry{Key: e.Key, Value: e.Val, Line: e.Line, Column: e.Column}, true
		}
	}
	return Entry{}, false
}

// Set assigns val at key (deleting the key when val.IsNil()).
func (t *Table) Set(key, val Value) error {
	return t.SetAt(key, val, 0, 0)
}

// SetAt assigns val at key while recording the source line and column.
func (t *Table) SetAt(key, val Value, line, col int) error {
	if t == nil {
		return &Error{Kind: ErrRuntime, Line: line, Column: col, Msg: "attempt to index nil table"}
	}
	tk, normKey, ok := makeTableKey(key)
	if !ok {
		if key.kind == KindNil {
			return &Error{Kind: ErrRuntime, Line: line, Column: col, Msg: "table index is nil"}
		}
		return &Error{Kind: ErrRuntime, Line: line, Column: col, Msg: "table index is NaN"}
	}
	if t.byKey == nil {
		t.byKey = make(map[tableKey]int)
	}

	idx, exists := t.byKey[tk]
	if val.IsNil() {
		if exists && t.entries[idx].Alive {
			t.entries[idx].Alive = false
			t.entries[idx].Val = Nil()
			t.deadCount++
			if t.activeIter == 0 && t.deadCount > len(t.entries)/2 {
				t.compact()
			}
		}
		return nil
	}

	if exists {
		if t.entries[idx].Alive {
			t.entries[idx].Val = val
			if line > 0 {
				t.entries[idx].Line = line
				t.entries[idx].Column = col
			}
			return nil
		}
		// Previously deleted key re-inserted: append at the tail to preserve
		// insertion order for newly added keys while keeping old slot tombstoned
		// only if an active iterator may reference it.
		t.entries = append(t.entries, tableEntry{
			Key:    normKey,
			Val:    val,
			Line:   line,
			Column: col,
			Alive:  true,
		})
		t.byKey[tk] = len(t.entries) - 1
		return nil
	}

	t.entries = append(t.entries, tableEntry{
		Key:    normKey,
		Val:    val,
		Line:   line,
		Column: col,
		Alive:  true,
	})
	t.byKey[tk] = len(t.entries) - 1
	return nil
}

// SetString assigns val at string key.
func (t *Table) SetString(key string, val Value) {
	_ = t.Set(String(key), val)
}

// SetInt assigns val at integer key.
func (t *Table) SetInt(idx int64, val Value) {
	_ = t.Set(Int64(idx), val)
}

// Append inserts val at t.Len() + 1.
func (t *Table) Append(val Value) {
	_ = t.Set(Int64(t.Len()+1), val)
}

func (t *Table) compact() {
	live := make([]tableEntry, 0, len(t.entries)-t.deadCount)
	newIndex := make(map[tableKey]int, len(t.entries)-t.deadCount)
	for i := 0; i < len(t.entries); i++ {
		e := t.entries[i]
		if !e.Alive {
			continue
		}
		tk, _, ok := makeTableKey(e.Key)
		if !ok {
			continue
		}
		newIndex[tk] = len(live)
		live = append(live, e)
	}
	t.entries = live
	t.byKey = newIndex
	t.deadCount = 0
}

// Len returns a Lua 5.4 border #t for the integer sequence starting at 1.
func (t *Table) Len() int64 {
	if t == nil {
		return 0
	}
	if v, ok := t.GetInt(1); !ok || v.IsNil() {
		return 0
	}
	lo := int64(1)
	hi := int64(2)
	for {
		if v, ok := t.GetInt(hi); !ok || v.IsNil() {
			break
		}
		lo = hi
		if hi > math.MaxInt64/2 {
			hi = math.MaxInt64
			if v, ok := t.GetInt(hi); ok && !v.IsNil() {
				return math.MaxInt64
			}
			break
		}
		hi *= 2
	}
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if v, ok := t.GetInt(mid); !ok || v.IsNil() {
			hi = mid
		} else {
			lo = mid
		}
	}
	return lo
}

// KeyCount returns the number of live entries in t.
func (t *Table) KeyCount() int {
	if t == nil {
		return 0
	}
	return len(t.entries) - t.deadCount
}

// Keys returns all live keys in insertion order.
func (t *Table) Keys() []Value {
	if t == nil {
		return nil
	}
	out := make([]Value, 0, t.KeyCount())
	for i := 0; i < len(t.entries); i++ {
		if t.entries[i].Alive {
			out = append(out, t.entries[i].Key)
		}
	}
	return out
}

// StringKeys returns all live string keys in insertion order.
func (t *Table) StringKeys() []string {
	if t == nil {
		return nil
	}
	out := make([]string, 0, t.KeyCount())
	for i := 0; i < len(t.entries); i++ {
		if t.entries[i].Alive && t.entries[i].Key.kind == KindString {
			out = append(out, t.entries[i].Key.s)
		}
	}
	return out
}

// Entries returns all live entries in insertion order.
func (t *Table) Entries() []Entry {
	if t == nil {
		return nil
	}
	out := make([]Entry, 0, t.KeyCount())
	for i := 0; i < len(t.entries); i++ {
		e := t.entries[i]
		if e.Alive {
			out = append(out, Entry{
				Key:    e.Key,
				Value:  e.Val,
				Line:   e.Line,
				Column: e.Column,
			})
		}
	}
	return out
}

// Array returns the sequence elements t[1]..t[t.Len()].
func (t *Table) Array() []Value {
	if t == nil {
		return nil
	}
	n := t.Len()
	if n <= 0 {
		return nil
	}
	out := make([]Value, 0, n)
	for i := int64(1); i <= n; i++ {
		out = append(out, t.Get(Int64(i)))
	}
	return out
}

// Pairs returns all live entries in deterministic insertion order.
func (t *Table) Pairs() []Entry {
	return t.Entries()
}

// IPairs returns sequential 1-based entries up to the first nil value.
func (t *Table) IPairs() []Entry {
	if t == nil {
		return nil
	}
	var out []Entry
	for i := int64(1); ; i++ {
		v, ok := t.GetInt(i)
		if !ok || v.IsNil() {
			break
		}
		_, line, col, _ := t.GetWithPos(Int64(i))
		out = append(out, Entry{
			Key:    Int64(i),
			Value:  v,
			Line:   line,
			Column: col,
		})
	}
	return out
}

// Next implements Lua's next(t, key) traversal in deterministic insertion order.
func (t *Table) Next(key Value) (Value, Value, bool, error) {
	if t == nil {
		return Nil(), Nil(), false, &Error{Kind: ErrRuntime, Msg: "bad argument #1 to 'next' (table expected)"}
	}
	start := 0
	if !key.IsNil() {
		tk, _, ok := makeTableKey(key)
		if !ok {
			return Nil(), Nil(), false, &Error{Kind: ErrRuntime, Msg: "invalid key to 'next'"}
		}
		idx, exists := t.byKey[tk]
		if !exists {
			return Nil(), Nil(), false, &Error{Kind: ErrRuntime, Msg: "invalid key to 'next'"}
		}
		start = idx + 1
	}
	for i := start; i < len(t.entries); i++ {
		if t.entries[i].Alive {
			return t.entries[i].Key, t.entries[i].Val, true, nil
		}
	}
	return Nil(), Nil(), false, nil
}
