package bos

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nanolathe-gg/nanolathe/vfs"
)

func assertPreprocessLimitError(t *testing.T, err error, label string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected preprocessor limit error for %s, got nil", label)
	}
	var bosErr *Error
	if !errors.As(err, &bosErr) {
		t.Fatalf("expected *bos.Error for %s, got %T (%v)", label, err, err)
	}
	if bosErr.LogicalPath == "" || bosErr.Line <= 0 || bosErr.Message == "" {
		t.Fatalf("expected contextual *bos.Error fields for %s, got %+v", label, bosErr)
	}
}

func TestPreprocessRejectsExponentialMacroAndIncludeBombs(t *testing.T) {
	t.Run("FunctionMacroExponentialBomb", func(t *testing.T) {
		var sb strings.Builder
		sb.WriteString("#define M0(x) x+x\n")
		for i := 1; i <= 5; i++ {
			sb.WriteString(fmt.Sprintf("#define M%d(x) M%d(M%d(x))\n", i, i-1, i-1))
		}
		sb.WriteString("piece base;\nCreate() { return (M5(1)); }\n")

		done := make(chan error, 1)
		go func() {
			_, _, err := Compile([]byte(sb.String()), "bomb.bos", nil)
			done <- err
		}()
		select {
		case err := <-done:
			assertPreprocessLimitError(t, err, "exponential function macro bomb")
		case <-time.After(2 * time.Second):
			t.Fatal("Compile hung (>2s) on 8-line exponential function macro bomb")
		}
	})

	t.Run("ObjectMacroExponentialBomb", func(t *testing.T) {
		var sb strings.Builder
		sb.WriteString("#define A0 1+1\n")
		for i := 1; i <= 22; i++ {
			sb.WriteString(fmt.Sprintf("#define A%d A%d+A%d\n", i, i-1, i-1))
		}
		sb.WriteString("piece base;\nCreate() { return (A22); }\n")

		done := make(chan error, 1)
		go func() {
			_, _, err := Compile([]byte(sb.String()), "objbomb.bos", nil)
			done <- err
		}()
		select {
		case err := <-done:
			assertPreprocessLimitError(t, err, "exponential object macro bomb")
		case <-time.After(2 * time.Second):
			t.Fatal("Compile hung (>2s) on 25-line exponential object macro bomb")
		}
	})

	t.Run("IfExprObjectMacroExponentialBomb", func(t *testing.T) {
		var sb strings.Builder
		sb.WriteString("#define A0 1+1\n")
		for i := 1; i <= 22; i++ {
			sb.WriteString(fmt.Sprintf("#define A%d A%d+A%d\n", i, i-1, i-1))
		}
		sb.WriteString("#if A22\npiece base;\nCreate() { return (0); }\n#endif\n")

		done := make(chan error, 1)
		go func() {
			_, _, err := Compile([]byte(sb.String()), "ifobjbomb.bos", nil)
			done <- err
		}()
		select {
		case err := <-done:
			assertPreprocessLimitError(t, err, "#if exponential object macro bomb")
		case <-time.After(2 * time.Second):
			t.Fatal("Compile hung (>2s) on #if exponential object macro bomb")
		}
	})

	t.Run("IfExprFunctionMacroExponentialBomb", func(t *testing.T) {
		var sb strings.Builder
		sb.WriteString("#define M0(x) x+x\n")
		for i := 1; i <= 5; i++ {
			sb.WriteString(fmt.Sprintf("#define M%d(x) M%d(M%d(x))\n", i, i-1, i-1))
		}
		sb.WriteString("#if M5(1)\npiece base;\nCreate() { return (0); }\n#endif\n")

		done := make(chan error, 1)
		go func() {
			_, _, err := Compile([]byte(sb.String()), "iffnbomb.bos", nil)
			done <- err
		}()
		select {
		case err := <-done:
			assertPreprocessLimitError(t, err, "#if exponential function macro bomb")
		case <-time.After(2 * time.Second):
			t.Fatal("Compile hung (>2s) on #if exponential function macro bomb")
		}
	})

	t.Run("LinearMacroDepthBomb", func(t *testing.T) {
		var sb strings.Builder
		for i := 0; i < maxMacroDepth+10; i++ {
			sb.WriteString(fmt.Sprintf("#define D%d D%d\n", i, i+1))
		}
		sb.WriteString(fmt.Sprintf("#define D%d 1\n", maxMacroDepth+10))
		sb.WriteString("piece base;\nCreate() { return (D0); }\n")

		done := make(chan error, 1)
		go func() {
			_, _, err := Compile([]byte(sb.String()), "depthbomb.bos", nil)
			done <- err
		}()
		select {
		case err := <-done:
			assertPreprocessLimitError(t, err, "linear macro depth bomb")
		case <-time.After(2 * time.Second):
			t.Fatal("Compile hung (>2s) on linear macro depth bomb")
		}
	})

	t.Run("IfExprParenDepthBomb", func(t *testing.T) {
		parens := maxIfExprDepth + 50
		src := "#if " + strings.Repeat("(", parens) + "1" + strings.Repeat(")", parens) + "\npiece base;\nCreate() { return (0); }\n#endif\n"
		_, _, err := Compile([]byte(src), "ifdepth.bos", nil)
		assertPreprocessLimitError(t, err, "#if paren depth bomb")
	})

	t.Run("DiamondIncludeBomb", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 20; i++ {
			body := fmt.Sprintf("#include \"h%d.h\"\n#include \"h%d.h\"\n", i+1, i+1)
			if err := os.WriteFile(filepath.Join(dir, "scripts", fmt.Sprintf("h%d.h", i)), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "scripts", "h20.h"), []byte("#define leaf 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		fs := vfs.New()
		defer fs.Close()
		if err := fs.MountDirectory(dir, 100); err != nil {
			t.Fatal(err)
		}

		src := "#include \"h0.h\"\npiece base;\nCreate() { return (0); }\n"
		done := make(chan error, 1)
		go func() {
			_, _, err := Compile([]byte(src), "scripts/bomb.bos", fs)
			done <- err
		}()
		select {
		case err := <-done:
			assertPreprocessLimitError(t, err, "diamond #include bomb")
		case <-time.After(2 * time.Second):
			t.Fatal("Compile hung (>2s) on 21-file diamond #include bomb")
		}
	})
}
