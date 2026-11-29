package bos

import (
	"fmt"
	"strings"

	"github.com/nanolathe-gg/nanolathe/vfs"
)

// Error is a structured BOS preprocessing, compilation, or decompilation diagnostic.
type Error struct {
	LogicalPath string
	Providers   []string
	Line        int
	Column      int
	Snippet     string
	Message     string
}

func (e *Error) Error() string {
	if e == nil {
		return "nanolathe: BOS error"
	}
	logical := e.LogicalPath
	if logical == "" {
		logical = "<unknown>"
	}
	providers := "<none>"
	if len(e.Providers) > 0 {
		providers = strings.Join(e.Providers, ", ")
	}
	line := e.Line
	col := e.Column
	if line <= 0 {
		line = 1
	}
	if col <= 0 {
		col = 1
	}
	msg := fmt.Sprintf("nanolathe: BOS error: logical path %s, providers searched [%s], line %d:%d: %s", logical, providers, line, col, e.Message)
	if s := strings.TrimSpace(e.Snippet); s != "" {
		msg += "\n  " + s
	}
	return msg
}

func lookupProviders(fs vfs.FSOps, logicalPaths ...string) []string {
	if fs == nil {
		return nil
	}
	var out []string
	addID := func(id string) {
		if id == "" {
			return
		}
		for _, existing := range out {
			if existing == id {
				return
			}
		}
		out = append(out, id)
	}
	lister, hasSources := fs.(interface{ Sources(string) []vfs.EntryInfo })
	for _, p := range logicalPaths {
		if p == "" {
			continue
		}
		if hasSources {
			for _, entry := range lister.Sources(p) {
				id := entry.Source.ProviderID()
				if id == "" {
					id = entry.Source.ProviderType
				}
				addID(id)
			}
		}
		if info, err := fs.Stat(p); err == nil {
			id := info.Source.ProviderID()
			if id == "" {
				id = info.Source.ProviderType
			}
			addID(id)
		}
	}
	if len(out) == 0 {
		if idLister, ok := fs.(interface{ ProviderIDs() []string }); ok {
			for _, id := range idLister.ProviderIDs() {
				addID(id)
			}
		}
	}
	return out
}

func providerForPath(fs vfs.FSOps, logicalPath string) string {
	if fs == nil || logicalPath == "" {
		return ""
	}
	if info, err := fs.Stat(logicalPath); err == nil {
		if id := info.Source.ProviderID(); id != "" {
			return id
		}
		return info.Source.ProviderType
	}
	return ""
}
