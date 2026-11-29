package bos

import (
	"errors"
	"strings"
	"testing"
)

func assertCompileDepthError(t *testing.T, err error, label string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected *bos.Error for %s, got nil", label)
	}
	var bosErr *Error
	if !errors.As(err, &bosErr) {
		t.Fatalf("expected *bos.Error for %s, got %T (%v)", label, err, err)
	}
	if bosErr.LogicalPath == "" || bosErr.Line <= 0 || bosErr.Message == "" {
		t.Fatalf("expected contextual *bos.Error fields for %s, got %+v", label, bosErr)
	}
}

func TestCompileRejectsDeepRecursionWithoutStackOverflow(t *testing.T) {
	t.Run("DeepParens", func(t *testing.T) {
		const n = 350000
		src := "Create() { return " + strings.Repeat("(", n) + "1" + strings.Repeat(")", n) + "; }\n"
		_, _, err := Compile([]byte(src), "deep_paren.bos", nil)
		assertCompileDepthError(t, err, "350k nested parens")
	})

	t.Run("DeepBlocks", func(t *testing.T) {
		const n = 400000
		src := "Create() { " + strings.Repeat("{", n) + "return (0);" + strings.Repeat("}", n) + " }\n"
		_, _, err := Compile([]byte(src), "deep_block.bos", nil)
		assertCompileDepthError(t, err, "400k nested blocks")
	})

	t.Run("DeepUnary", func(t *testing.T) {
		const n = 1000000
		src := "Create() { return (" + strings.Repeat("!", n) + "1); }\n"
		_, _, err := Compile([]byte(src), "deep_unary.bos", nil)
		assertCompileDepthError(t, err, "1M chained unary !")
	})

	t.Run("DeepNestedIf", func(t *testing.T) {
		const n = 2000
		src := "Create() { " + strings.Repeat("if (1) ", n) + "return (0); }\n"
		_, _, err := Compile([]byte(src), "deep_nested_if.bos", nil)
		assertCompileDepthError(t, err, "2k nested if")
	})

	t.Run("DeepElseIfChainAllowed", func(t *testing.T) {
		const n = 2000
		var sb strings.Builder
		sb.WriteString("Create() {\n")
		sb.WriteString("if (0) { return (1); }\n")
		for i := 0; i < n; i++ {
			sb.WriteString("else if (0) { return (2); }\n")
		}
		sb.WriteString("else { return (3); }\n}\n")
		prog, _, err := Compile([]byte(sb.String()), "deep_elseif.bos", nil)
		if err != nil {
			t.Fatalf("expected flat else-if chain (%d branches) to compile cleanly, got: %v", n, err)
		}
		if prog == nil || len(prog.Code) == 0 {
			t.Fatalf("expected non-empty compiled program")
		}
	})

	t.Run("DeepGetPortChain", func(t *testing.T) {
		const n = 2000
		src := "Create() { return (" + strings.Repeat("get ", n) + "1); }\n"
		_, _, err := Compile([]byte(src), "deep_get.bos", nil)
		assertCompileDepthError(t, err, "2k chained get")
	})
}
