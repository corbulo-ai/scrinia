package boundary

import (
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Pointer names a published generation and the versions that wrote it: the public form of the store's pointer
// file, read without mapping anything.
type Pointer struct {
	Project    string // the store project
	Repository string // the store repository the generation is published under
	Commit     string // the commit identity the run was given
	Generation int    // the generation number within the repository (from 1)
	Manifest   string // the manifest's address: one manifest is one generation's content
	Format     int    // the store format version that wrote it
	Layout     string // the store layout hash
	Model      int    // the model version that wrote it
	Shape      string // the model shape hash
}

// PointerOf is the public form of a store pointer.
func PointerOf(p store.Pointer) Pointer {
	return Pointer{Project: p.Project, Repository: p.Repository, Commit: p.Commit, Generation: p.Generation,
		Manifest: p.Manifest, Format: p.Format, Layout: p.Layout, Model: p.Model, Shape: p.Shape}
}

// Pin is the module-internal form of a pinned generation: the holder's pin, the one way in over its graph, the
// limits its readers run under and the pointer of the generation it holds.
type Pin struct {
	Mem     *memgraph.Pin
	Reader  query.Reader
	Limits  *capacity.Limits
	Pointer Pointer
}
