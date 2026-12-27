package lang

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/store"
)

// ProjectExports finds the export data other repositories of the run's project publish: a language
// whose imports name packages by path types an import another repository provides by that repository's published
// declarations, as it would a stub. store.ProjectExports implements it.
type ProjectExports interface {
	Lookup(ctx context.Context, ecosystem, importPath, config string) (store.SiblingExport, error)
}

// ProjectAware is a language that resolves imports against the project's other repositories.
type ProjectAware interface {
	// WithProject returns the language resolving against pe for one run.
	WithProject(pe ProjectExports) Language
}

// WithProject returns langs with every project-aware language resolving against pe.
func WithProject(langs []Language, pe ProjectExports) []Language {
	out := make([]Language, len(langs))
	for i, l := range langs {
		out[i] = l
		if pa, ok := l.(ProjectAware); ok {
			out[i] = pa.WithProject(pe)
		}
	}
	return out
}
