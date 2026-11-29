package bos

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/nanolathe-gg/nanolathe/internal/cob"
)

const (
	maxDecompileSlots       = 4096
	maxDecompileExprDepth   = 1024
	maxDecompileNesting     = 128
	maxDecompileOutputBytes = 32 << 20
)

// Decompile converts a COB v4 *cob.Program back into cleanly indented BOS source
// with lossless angle/distance round-tripping and structured control flow.
func Decompile(prog *cob.Program) (string, error) {
	if prog == nil {
		return "", fmt.Errorf("bos: decompile: nil program")
	}
	if err := cob.ValidateProgram(prog); err != nil {
		return "", err
	}
	scriptNames := prog.ScriptNames()
	if len(scriptNames) != len(prog.ScriptsByID) {
		return "", fmt.Errorf("bos: decompile: script names count %d != ScriptsByID count %d", len(scriptNames), len(prog.ScriptsByID))
	}

	// Build unique sorted entry points to determine each function's end PC.
	var sortedStarts []int
	for _, s := range prog.ScriptsByID {
		if s < 0 || (len(prog.Code) > 0 && s >= len(prog.Code)) || (len(prog.Code) == 0 && s != 0) {
			return "", fmt.Errorf("bos: decompile: script entry %d out of bounds (codeLen %d)", s, len(prog.Code))
		}
		sortedStarts = append(sortedStarts, s)
	}
	sort.Ints(sortedStarts)

	fnEndFor := func(start int) int {
		if len(prog.Code) == 0 {
			return 0
		}
		idx := sort.SearchInts(sortedStarts, start+1)
		if idx < len(sortedStarts) {
			return sortedStarts[idx]
		}
		return len(prog.Code)
	}

	// Disassemble and validate every function first, and gather caller arg counts.
	callerMaxArgc := make([]int, len(prog.ScriptsByID))
	decodedFuncs := make([][]decInstr, len(prog.ScriptsByID))
	fnEnds := make([]int, len(prog.ScriptsByID))
	for id, start := range prog.ScriptsByID {
		end := fnEndFor(start)
		fnEnds[id] = end
		instrs, err := decodeInstructions(prog.Code, start, end)
		if err != nil {
			return "", fmt.Errorf("bos: decompile script %q: %w", scriptNames[id], err)
		}
		decodedFuncs[id] = instrs
		for _, ins := range instrs {
			if ins.op == 0x10061000 || ins.op == 0x10062000 {
				calleeID := int(ins.op1)
				argc := int(ins.op2)
				if calleeID >= 0 && calleeID < len(callerMaxArgc) && argc > callerMaxArgc[calleeID] {
					callerMaxArgc[calleeID] = argc
				}
			}
		}
	}

	// Assign collision-free static variable names.
	usedGlobal := make(map[string]bool) // indexed only; NEVER range over
	markGlobal := func(name string) {
		usedGlobal[strings.ToLower(name)] = true
	}
	for _, kw := range bosReservedWords {
		markGlobal(kw)
	}
	for _, p := range prog.Pieces {
		markGlobal(p)
	}
	for _, sn := range scriptNames {
		markGlobal(sn)
	}

	staticNames := make([]string, prog.Statics)
	for i := 0; i < prog.Statics; i++ {
		cand := fmt.Sprintf("Static_Var_%d", i+1)
		for usedGlobal[strings.ToLower(cand)] {
			cand = "_" + cand
		}
		staticNames[i] = cand
		markGlobal(cand)
	}

	var b strings.Builder
	b.WriteString("#include \"sfxtype.h\"\n")
	b.WriteString("#include \"exptype.h\"\n")

	if len(prog.Pieces) > 0 {
		b.WriteString("\npiece ")
		b.WriteString(strings.Join(prog.Pieces, ", "))
		b.WriteString(";\n")
	}
	if len(staticNames) > 0 {
		b.WriteString("\nstatic-var ")
		b.WriteString(strings.Join(staticNames, ", "))
		b.WriteString(";\n")
	}
	if b.Len() > maxDecompileOutputBytes {
		return "", fmt.Errorf("bos: decompile output exceeds limit %d bytes", maxDecompileOutputBytes)
	}

	for id, name := range scriptNames {
		start := prog.ScriptsByID[id]
		end := fnEnds[id]
		src, err := decompileFunction(prog, scriptNames, staticNames, usedGlobal, id, name, start, end, decodedFuncs[id], callerMaxArgc[id], b.Len())
		if err != nil {
			return "", fmt.Errorf("bos: decompile script %q: %w", name, err)
		}
		b.WriteByte('\n')
		b.WriteString(src)
		if b.Len() > maxDecompileOutputBytes {
			return "", fmt.Errorf("bos: decompile output exceeds limit %d bytes", maxDecompileOutputBytes)
		}
	}

	return b.String(), nil
}

var bosReservedWords = []string{
	"piece", "static-var", "var", "if", "else", "while", "for", "do",
	"return", "goto", "turn", "turn-now", "move", "move-now", "spin",
	"stop-spin", "wait-for-turn", "wait-for-move", "sleep", "show", "hide",
	"cache", "dont-cache", "shade", "dont-shade", "dont-shadow", "emit-sfx",
	"explode", "call-script", "start-script", "signal", "set-signal-mask",
	"set", "get", "attach-unit", "drop-unit", "rand", "to", "around", "along",
	"speed", "now", "accelerate", "decelerate", "from", "type",
	"x-axis", "y-axis", "z-axis", "and", "or", "not", "true", "false",
}

type decInstr struct {
	pc   int
	word uint32
	op   uint32
	mode uint32
	op1  uint32
	op2  uint32
}

func decodeInstructions(code []uint32, start, end int) ([]decInstr, error) {
	if start == end {
		return nil, nil
	}
	var out []decInstr
	boundaries := make(map[int]bool) // indexed only; NEVER range over
	for pc := start; pc < end; {
		word := code[pc]
		op := word & 0x100FF000
		if op == 0x10072000 || op == 0x10073000 {
			return nil, fmt.Errorf("TAK-only opcode %#x at pc %d is not supported", op, pc)
		}
		n, ok := vmInstructionLength(op)
		if !ok {
			return nil, fmt.Errorf("unknown COB opcode %#x at pc %d", word, pc)
		}
		if pc+n > end {
			return nil, fmt.Errorf("truncated COB opcode %#x at pc %d (need %d words, end %d)", word, pc, n, end)
		}
		boundaries[pc] = true
		ins := decInstr{
			pc:   pc,
			word: word,
			op:   op,
			mode: word & 0x7,
		}
		if n >= 2 {
			ins.op1 = code[pc+1]
		}
		if n >= 3 {
			ins.op2 = code[pc+2]
		}
		out = append(out, ins)
		pc += n
	}

	for _, ins := range out {
		if ins.op == 0x10064000 || ins.op == 0x10066000 {
			tgt := int(ins.op1)
			if tgt < start || tgt > end {
				return nil, fmt.Errorf("jump target %d at pc %d outside function [%d, %d]", tgt, ins.pc, start, end)
			}
			if tgt < end && !boundaries[tgt] {
				return nil, fmt.Errorf("jump target %d at pc %d does not land on an instruction boundary", tgt, ins.pc)
			}
		}
	}
	return out, nil
}

func vmInstructionLength(op uint32) (int, bool) {
	switch op {
	case 0x10001000, 0x10002000, 0x10003000, 0x10004000, 0x1000B000, 0x1000C000,
		0x10011000, 0x10012000, 0x10061000, 0x10062000, 0x10063000:
		return 3, true
	case 0x10005000, 0x10006000, 0x10007000, 0x10008000, 0x10009000, 0x1000A000,
		0x1000D000, 0x1000E000, 0x1000F000, 0x10021000, 0x10023000, 0x10064000,
		0x10066000, 0x10071000:
		return 2, true
	case 0x10013000, 0x10022000, 0x10024000,
		0x10031000, 0x10032000, 0x10033000, 0x10034000, 0x10035000, 0x10036000, 0x10037000, 0x10038000,
		0x10041000, 0x10042000, 0x10043000, 0x10044000, 0x10045000,
		0x10051000, 0x10052000, 0x10053000, 0x10054000, 0x10055000, 0x10056000, 0x10057000, 0x10058000, 0x10059000, 0x1005A000,
		0x10065000, 0x10067000, 0x10068000,
		0x10082000, 0x10083000, 0x10084000:
		return 1, true
	default:
		return 0, false
	}
}

func decompileFunction(
	prog *cob.Program,
	scriptNames []string,
	staticNames []string,
	usedGlobal map[string]bool,
	fnID int,
	fnName string,
	start, end int,
	instrs []decInstr,
	callerMaxArgc int,
	priorBytes int,
) (string, error) {
	// Determine earliest jump target so we never skip past a jump target in prologue.
	earliestJump := end
	for _, ins := range instrs {
		if ins.op == 0x10064000 || ins.op == 0x10066000 {
			tgt := int(ins.op1)
			if tgt < earliestJump {
				earliestJump = tgt
			}
		}
	}

	allocCount := 0
	for allocCount < len(instrs) && instrs[allocCount].op == 0x10022000 && instrs[allocCount].pc < earliestJump {
		allocCount++
	}
	bodyInstrs := instrs[allocCount:]

	// Analyze local references.
	if allocCount > maxDecompileSlots {
		return "", fmt.Errorf("local variable allocation count %d exceeds supported limit %d", allocCount, maxDecompileSlots)
	}
	maxLocalRef := -1
	written := make([]bool, 64)
	readBeforeWrite := make([]bool, 64)
	ensureCap := func(slot int) {
		for len(written) <= slot {
			written = append(written, false)
			readBeforeWrite = append(readBeforeWrite, false)
		}
	}
	for _, ins := range bodyInstrs {
		if (ins.op == 0x10021000 && ins.mode == 2) || (ins.op == 0x10023000 && ins.mode == 2) {
			if int32(ins.op1) < 0 || ins.op1 >= maxDecompileSlots {
				return "", fmt.Errorf("local variable slot %d out of supported bounds [0, %d)", int32(ins.op1), maxDecompileSlots)
			}
			slot := int(ins.op1)
			if slot > maxLocalRef {
				maxLocalRef = slot
			}
			ensureCap(slot)
			if ins.op == 0x10021000 && !written[slot] {
				readBeforeWrite[slot] = true
			} else if ins.op == 0x10023000 {
				written[slot] = true
			}
		}
		if ins.op == 0x10061000 || ins.op == 0x10062000 {
			if int32(ins.op2) < 0 || ins.op2 >= maxDecompileSlots {
				return "", fmt.Errorf("call argument count %d out of supported bounds [0, %d)", int32(ins.op2), maxDecompileSlots)
			}
		}
	}

	totalLocals := allocCount
	if maxLocalRef+1 > totalLocals {
		totalLocals = maxLocalRef + 1
	}

	highestRBW := -1
	for i := 0; i < totalLocals && i < len(readBeforeWrite); i++ {
		if readBeforeWrite[i] {
			highestRBW = i
		}
	}

	paramCount := 0
	cbParams, isCB := lookupCallbackSignature(fnName)
	if isCB {
		if fnName == "StartBuilding" {
			if totalLocals >= 1 && (highestRBW >= 0 || callerMaxArgc >= 1) {
				paramCount = 1
			}
		} else {
			paramCount = len(cbParams)
			if callerMaxArgc > paramCount {
				paramCount = callerMaxArgc
			}
			if highestRBW+1 > paramCount {
				paramCount = highestRBW + 1
			}
			if paramCount > totalLocals {
				paramCount = totalLocals
			}
		}
	} else {
		paramCount = callerMaxArgc
		if highestRBW+1 > paramCount {
			paramCount = highestRBW + 1
		}
		if paramCount > totalLocals {
			paramCount = totalLocals
		}
	}

	// Assign collision-free local names.
	usedLocal := make(map[string]bool) // indexed only; NEVER range over
	localNames := make([]string, totalLocals)
	allocLocalName := func(preferred string) string {
		cand := preferred
		for usedGlobal[strings.ToLower(cand)] || usedLocal[strings.ToLower(cand)] {
			cand = "_" + cand
		}
		usedLocal[strings.ToLower(cand)] = true
		return cand
	}
	for i := 0; i < paramCount; i++ {
		if isCB && i < len(cbParams) {
			localNames[i] = allocLocalName(cbParams[i])
		} else {
			localNames[i] = allocLocalName(fmt.Sprintf("p%d", i))
		}
	}
	for i := paramCount; i < totalLocals; i++ {
		localNames[i] = allocLocalName(fmt.Sprintf("v%d", i-paramCount))
	}

	// Build CFG and reconstruct structured BOS statements.
	stmts, err := buildFunctionAST(prog, scriptNames, staticNames, localNames, end, bodyInstrs)
	if err != nil {
		return "", err
	}

	// Omit redundant trailing `return 0;` at the very end of the function;
	// bos.Compile emits `push 0; return;` automatically when falling off the end.
	if len(stmts) > 0 {
		if ret, ok := stmts[len(stmts)-1].(astReturn); ok {
			if c, isInt := ret.val.(exprInt); isInt && c.val == 0 {
				stmts = stmts[:len(stmts)-1]
			}
		}
	}

	// Collect which labels are actually targeted by emitted gotos.
	usedLabels := make(map[string]bool) // indexed only; NEVER range over
	collectUsedLabels(stmts, usedLabels)

	var b strings.Builder
	b.WriteString(fnName)
	b.WriteByte('(')
	if paramCount > 0 {
		b.WriteString(strings.Join(localNames[:paramCount], ", "))
	}
	b.WriteString(")\n{\n")
	if totalLocals > paramCount {
		b.WriteString("\tvar ")
		b.WriteString(strings.Join(localNames[paramCount:], ", "))
		b.WriteString(";\n")
	}

	ctx := &renderCtx{
		pieces:      prog.Pieces,
		staticNames: staticNames,
		localNames:  localNames,
		scriptNames: scriptNames,
		usedLabels:  usedLabels,
		priorBytes:  priorBytes,
		maxBytes:    maxDecompileOutputBytes,
	}
	if err := renderStmts(&b, stmts, 1, ctx); err != nil {
		return "", err
	}
	b.WriteString("}\n")
	if err := ctx.checkBudget(&b); err != nil {
		return "", err
	}
	return b.String(), nil
}

// ---------------------------------------------------------------------------
// AST nodes
// ---------------------------------------------------------------------------

type exprNode interface{ isExpr() }

type exprInt struct{ val int32 }
type exprLocal struct{ slot int }
type exprStatic struct{ slot int }
type exprScratch struct{}
type exprUnary struct {
	op    string
	inner exprNode
}
type exprBinary struct {
	op          string
	left, right exprNode
}
type exprRand struct{ lo, hi exprNode }
type exprGet struct {
	port exprNode
	args []exprNode
}
type exprCargoContains struct{ id exprNode }
type exprCarrierID struct{}

func (exprInt) isExpr()           {}
func (exprLocal) isExpr()         {}
func (exprStatic) isExpr()        {}
func (exprScratch) isExpr()       {}
func (exprUnary) isExpr()         {}
func (exprBinary) isExpr()        {}
func (exprRand) isExpr()          {}
func (exprGet) isExpr()           {}
func (exprCargoContains) isExpr() {}
func (exprCarrierID) isExpr()     {}

type astStmt interface{ isStmt() }

type astLabel struct{ name string }
type astGoto struct{ target string }
type astIf struct {
	cond     exprNode
	thenBody []astStmt
	elseBody []astStmt
}
type astWhile struct {
	cond exprNode
	body []astStmt
}
type astReturn struct{ val exprNode }
type astAssign struct {
	isLocal bool
	slot    int
	val     exprNode
}
type astMove struct {
	piece, axis int
	isNow       bool
	target      exprNode
	speed       exprNode
}
type astTurn struct {
	piece, axis int
	isNow       bool
	target      exprNode
	speed       exprNode
}
type astSpin struct {
	piece, axis int
	speed       exprNode
	accel       exprNode
}
type astStopSpin struct {
	piece, axis int
	decel       exprNode
}
type astWaitTurn struct{ piece, axis int }
type astWaitMove struct{ piece, axis int }
type astPieceFlag struct {
	kw    string
	piece int
}
type astEmitSFX struct {
	piece int
	sfx   exprNode
}
type astExplode struct {
	piece int
	flags exprNode
}
type astSleep struct{ dur exprNode }
type astCall struct {
	isStart  bool
	scriptID int
	args     []exprNode
}
type astSignal struct{ mask exprNode }
type astSetSignalMask struct{ mask exprNode }
type astSet struct{ port, val exprNode }
type astAttach struct{ unit, piece exprNode }
type astDrop struct{ unit exprNode }
type astLegacyEffect struct {
	piece int
	a, b  exprNode
}
type astPopN struct {
	ignored, count int32
	args           []exprNode
}

func (astLabel) isStmt()         {}
func (astGoto) isStmt()          {}
func (astIf) isStmt()            {}
func (astWhile) isStmt()         {}
func (astReturn) isStmt()        {}
func (astAssign) isStmt()        {}
func (astMove) isStmt()          {}
func (astTurn) isStmt()          {}
func (astSpin) isStmt()          {}
func (astStopSpin) isStmt()      {}
func (astWaitTurn) isStmt()      {}
func (astWaitMove) isStmt()      {}
func (astPieceFlag) isStmt()     {}
func (astEmitSFX) isStmt()       {}
func (astExplode) isStmt()       {}
func (astSleep) isStmt()         {}
func (astCall) isStmt()          {}
func (astSignal) isStmt()        {}
func (astSetSignalMask) isStmt() {}
func (astSet) isStmt()           {}
func (astAttach) isStmt()        {}
func (astDrop) isStmt()          {}
func (astLegacyEffect) isStmt()  {}
func (astPopN) isStmt()          {}

// ---------------------------------------------------------------------------
// Basic-block construction & symbolic stack simulation
// ---------------------------------------------------------------------------

type blockTerm uint8

const (
	termFallthrough blockTerm = iota
	termJump
	termJumpIfFalse
	termReturn
)

type decBlock struct {
	id        int
	startPC   int
	stmts     []astStmt
	term      blockTerm
	cond      exprNode // for termJumpIfFalse
	targetBlk int      // for termJump / termJumpIfFalse
	fallBlk   int      // for termFallthrough / termJumpIfFalse
}

func buildFunctionAST(
	prog *cob.Program,
	scriptNames []string,
	staticNames []string,
	localNames []string,
	fnEnd int,
	instrs []decInstr,
) ([]astStmt, error) {
	if len(instrs) == 0 {
		return nil, nil
	}
	// Mark basic-block leaders.
	leaders := make(map[int]bool) // indexed only; NEVER range over
	leaders[instrs[0].pc] = true
	for i, ins := range instrs {
		if ins.op == 0x10064000 || ins.op == 0x10066000 {
			tgt := int(ins.op1)
			if tgt < fnEnd {
				leaders[tgt] = true
			}
			if i+1 < len(instrs) {
				leaders[instrs[i+1].pc] = true
			}
		} else if ins.op == 0x10065000 {
			if i+1 < len(instrs) {
				leaders[instrs[i+1].pc] = true
			}
		}
	}

	var rawRanges [][2]int // [startIdx, endIdx) into instrs
	curStart := 0
	for i := 1; i < len(instrs); i++ {
		if leaders[instrs[i].pc] {
			rawRanges = append(rawRanges, [2]int{curStart, i})
			curStart = i
		}
	}
	rawRanges = append(rawRanges, [2]int{curStart, len(instrs)})

	pcToBlk := make(map[int]int) // indexed only; NEVER range over
	for bi, r := range rawRanges {
		pcToBlk[instrs[r[0]].pc] = bi
	}
	exitBlk := len(rawRanges)
	pcToBlk[fnEnd] = exitBlk

	type stackExpr struct {
		node  exprNode
		depth int
	}

	blocks := make([]decBlock, len(rawRanges))
	for bi, r := range rawRanges {
		blkInstrs := instrs[r[0]:r[1]]
		blk := decBlock{
			id:        bi,
			startPC:   blkInstrs[0].pc,
			targetBlk: -1,
			fallBlk:   bi + 1,
		}
		var stack []stackExpr
		pop := func() stackExpr {
			if len(stack) == 0 {
				return stackExpr{node: exprScratch{}, depth: 1}
			}
			v := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			return v
		}
		push := func(e exprNode, depth int) error {
			if depth > maxDecompileExprDepth {
				return fmt.Errorf("expression nesting depth exceeds limit %d", maxDecompileExprDepth)
			}
			stack = append(stack, stackExpr{node: e, depth: depth})
			return nil
		}
		maxDepth2 := func(a, b int) int {
			if a > b {
				return a
			}
			return b
		}

		for _, ins := range blkInstrs {
			switch ins.op {
			case 0x10021000: // push
				switch ins.mode {
				case 1:
					if err := push(exprInt{val: int32(ins.op1)}, 1); err != nil {
						return nil, err
					}
				case 2:
					if err := push(exprLocal{slot: int(ins.op1)}, 1); err != nil {
						return nil, err
					}
				case 4:
					if err := push(exprStatic{slot: int(ins.op1)}, 1); err != nil {
						return nil, err
					}
				default:
					if err := push(exprScratch{}, 1); err != nil {
						return nil, err
					}
				}
			case 0x10022000: // alloc-local mid-body (rare)
				// no-op in AST
			case 0x10023000: // pop
				switch ins.mode {
				case 2:
					val := pop()
					blk.stmts = append(blk.stmts, astAssign{isLocal: true, slot: int(ins.op1), val: val.node})
				case 4:
					val := pop()
					blk.stmts = append(blk.stmts, astAssign{isLocal: false, slot: int(ins.op1), val: val.node})
				}
			case 0x10024000: // discard
				_ = pop()
			case 0x10031000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"+", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10032000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"-", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10033000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"*", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10034000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"/", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10035000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"&", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10036000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"|", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10037000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"^", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10038000:
				a := pop()
				if err := push(exprUnary{"~", a.node}, a.depth+1); err != nil {
					return nil, err
				}
			case 0x10041000:
				hi := pop()
				lo := pop()
				if err := push(exprRand{lo.node, hi.node}, maxDepth2(lo.depth, hi.depth)+1); err != nil {
					return nil, err
				}
			case 0x10042000:
				id := pop()
				if err := push(exprGet{port: id.node}, id.depth+1); err != nil {
					return nil, err
				}
			case 0x10043000:
				a3 := pop()
				a2 := pop()
				a1 := pop()
				a0 := pop()
				id := pop()
				rawArgs := []stackExpr{a0, a1, a2, a3}
				args := trimGetArgs(id.node, []exprNode{a0.node, a1.node, a2.node, a3.node})
				maxD := id.depth
				for ai := 0; ai < len(args); ai++ {
					maxD = maxDepth2(maxD, rawArgs[ai].depth)
				}
				if err := push(exprGet{port: id.node, args: args}, maxD+1); err != nil {
					return nil, err
				}
			case 0x10044000:
				id := pop()
				if err := push(exprCargoContains{id: id.node}, id.depth+1); err != nil {
					return nil, err
				}
			case 0x10045000:
				if err := push(exprCarrierID{}, 1); err != nil {
					return nil, err
				}
			case 0x10051000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"<", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10052000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"<=", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10053000:
				b := pop()
				a := pop()
				if err := push(exprBinary{">", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10054000:
				b := pop()
				a := pop()
				if err := push(exprBinary{">=", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10055000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"==", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10056000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"!=", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10057000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"&&", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10058000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"||", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x10059000:
				b := pop()
				a := pop()
				if err := push(exprBinary{"^^", a.node, b.node}, maxDepth2(a.depth, b.depth)+1); err != nil {
					return nil, err
				}
			case 0x1005A000:
				a := pop()
				if err := push(exprUnary{"!", a.node}, a.depth+1); err != nil {
					return nil, err
				}
			case 0x10001000: // move
				target := pop()
				speed := pop()
				blk.stmts = append(blk.stmts, astMove{piece: int(ins.op1), axis: int(ins.op2), target: target.node, speed: speed.node})
			case 0x1000B000: // move-now
				target := pop()
				blk.stmts = append(blk.stmts, astMove{piece: int(ins.op1), axis: int(ins.op2), isNow: true, target: target.node})
			case 0x10002000: // turn
				target := pop()
				speed := pop()
				blk.stmts = append(blk.stmts, astTurn{piece: int(ins.op1), axis: int(ins.op2), target: target.node, speed: speed.node})
			case 0x1000C000: // turn-now
				target := pop()
				blk.stmts = append(blk.stmts, astTurn{piece: int(ins.op1), axis: int(ins.op2), isNow: true, target: target.node})
			case 0x10003000: // spin
				speed := pop()
				accel := pop()
				blk.stmts = append(blk.stmts, astSpin{piece: int(ins.op1), axis: int(ins.op2), speed: speed.node, accel: accel.node})
			case 0x10004000: // stop-spin
				decel := pop()
				blk.stmts = append(blk.stmts, astStopSpin{piece: int(ins.op1), axis: int(ins.op2), decel: decel.node})
			case 0x10011000:
				blk.stmts = append(blk.stmts, astWaitTurn{piece: int(ins.op1), axis: int(ins.op2)})
			case 0x10012000:
				blk.stmts = append(blk.stmts, astWaitMove{piece: int(ins.op1), axis: int(ins.op2)})
			case 0x10005000:
				blk.stmts = append(blk.stmts, astPieceFlag{"show", int(ins.op1)})
			case 0x10006000:
				blk.stmts = append(blk.stmts, astPieceFlag{"hide", int(ins.op1)})
			case 0x10007000:
				blk.stmts = append(blk.stmts, astPieceFlag{"cache", int(ins.op1)})
			case 0x10008000:
				blk.stmts = append(blk.stmts, astPieceFlag{"dont-cache", int(ins.op1)})
			case 0x1000A000:
				blk.stmts = append(blk.stmts, astPieceFlag{"dont-shadow", int(ins.op1)})
			case 0x1000D000:
				blk.stmts = append(blk.stmts, astPieceFlag{"shade", int(ins.op1)})
			case 0x1000E000:
				blk.stmts = append(blk.stmts, astPieceFlag{"dont-shade", int(ins.op1)})
			case 0x10009000:
				b := pop()
				a := pop()
				blk.stmts = append(blk.stmts, astLegacyEffect{piece: int(ins.op1), a: a.node, b: b.node})
			case 0x1000F000:
				sfx := pop()
				blk.stmts = append(blk.stmts, astEmitSFX{piece: int(ins.op1), sfx: sfx.node})
			case 0x10071000:
				flags := pop()
				blk.stmts = append(blk.stmts, astExplode{piece: int(ins.op1), flags: flags.node})
			case 0x10013000:
				dur := pop()
				blk.stmts = append(blk.stmts, astSleep{dur: dur.node})
			case 0x10061000, 0x10062000:
				argc := int(ins.op2)
				args := make([]exprNode, argc)
				for ai := argc - 1; ai >= 0; ai-- {
					args[ai] = pop().node
				}
				blk.stmts = append(blk.stmts, astCall{
					isStart:  ins.op == 0x10061000,
					scriptID: int(ins.op1),
					args:     args,
				})
			case 0x10063000:
				cnt := int32(ins.op2)
				var args []exprNode
				if cnt > 0 && cnt <= 4 {
					n := int(cnt)
					if len(stack) >= n {
						args = make([]exprNode, n)
						for ci := n - 1; ci >= 0; ci-- {
							args[ci] = pop().node
						}
					} else {
						for ci := 0; ci < n; ci++ {
							_ = pop()
						}
					}
				}
				blk.stmts = append(blk.stmts, astPopN{ignored: int32(ins.op1), count: cnt, args: args})
			case 0x10064000:
				blk.term = termJump
				blk.targetBlk = pcToBlk[int(ins.op1)]
			case 0x10066000:
				blk.term = termJumpIfFalse
				blk.cond = pop().node
				blk.targetBlk = pcToBlk[int(ins.op1)]
			case 0x10065000:
				val := pop()
				blk.term = termReturn
				blk.stmts = append(blk.stmts, astReturn{val: val.node})
			case 0x10067000:
				mask := pop()
				blk.stmts = append(blk.stmts, astSignal{mask: mask.node})
			case 0x10068000:
				mask := pop()
				blk.stmts = append(blk.stmts, astSetSignalMask{mask: mask.node})
			case 0x10082000:
				val := pop()
				port := pop()
				blk.stmts = append(blk.stmts, astSet{port: port.node, val: val.node})
			case 0x10083000:
				_ = pop() // dummy extra (0)
				piece := pop()
				unit := pop()
				blk.stmts = append(blk.stmts, astAttach{unit: unit.node, piece: piece.node})
			case 0x10084000:
				unit := pop()
				blk.stmts = append(blk.stmts, astDrop{unit: unit.node})
			}
		}
		blocks[bi] = blk
	}

	_ = prog
	_ = scriptNames
	_ = staticNames
	_ = localNames
	cfg := newCFGIndex(blocks, exitBlk)
	return structureRange(blocks, cfg, 0, exitBlk, exitBlk, 0), nil
}

func trimGetArgs(portExpr exprNode, args []exprNode) []exprNode {
	if c, ok := portExpr.(exprInt); ok {
		if _, nArgs, found := lookupEnginePort(c.val); found {
			// Keep at least nArgs; keep trailing non-zero if someone passed extra args.
			keep := nArgs
			for i := len(args) - 1; i >= keep; i-- {
				if ci, ok := args[i].(exprInt); !ok || ci.val != 0 {
					keep = i + 1
					break
				}
			}
			return args[:keep]
		}
	}
	keep := 0
	for i := len(args) - 1; i >= 0; i-- {
		if ci, ok := args[i].(exprInt); !ok || ci.val != 0 {
			keep = i + 1
			break
		}
	}
	return args[:keep]
}

// ---------------------------------------------------------------------------
// CFG structuring (if / else / while; goto fallback only when irreducible)
// ---------------------------------------------------------------------------

func labelNameForBlk(blocks []decBlock, blkID, exitBlk int) string {
	if blkID == exitBlk {
		return "label_exit"
	}
	return fmt.Sprintf("label_%d", blocks[blkID].startPC)
}

type cfgSegNode struct {
	minT    int
	max1    int
	max2    int
	condMax int
}

type cfgIndex struct {
	n                    int
	inf                  int
	tree                 []cfgSegNode
	exitCondJumpPrefix   []int
	exitUncondJumpPrefix []int
	incoming             [][]int
}

func combineCFGSeg(a, b cfgSegNode) cfgSegNode {
	minT := a.minT
	if b.minT < minT {
		minT = b.minT
	}
	max1 := a.max1
	if b.max1 > max1 {
		max1 = b.max1
	}
	condMax := a.condMax
	if b.condMax > condMax {
		condMax = b.condMax
	}
	max2 := -1
	cands := [4]int{a.max1, a.max2, b.max1, b.max2}
	for _, c := range cands {
		if c < max1 && c > max2 {
			max2 = c
		}
	}
	return cfgSegNode{minT: minT, max1: max1, max2: max2, condMax: condMax}
}

func newCFGIndex(blocks []decBlock, exitBlk int) *cfgIndex {
	n := len(blocks)
	inf := n + 10
	tree := make([]cfgSegNode, 2*n)
	exitCondJumpPrefix := make([]int, n+1)
	exitUncondJumpPrefix := make([]int, n+1)
	incoming := make([][]int, n)

	for i, blk := range blocks {
		exitCondJumpPrefix[i+1] = exitCondJumpPrefix[i]
		exitUncondJumpPrefix[i+1] = exitUncondJumpPrefix[i]
		node := cfgSegNode{minT: inf, max1: -1, max2: -1, condMax: -1}
		switch blk.term {
		case termJump:
			t := blk.targetBlk
			if t == exitBlk {
				exitUncondJumpPrefix[i+1]++
			} else {
				node = cfgSegNode{minT: t, max1: t, max2: -1, condMax: -1}
				if t >= 0 && t < n {
					incoming[t] = append(incoming[t], i)
				}
			}
		case termJumpIfFalse:
			t := blk.targetBlk
			if t == exitBlk {
				exitCondJumpPrefix[i+1]++
			} else {
				node = cfgSegNode{minT: t, max1: t, max2: -1, condMax: t}
				if t >= 0 && t < n {
					incoming[t] = append(incoming[t], i)
				}
			}
		}
		tree[n+i] = node
	}
	for i := n - 1; i >= 1; i-- {
		tree[i] = combineCFGSeg(tree[2*i], tree[2*i+1])
	}
	return &cfgIndex{
		n:                    n,
		inf:                  inf,
		tree:                 tree,
		exitCondJumpPrefix:   exitCondJumpPrefix,
		exitUncondJumpPrefix: exitUncondJumpPrefix,
		incoming:             incoming,
	}
}

func (idx *cfgIndex) queryRange(from, to int) cfgSegNode {
	res := cfgSegNode{minT: idx.inf, max1: -1, max2: -1, condMax: -1}
	l := from + idx.n
	r := to + idx.n
	for l < r {
		if l&1 != 0 {
			res = combineCFGSeg(res, idx.tree[l])
			l++
		}
		if r&1 != 0 {
			r--
			res = combineCFGSeg(res, idx.tree[r])
		}
		l >>= 1
		r >>= 1
	}
	return res
}

func (idx *cfgIndex) edgesStayWithin(blocks []decBlock, from, to, minAllow, maxAllow, exitBlk int, allowBackTo int) bool {
	if from >= to {
		return true
	}
	if from+1 < minAllow || to-1 > maxAllow {
		for i := from; i < to-1; i++ {
			if blocks[i].term == termFallthrough && (i+1 < minAllow || i+1 > maxAllow) {
				return false
			}
		}
	}
	if maxAllow != exitBlk {
		if idx.exitCondJumpPrefix[to]-idx.exitCondJumpPrefix[from] > 0 {
			return false
		}
		if allowBackTo != exitBlk && idx.exitUncondJumpPrefix[to]-idx.exitUncondJumpPrefix[from] > 0 {
			return false
		}
	}
	q := idx.queryRange(from, to)
	if q.minT < minAllow {
		return false
	}
	if q.max1 <= maxAllow {
		return true
	}
	if allowBackTo >= 0 && allowBackTo != exitBlk && q.max1 == allowBackTo && q.max2 <= maxAllow && q.condMax <= maxAllow {
		return true
	}
	return false
}

func (idx *cfgIndex) hasIncomingJump(from, to, target int) bool {
	if from >= to || target < 0 || target >= len(idx.incoming) {
		return false
	}
	srcs := idx.incoming[target]
	pos := sort.SearchInts(srcs, from)
	return pos < len(srcs) && srcs[pos] < to
}

func structureRange(blocks []decBlock, cfg *cfgIndex, start, stop, exitBlk, depth int) []astStmt {
	var out []astStmt
	for b := start; b < stop; {
		blk := blocks[b]

		if depth < maxDecompileNesting {
			// 1. Check `while (cond) { body }`:
			// Pure condition header (no statements before cond), jump-if-false to E (b < E <= stop),
			// and block E-1 ends in unconditional jump back to b.
			if blk.term == termJumpIfFalse && len(blk.stmts) == 0 && blk.targetBlk > b+1 && blk.targetBlk <= stop {
				E := blk.targetBlk
				back := E - 1
				if blocks[back].term == termJump && blocks[back].targetBlk == b {
					// Ensure no other block inside [b+1 .. back) jumps to b directly except back.
					// Also ensure all jumps in [b+1 .. back) stay inside [b+1 .. E].
					if cfg.edgesStayWithin(blocks, b+1, back, b+1, E, exitBlk, -1) &&
						!cfg.hasIncomingJump(b+1, back, b) {
						body := structureRange(blocks, cfg, b+1, back, exitBlk, depth+1)
						body = append(body, astLabel{name: labelNameForBlk(blocks, back, exitBlk)})
						body = append(body, blocks[back].stmts...)
						out = append(out, astLabel{name: labelNameForBlk(blocks, b, exitBlk)})
						out = append(out, astWhile{cond: blk.cond, body: body})
						b = E
						continue
					}
				}
			}

			// 2. Check `if (cond) { then } else { else }`:
			if blk.term == termJumpIfFalse && blk.targetBlk > b+1 && blk.targetBlk < stop {
				E := blk.targetBlk
				thenLast := E - 1
				if blocks[thenLast].term == termJump && blocks[thenLast].targetBlk > E && blocks[thenLast].targetBlk <= stop {
					J := blocks[thenLast].targetBlk
					if cfg.edgesStayWithin(blocks, b+1, thenLast, b+1, E, exitBlk, J) &&
						cfg.edgesStayWithin(blocks, E, J, E, J, exitBlk, -1) {
						thenBody := structureRange(blocks, cfg, b+1, thenLast, exitBlk, depth+1)
						thenBody = append(thenBody, astLabel{name: labelNameForBlk(blocks, thenLast, exitBlk)})
						thenBody = append(thenBody, blocks[thenLast].stmts...)
						elseBody := structureRange(blocks, cfg, E, J, exitBlk, depth+1)
						out = append(out, astLabel{name: labelNameForBlk(blocks, b, exitBlk)})
						out = append(out, blk.stmts...)
						out = append(out, astIf{cond: blk.cond, thenBody: thenBody, elseBody: elseBody})
						b = J
						continue
					}
				}
			}

			// 3. Check `if (cond) { then }`:
			// Note: handle both normal `E <= stop` and `E == exitBlk` when `stop == exitBlk`.
			if blk.term == termJumpIfFalse && blk.targetBlk > b+1 && blk.targetBlk <= stop {
				E := blk.targetBlk
				if cfg.edgesStayWithin(blocks, b+1, E, b+1, E, exitBlk, -1) {
					thenBody := structureRange(blocks, cfg, b+1, E, exitBlk, depth+1)
					out = append(out, astLabel{name: labelNameForBlk(blocks, b, exitBlk)})
					out = append(out, blk.stmts...)
					out = append(out, astIf{cond: blk.cond, thenBody: thenBody})
					b = E
					continue
				}
			}
		}

		// 4. Default sequential / fallback goto emission:
		out = append(out, astLabel{name: labelNameForBlk(blocks, b, exitBlk)})
		out = append(out, blk.stmts...)
		switch blk.term {
		case termJump:
			if blk.targetBlk != b+1 {
				if blk.targetBlk == exitBlk {
					out = append(out, astReturn{val: exprInt{0}})
				} else {
					out = append(out, astGoto{target: labelNameForBlk(blocks, blk.targetBlk, exitBlk)})
				}
			}
		case termJumpIfFalse:
			var targetStmt astStmt
			if blk.targetBlk == exitBlk {
				targetStmt = astReturn{val: exprInt{0}}
			} else {
				targetStmt = astGoto{target: labelNameForBlk(blocks, blk.targetBlk, exitBlk)}
			}
			out = append(out, astIf{
				cond:     exprUnary{op: "!", inner: blk.cond},
				thenBody: []astStmt{targetStmt},
			})
		}
		b++
	}
	return out
}

func collectUsedLabels(stmts []astStmt, used map[string]bool) {
	stack := [][]astStmt{stmts}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, s := range cur {
			switch s := s.(type) {
			case astGoto:
				used[s.target] = true
			case astIf:
				if len(s.thenBody) > 0 {
					stack = append(stack, s.thenBody)
				}
				if len(s.elseBody) > 0 {
					stack = append(stack, s.elseBody)
				}
			case astWhile:
				if len(s.body) > 0 {
					stack = append(stack, s.body)
				}
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Formatting & lossless constant round-tripping (pure int64, zero float64)
// ---------------------------------------------------------------------------

type renderCtx struct {
	pieces      []string
	staticNames []string
	localNames  []string
	scriptNames []string
	usedLabels  map[string]bool // indexed only; NEVER range over
	priorBytes  int
	maxBytes    int
}

func (c *renderCtx) checkBudget(b *strings.Builder) error {
	if c.maxBytes > 0 && c.priorBytes+b.Len() > c.maxBytes {
		return fmt.Errorf("bos: decompile output exceeds limit %d bytes", c.maxBytes)
	}
	return nil
}

func (c *renderCtx) pieceName(idx int) string {
	if idx >= 0 && idx < len(c.pieces) {
		return c.pieces[idx]
	}
	return fmt.Sprintf("%d", idx)
}

func axisName(axis int) string {
	switch axis {
	case 0:
		return "x-axis"
	case 1:
		return "y-axis"
	case 2:
		return "z-axis"
	default:
		return fmt.Sprintf("axis_%d", axis)
	}
}

func renderStmts(b *strings.Builder, stmts []astStmt, indent int, ctx *renderCtx) error {
	pad := strings.Repeat("\t", indent)
	for _, s := range stmts {
		if err := ctx.checkBudget(b); err != nil {
			return err
		}
		switch s := s.(type) {
		case astLabel:
			if ctx.usedLabels[s.name] {
				b.WriteString(pad)
				b.WriteString(s.name)
				b.WriteString(":\n")
			}
		case astGoto:
			b.WriteString(pad)
			b.WriteString("goto ")
			b.WriteString(s.target)
			b.WriteString(";\n")
		case astIf:
			b.WriteString(pad)
			b.WriteString("if (")
			if err := writeExpr(b, s.cond, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(")\n")
			b.WriteString(pad)
			b.WriteString("{\n")
			if err := renderStmts(b, s.thenBody, indent+1, ctx); err != nil {
				return err
			}
			b.WriteString(pad)
			b.WriteString("}\n")
			if len(s.elseBody) > 0 {
				b.WriteString(pad)
				b.WriteString("else\n")
				b.WriteString(pad)
				b.WriteString("{\n")
				if err := renderStmts(b, s.elseBody, indent+1, ctx); err != nil {
					return err
				}
				b.WriteString(pad)
				b.WriteString("}\n")
			}
		case astWhile:
			b.WriteString(pad)
			b.WriteString("while (")
			if err := writeExpr(b, s.cond, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(")\n")
			b.WriteString(pad)
			b.WriteString("{\n")
			if err := renderStmts(b, s.body, indent+1, ctx); err != nil {
				return err
			}
			b.WriteString(pad)
			b.WriteString("}\n")
		case astReturn:
			b.WriteString(pad)
			b.WriteString("return (")
			if err := writeExpr(b, s.val, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(");\n")
		case astAssign:
			b.WriteString(pad)
			if s.isLocal {
				if s.slot >= 0 && s.slot < len(ctx.localNames) {
					b.WriteString(ctx.localNames[s.slot])
				} else {
					fmt.Fprintf(b, "local_%d", s.slot)
				}
			} else {
				if s.slot >= 0 && s.slot < len(ctx.staticNames) {
					b.WriteString(ctx.staticNames[s.slot])
				} else {
					fmt.Fprintf(b, "static_%d", s.slot)
				}
			}
			b.WriteString(" = ")
			if err := writeExpr(b, s.val, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(";\n")
		case astMove:
			b.WriteString(pad)
			b.WriteString("move ")
			b.WriteString(ctx.pieceName(s.piece))
			b.WriteString(" to ")
			b.WriteString(axisName(s.axis))
			b.WriteByte(' ')
			if err := writeDistExpr(b, s.target, ctx); err != nil {
				return err
			}
			if s.isNow {
				b.WriteString(" now;\n")
			} else {
				b.WriteString(" speed ")
				if err := writeDistExpr(b, s.speed, ctx); err != nil {
					return err
				}
				b.WriteString(";\n")
			}
		case astTurn:
			b.WriteString(pad)
			b.WriteString("turn ")
			b.WriteString(ctx.pieceName(s.piece))
			b.WriteString(" to ")
			b.WriteString(axisName(s.axis))
			b.WriteByte(' ')
			if err := writeAngleExpr(b, s.target, ctx); err != nil {
				return err
			}
			if s.isNow {
				b.WriteString(" now;\n")
			} else {
				b.WriteString(" speed ")
				if err := writeAngleExpr(b, s.speed, ctx); err != nil {
					return err
				}
				b.WriteString(";\n")
			}
		case astSpin:
			b.WriteString(pad)
			b.WriteString("spin ")
			b.WriteString(ctx.pieceName(s.piece))
			b.WriteString(" around ")
			b.WriteString(axisName(s.axis))
			b.WriteString(" speed ")
			if err := writeAngleExpr(b, s.speed, ctx); err != nil {
				return err
			}
			if ci, ok := s.accel.(exprInt); ok && ci.val == 0 {
				b.WriteString(";\n")
			} else {
				b.WriteString(" accelerate ")
				if err := writeAngleExpr(b, s.accel, ctx); err != nil {
					return err
				}
				b.WriteString(";\n")
			}
		case astStopSpin:
			b.WriteString(pad)
			b.WriteString("stop-spin ")
			b.WriteString(ctx.pieceName(s.piece))
			b.WriteString(" around ")
			b.WriteString(axisName(s.axis))
			if ci, ok := s.decel.(exprInt); ok && ci.val == 0 {
				b.WriteString(";\n")
			} else {
				b.WriteString(" decelerate ")
				if err := writeAngleExpr(b, s.decel, ctx); err != nil {
					return err
				}
				b.WriteString(";\n")
			}
		case astWaitTurn:
			b.WriteString(pad)
			b.WriteString("wait-for-turn ")
			b.WriteString(ctx.pieceName(s.piece))
			b.WriteString(" around ")
			b.WriteString(axisName(s.axis))
			b.WriteString(";\n")
		case astWaitMove:
			b.WriteString(pad)
			b.WriteString("wait-for-move ")
			b.WriteString(ctx.pieceName(s.piece))
			b.WriteString(" along ")
			b.WriteString(axisName(s.axis))
			b.WriteString(";\n")
		case astPieceFlag:
			b.WriteString(pad)
			b.WriteString(s.kw)
			b.WriteByte(' ')
			b.WriteString(ctx.pieceName(s.piece))
			b.WriteString(";\n")
		case astEmitSFX:
			b.WriteString(pad)
			b.WriteString("emit-sfx ")
			if err := writeSFXExpr(b, s.sfx, ctx); err != nil {
				return err
			}
			b.WriteString(" from ")
			b.WriteString(ctx.pieceName(s.piece))
			b.WriteString(";\n")
		case astExplode:
			b.WriteString(pad)
			b.WriteString("explode ")
			b.WriteString(ctx.pieceName(s.piece))
			b.WriteString(" type ")
			if err := writeExplodeExpr(b, s.flags, ctx); err != nil {
				return err
			}
			b.WriteString(";\n")
		case astSleep:
			b.WriteString(pad)
			b.WriteString("sleep ")
			if err := writeExpr(b, s.dur, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(";\n")
		case astCall:
			b.WriteString(pad)
			if s.isStart {
				b.WriteString("start-script ")
			} else {
				b.WriteString("call-script ")
			}
			if s.scriptID >= 0 && s.scriptID < len(ctx.scriptNames) {
				b.WriteString(ctx.scriptNames[s.scriptID])
			} else {
				b.WriteString(fmt.Sprintf("script_%d", s.scriptID))
			}
			b.WriteByte('(')
			for ai, a := range s.args {
				if ai > 0 {
					b.WriteString(", ")
				}
				if err := writeExpr(b, a, 0, false, ctx); err != nil {
					return err
				}
			}
			b.WriteString(");\n")
		case astSignal:
			b.WriteString(pad)
			b.WriteString("signal ")
			if err := writeExpr(b, s.mask, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(";\n")
		case astSetSignalMask:
			b.WriteString(pad)
			b.WriteString("set-signal-mask ")
			if err := writeExpr(b, s.mask, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(";\n")
		case astSet:
			b.WriteString(pad)
			b.WriteString("set ")
			if err := writePortExpr(b, s.port, ctx); err != nil {
				return err
			}
			b.WriteString(" to ")
			if err := writeExpr(b, s.val, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(";\n")
		case astAttach:
			b.WriteString(pad)
			b.WriteString("attach-unit ")
			if err := writeExpr(b, s.unit, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(" to ")
			if err := writeExpr(b, s.piece, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(";\n")
		case astDrop:
			b.WriteString(pad)
			b.WriteString("drop-unit ")
			if err := writeExpr(b, s.unit, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(";\n")
		case astLegacyEffect:
			b.WriteString(pad)
			b.WriteString("__legacy_effect(")
			b.WriteString(ctx.pieceName(s.piece))
			b.WriteString(", ")
			if err := writeExpr(b, s.a, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(", ")
			if err := writeExpr(b, s.b, 0, false, ctx); err != nil {
				return err
			}
			b.WriteString(");\n")
		case astPopN:
			b.WriteString(pad)
			if len(s.args) > 0 {
				fmt.Fprintf(b, "__pop_n(%d, %d", s.ignored, s.count)
				for _, a := range s.args {
					b.WriteString(", ")
					if err := writeExpr(b, a, 0, false, ctx); err != nil {
						return err
					}
				}
				b.WriteString(");\n")
			} else {
				fmt.Fprintf(b, "__pop_n(%d, %d);\n", s.ignored, s.count)
			}
		}
	}
	return ctx.checkBudget(b)
}

func writeAngleExpr(b *strings.Builder, e exprNode, ctx *renderCtx) error {
	if c, ok := e.(exprInt); ok {
		b.WriteString(formatAngleConst(c.val))
		return ctx.checkBudget(b)
	}
	return writeExpr(b, e, 0, false, ctx)
}

func writeDistExpr(b *strings.Builder, e exprNode, ctx *renderCtx) error {
	if c, ok := e.(exprInt); ok {
		b.WriteString(formatDistConst(c.val))
		return ctx.checkBudget(b)
	}
	return writeExpr(b, e, 0, false, ctx)
}

func formatAngleConst(raw int32) string {
	n0 := (int64(raw) * 360) / 65536
	for n := n0 - 2; n <= n0+2; n++ {
		if int32((n*65536)/360) == raw {
			return "<" + strconv.FormatInt(n, 10) + ">"
		}
	}
	approx := (int64(raw)*360 + signInt64(int64(raw))*32768) / 65536
	return fmt.Sprintf("%d /* <%d> */", raw, approx)
}

func formatDistConst(raw int32) string {
	scales := []int64{1, 10, 100, 1000, 10000}
	for _, k := range scales {
		prod := int64(raw) * k
		if prod%163840 == 0 {
			n := prod / 163840
			if int32((n*163840)/k) == raw {
				return "[" + formatFixedInt(n, k) + "]"
			}
		}
	}
	approxTenths := (int64(raw)*10 + signInt64(int64(raw))*81920) / 163840
	return fmt.Sprintf("%d /* [%s] */", raw, formatFixedInt(approxTenths, 10))
}

func signInt64(v int64) int64 {
	if v < 0 {
		return -1
	}
	if v > 0 {
		return 1
	}
	return 0
}

func formatFixedInt(n, k int64) string {
	if k == 1 || n%k == 0 {
		return strconv.FormatInt(n/k, 10)
	}
	neg := n < 0
	if neg {
		n = -n
	}
	whole := n / k
	frac := n % k
	width := 0
	for kk := k; kk > 1; kk /= 10 {
		width++
	}
	fracStr := strconv.FormatInt(frac, 10)
	if len(fracStr) < width {
		fracStr = strings.Repeat("0", width-len(fracStr)) + fracStr
	}
	fracStr = strings.TrimRight(fracStr, "0")
	res := strconv.FormatInt(whole, 10)
	if fracStr != "" {
		res += "." + fracStr
	}
	if neg {
		return "-" + res
	}
	return res
}

func writeSFXExpr(b *strings.Builder, e exprNode, ctx *renderCtx) error {
	if c, ok := e.(exprInt); ok {
		if name, found := lookupSFXConstant(c.val); found {
			b.WriteString(name)
			return ctx.checkBudget(b)
		}
	}
	return writeExpr(b, e, 0, false, ctx)
}

func writeExplodeExpr(b *strings.Builder, e exprNode, ctx *renderCtx) error {
	return writeExpr(b, e, 0, true, ctx)
}

func writePortExpr(b *strings.Builder, e exprNode, ctx *renderCtx) error {
	if c, ok := e.(exprInt); ok {
		if name, _, found := lookupEnginePort(c.val); found {
			b.WriteString(name)
			return ctx.checkBudget(b)
		}
	}
	return writeExpr(b, e, 12, false, ctx)
}

func opPrecedence(op string) int {
	switch op {
	case "||":
		return 1
	case "^^":
		return 2
	case "&&":
		return 3
	case "|":
		return 4
	case "^":
		return 5
	case "&":
		return 6
	case "==", "!=":
		return 7
	case "<", "<=", ">", ">=":
		return 8
	case "+", "-":
		return 9
	case "*", "/":
		return 10
	}
	return 12
}

type fmtTask struct {
	text       string
	isText     bool
	expr       exprNode
	parentPrec int
	isExplode  bool
}

func writeExpr(b *strings.Builder, root exprNode, parentPrec int, isExplode bool, ctx *renderCtx) error {
	stack := []fmtTask{{expr: root, parentPrec: parentPrec, isExplode: isExplode}}
	for len(stack) > 0 {
		if err := ctx.checkBudget(b); err != nil {
			return err
		}
		t := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if t.isText {
			b.WriteString(t.text)
			continue
		}
		if t.isExplode {
			switch e := t.expr.(type) {
			case exprInt:
				if e.val > 0 {
					rem := e.val
					var parts []string
					for _, f := range explodeFlagDefs {
						if rem&f.val != 0 {
							parts = append(parts, f.name)
							rem &^= f.val
						}
					}
					if rem == 0 && len(parts) > 0 {
						b.WriteString(strings.Join(parts, " | "))
						continue
					}
				}
			case exprBinary:
				if e.op == "|" {
					if 4 < t.parentPrec {
						stack = append(stack, fmtTask{isText: true, text: ")"})
					}
					stack = append(stack,
						fmtTask{expr: e.right, parentPrec: 4, isExplode: true},
						fmtTask{isText: true, text: " | "},
						fmtTask{expr: e.left, parentPrec: 4, isExplode: true},
					)
					if 4 < t.parentPrec {
						stack = append(stack, fmtTask{isText: true, text: "("})
					}
					continue
				}
			}
		}
		switch e := t.expr.(type) {
		case exprInt:
			b.WriteString(strconv.FormatInt(int64(e.val), 10))
		case exprLocal:
			if e.slot >= 0 && e.slot < len(ctx.localNames) {
				b.WriteString(ctx.localNames[e.slot])
			} else {
				fmt.Fprintf(b, "local_%d", e.slot)
			}
		case exprStatic:
			if e.slot >= 0 && e.slot < len(ctx.staticNames) {
				b.WriteString(ctx.staticNames[e.slot])
			} else {
				fmt.Fprintf(b, "static_%d", e.slot)
			}
		case exprScratch:
			b.WriteByte('0')
		case exprUnary:
			if t.parentPrec > 11 {
				stack = append(stack, fmtTask{isText: true, text: ")"})
			}
			stack = append(stack,
				fmtTask{expr: e.inner, parentPrec: 11},
				fmtTask{isText: true, text: e.op},
			)
			if t.parentPrec > 11 {
				stack = append(stack, fmtTask{isText: true, text: "("})
			}
		case exprBinary:
			prec := opPrecedence(e.op)
			rightPrec := prec
			if e.op == "-" || e.op == "/" || e.op == "<" || e.op == "<=" || e.op == ">" || e.op == ">=" || e.op == "==" || e.op == "!=" {
				rightPrec = prec + 1
			} else if e.op == "*" && hasDivInMulChain(e.right) {
				rightPrec = prec + 1
			}
			if prec < t.parentPrec {
				stack = append(stack, fmtTask{isText: true, text: ")"})
			}
			stack = append(stack,
				fmtTask{expr: e.right, parentPrec: rightPrec},
				fmtTask{isText: true, text: " " + e.op + " "},
				fmtTask{expr: e.left, parentPrec: prec},
			)
			if prec < t.parentPrec {
				stack = append(stack, fmtTask{isText: true, text: "("})
			}
		case exprRand:
			stack = append(stack,
				fmtTask{isText: true, text: ")"},
				fmtTask{expr: e.hi, parentPrec: 0},
				fmtTask{isText: true, text: ", "},
				fmtTask{expr: e.lo, parentPrec: 0},
				fmtTask{isText: true, text: "rand("},
			)
		case exprGet:
			if len(e.args) > 0 {
				stack = append(stack, fmtTask{isText: true, text: ")"})
				for i := len(e.args) - 1; i >= 0; i-- {
					stack = append(stack, fmtTask{expr: e.args[i], parentPrec: 0})
					if i > 0 {
						stack = append(stack, fmtTask{isText: true, text: ", "})
					}
				}
				stack = append(stack, fmtTask{isText: true, text: "("})
			}
			if c, ok := e.port.(exprInt); ok {
				if name, _, found := lookupEnginePort(c.val); found {
					stack = append(stack, fmtTask{isText: true, text: name})
				} else {
					stack = append(stack, fmtTask{expr: e.port, parentPrec: 12})
				}
			} else {
				stack = append(stack, fmtTask{expr: e.port, parentPrec: 12})
			}
			stack = append(stack, fmtTask{isText: true, text: "get "})
		case exprCargoContains:
			stack = append(stack,
				fmtTask{isText: true, text: ")"},
				fmtTask{expr: e.id, parentPrec: 0},
				fmtTask{isText: true, text: "__cargo_contains("},
			)
		case exprCarrierID:
			b.WriteString("__carrier_identity()")
		default:
			b.WriteByte('0')
		}
	}
	return ctx.checkBudget(b)
}

func hasDivInMulChain(e exprNode) bool {
	stack := []exprNode{e}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for {
			b, ok := cur.(exprBinary)
			if !ok {
				break
			}
			if b.op == "/" {
				return true
			}
			if b.op != "*" {
				break
			}
			stack = append(stack, b.right)
			cur = b.left
		}
	}
	return false
}
