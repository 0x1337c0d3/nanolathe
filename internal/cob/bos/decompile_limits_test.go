package bos

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/nanolathe-gg/nanolathe/internal/cob"
)

func buildTestCOBv4(code []uint32) []byte {
	const headerSize = 44
	name := "Create\x00"
	offCode := uint32(headerSize)
	offScriptCodeIndex := offCode + uint32(len(code)*4)
	offScriptNameOff := offScriptCodeIndex + 4
	offPieceNameOff := offScriptNameOff + 4
	strStart := offPieceNameOff
	out := make([]byte, int(strStart)+len(name))
	binary.LittleEndian.PutUint32(out[0x00:], 4)
	binary.LittleEndian.PutUint32(out[0x04:], 1)
	binary.LittleEndian.PutUint32(out[0x0C:], uint32(len(code)))
	binary.LittleEndian.PutUint32(out[0x18:], offScriptCodeIndex)
	binary.LittleEndian.PutUint32(out[0x1C:], offScriptNameOff)
	binary.LittleEndian.PutUint32(out[0x20:], offPieceNameOff)
	binary.LittleEndian.PutUint32(out[0x24:], offCode)
	binary.LittleEndian.PutUint32(out[0x28:], strStart)
	for i, w := range code {
		binary.LittleEndian.PutUint32(out[int(offCode)+i*4:], w)
	}
	binary.LittleEndian.PutUint32(out[offScriptCodeIndex:], 0)
	binary.LittleEndian.PutUint32(out[offScriptNameOff:], strStart)
	copy(out[strStart:], name)
	return out
}

func TestDecompileBoundsDeepUnaryAndNestedIfCOB(t *testing.T) {
	t.Run("DeepUnaryChain", func(t *testing.T) {
		const n = 5000000
		code := make([]uint32, 0, n+3)
		code = append(code, 0x10021001, 1)
		for i := 0; i < n; i++ {
			code = append(code, 0x1005A000)
		}
		code = append(code, 0x10065000)
		prog, err := cob.Load(buildTestCOBv4(code))
		if err != nil {
			t.Fatalf("cob.Load failed: %v", err)
		}
		start := time.Now()
		_, err = Decompile(prog)
		if err == nil {
			t.Fatalf("expected Decompile to reject 5M unary chain")
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("Decompile took too long (%s) on 5M unary COB", elapsed)
		}
	})

	t.Run("DeepBinaryChain", func(t *testing.T) {
		const n = 500000
		code := make([]uint32, 0, n*3+3)
		code = append(code, 0x10021001, 1)
		for i := 0; i < n; i++ {
			code = append(code, 0x10021001, 1, 0x10031000)
		}
		code = append(code, 0x10065000)
		prog, err := cob.Load(buildTestCOBv4(code))
		if err != nil {
			t.Fatalf("cob.Load failed: %v", err)
		}
		start := time.Now()
		_, err = Decompile(prog)
		if err == nil {
			t.Fatalf("expected Decompile to reject 500k binary chain")
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("Decompile took too long (%s) on 500k binary COB", elapsed)
		}
	})

	t.Run("DeepNestedIfAmplification", func(t *testing.T) {
		const n = 100000
		endPC := uint32(n * 4)
		code := make([]uint32, 0, n*4+3)
		for i := 0; i < n; i++ {
			code = append(code, 0x10021001, 1, 0x10066000, endPC)
		}
		code = append(code, 0x10021001, 0, 0x10065000)
		prog, err := cob.Load(buildTestCOBv4(code))
		if err != nil {
			t.Fatalf("cob.Load failed: %v", err)
		}
		start := time.Now()
		out, err := Decompile(prog)
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Fatalf("Decompile took too long (%s) on 1.6MB nested-if COB", elapsed)
		}
		if err == nil && len(out) > 64<<20 {
			t.Fatalf("Decompile amplified 1.6MB COB into %d bytes (>64 MiB)", len(out))
		}
	})

	t.Run("ModerateNestedIfFallsBackToGotoAndCompiles", func(t *testing.T) {
		const n = 600
		endPC := uint32(n * 4)
		code := make([]uint32, 0, n*4+3)
		for i := 0; i < n; i++ {
			code = append(code, 0x10021001, 1, 0x10066000, endPC)
		}
		code = append(code, 0x10021001, 0, 0x10065000)
		prog, err := cob.Load(buildTestCOBv4(code))
		if err != nil {
			t.Fatalf("cob.Load failed: %v", err)
		}
		out, err := Decompile(prog)
		if err != nil {
			t.Fatalf("Decompile failed on 600 nested ifs: %v", err)
		}
		if !strings.Contains(out, "goto ") && !strings.Contains(out, "return (0)") {
			t.Fatalf("expected fallback return/goto beyond nesting cap")
		}
		if _, _, err := Compile([]byte(out), "nested_fallback.bos", nil); err != nil {
			t.Fatalf("Compile(Decompile) failed on 600 nested ifs: %v", err)
		}
	})
}
