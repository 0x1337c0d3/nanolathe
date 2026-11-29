package luadata

import (
	"errors"
	"fmt"
	"strings"

	"github.com/nanolathe-gg/nanolathe/vfs"
)

// ErrorKind categorizes failures produced by the Lua evaluator and schema helpers.
type ErrorKind uint8

const (
	ErrSyntax ErrorKind = iota
	ErrRuntime
	ErrLimit
	ErrRequire
	ErrType
	ErrIO
)

// String returns a human-readable label for ErrorKind.
func (k ErrorKind) String() string {
	switch k {
	case ErrSyntax:
		return "syntax"
	case ErrRuntime:
		return "runtime"
	case ErrLimit:
		return "limit"
	case ErrRequire:
		return "require"
	case ErrType:
		return "type"
	case ErrIO:
		return "io"
	default:
		return "unknown"
	}
}

// Error describes a structured Lua load, parse, evaluation, or schema error
// with VFS provenance and source location context.
type Error struct {
	Kind        ErrorKind
	LogicalPath string
	Provider    string
	Providers   []string
	Line        int
	Column      int
	Snippet     string
	Msg         string
	Cause       error

	hasThrown bool
	thrown    Value
}

// Error renders the diagnostic in Nanolathe's standard logical-path and
// provider-provenance format.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	what := "lua evaluation failed"
	expected := "valid Lua data chunk"
	switch e.Kind {
	case ErrSyntax:
		what = "lua syntax error"
	case ErrRuntime:
		what = "lua runtime error"
	case ErrLimit:
		what = "lua limit exceeded"
		expected = "chunk within evaluation limits"
	case ErrRequire:
		what = "lua require failed"
		expected = "valid Lua module"
	case ErrType:
		what = "lua schema type error"
		expected = "value matching expected schema"
	case ErrIO:
		what = "lua read failed"
	}

	path := e.LogicalPath
	if path == "" {
		path = "<memory>"
	}

	var providers string
	if len(e.Providers) > 0 {
		providers = strings.Join(e.Providers, ", ")
	} else if e.Provider != "" {
		providers = e.Provider
	}

	var b strings.Builder
	fmt.Fprintf(&b, "nanolathe: %s: logical path %s, providers searched [%s], expected %s", what, path, providers, expected)
	if e.Line > 0 {
		if e.Column > 0 {
			fmt.Fprintf(&b, " (%d:%d)", e.Line, e.Column)
		} else {
			fmt.Fprintf(&b, " (line %d)", e.Line)
		}
	}
	if e.Msg != "" {
		b.WriteString(": ")
		b.WriteString(e.Msg)
	}
	if e.Snippet != "" {
		b.WriteString(" | ")
		b.WriteString(e.Snippet)
	}
	if e.Cause != nil && (e.Msg == "" || !strings.Contains(e.Msg, e.Cause.Error())) {
		b.WriteString(": ")
		b.WriteString(e.Cause.Error())
	}
	return b.String()
}

// Unwrap returns the underlying cause error, if any.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// WithContext enriches err with logical path and VFS provider provenance
// without re-opening or re-decoding file contents.
func WithContext(fs vfs.FSOps, err error, logicalPath string) error {
	if err == nil {
		return nil
	}
	providers := lookupProviders(fs, logicalPath)
	primary := ""
	if len(providers) > 0 {
		primary = providers[0]
	}

	var luaErr *Error
	if errors.As(err, &luaErr) {
		cloned := *luaErr
		if cloned.LogicalPath == "" {
			cloned.LogicalPath = logicalPath
		}
		if cloned.LogicalPath == logicalPath || cloned.LogicalPath == "" {
			if len(cloned.Providers) == 0 && len(providers) > 0 {
				cloned.Providers = append([]string(nil), providers...)
			}
			if cloned.Provider == "" {
				cloned.Provider = primary
			}
		} else if fs != nil && len(cloned.Providers) == 0 {
			reqProviders := lookupProviders(fs, cloned.LogicalPath)
			if len(reqProviders) > 0 {
				cloned.Providers = reqProviders
				cloned.Provider = reqProviders[0]
			}
		}
		return &cloned
	}

	return &Error{
		Kind:        ErrIO,
		LogicalPath: logicalPath,
		Provider:    primary,
		Providers:   providers,
		Msg:         err.Error(),
		Cause:       err,
	}
}

// WithSourceSnippet attaches the offending line snippet from src to err when
// err is a *Error carrying a line number without an existing snippet.
func WithSourceSnippet(err error, src []byte) error {
	if err == nil || len(src) == 0 {
		return err
	}
	var luaErr *Error
	if !errors.As(err, &luaErr) {
		return err
	}
	if luaErr.Snippet != "" || luaErr.Line <= 0 {
		return err
	}
	snippet := extractSnippet(src, luaErr.Line)
	if snippet == "" {
		return err
	}
	cloned := *luaErr
	cloned.Snippet = snippet
	return &cloned
}

// WithTableSource enriches err with source path and offending line snippet
// captured on t when evaluating the chunk that produced it.
func WithTableSource(err error, t *Table) error {
	if err == nil || t == nil {
		return err
	}
	var luaErr *Error
	if !errors.As(err, &luaErr) {
		return err
	}
	cloned := *luaErr
	changed := false
	if cloned.LogicalPath == "" && t.sourcePath != "" {
		cloned.LogicalPath = t.sourcePath
		changed = true
	}
	if cloned.Snippet == "" && cloned.Line > 0 && len(t.source) > 0 &&
		(cloned.LogicalPath == "" || t.sourcePath == "" || cloned.LogicalPath == t.sourcePath) {
		if snippet := extractSnippet(t.source, cloned.Line); snippet != "" {
			cloned.Snippet = snippet
			changed = true
		}
	}
	if !changed {
		return err
	}
	return &cloned
}

func lookupProviders(fs vfs.FSOps, logicalPath string) []string {
	if fs == nil || logicalPath == "" {
		return nil
	}
	providers := make([]string, 0, 2)
	if sourceLister, ok := fs.(interface{ Sources(string) []vfs.EntryInfo }); ok {
		for _, info := range sourceLister.Sources(logicalPath) {
			id := info.Source.ProviderID()
			if id == "" {
				id = "unknown"
			}
			providers = append(providers, id)
		}
	}
	if len(providers) == 0 {
		if info, err := fs.Stat(logicalPath); err == nil {
			id := info.Source.ProviderID()
			if id == "" {
				id = "unknown"
			}
			providers = append(providers, id)
		}
	}
	if len(providers) == 0 {
		if idLister, ok := fs.(interface{ ProviderIDs() []string }); ok {
			for _, id := range idLister.ProviderIDs() {
				if id != "" {
					providers = append(providers, id)
				}
			}
		}
	}
	return providers
}

func extractSnippet(src []byte, line int) string {
	if len(src) == 0 || line <= 0 {
		return ""
	}
	cur := 1
	start := 0
	for i := 0; i < len(src) && cur < line; i++ {
		if src[i] == '\n' {
			cur++
			start = i + 1
		} else if src[i] == '\r' {
			if i+1 < len(src) && src[i+1] == '\n' {
				i++
			}
			cur++
			start = i + 1
		}
	}
	if cur != line || start > len(src) {
		return ""
	}
	end := start
	for end < len(src) && src[end] != '\n' && src[end] != '\r' {
		end++
	}
	s := strings.TrimSpace(string(src[start:end]))
	const maxSnippet = 120
	if len(s) > maxSnippet {
		s = s[:maxSnippet-3] + "..."
	}
	return s
}
