package pipeline

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/discover"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// ErrEmptyCensus is returned when the census indexes no file and publishing would make an empty generation the
// readable one: over a readable generation never, and otherwise only when the census certifies the
// checkout empty.
var ErrEmptyCensus = errors.New("the census indexes no file")

// censusGuard checks the census against the repository's readable generation before anything is published: an
// empty census never publishes over a readable generation and publishes at all only when certified empty; a drop
// of more than half the indexed files against the readable generation is reported (not refused).
func censusGuard(ctx context.Context, pub *store.Publication, census *discover.Census) ([]run.CoverageLine, error) {
	n := census.Indexed()
	prev, err := store.Latest(ctx, pub.Source, pub.Project, pub.Repository, 0)
	switch {
	case errors.Is(err, store.ErrNotFound):
		if n == 0 && !census.CertifiedEmpty() {
			return nil, fmt.Errorf("%w and does not certify the checkout empty: nothing is published", ErrEmptyCensus)
		}
		return nil, nil
	case err != nil:
		return nil, err
	case prev.Readable() != nil:
		// A generation written before named columns is not readable: it is not replaced by an empty one either. One
		// any other version wrote is read by the names it states, and compared like this code's own.
		if n == 0 {
			return nil, fmt.Errorf("%w: generation %d is kept", ErrEmptyCensus, prev.Generation)
		}
		return nil, nil
	}
	if n == 0 {
		return nil, fmt.Errorf("%w: it never replaces readable generation %d", ErrEmptyCensus, prev.Generation)
	}
	g, err := store.OpenGeneration(ctx, pub.Source, prev)
	if err != nil {
		return nil, fmt.Errorf("opening generation %d to compare the census: %w", prev.Generation, err)
	}
	before := int(g.Manifest.Head.Indexed)
	if err := g.Close(); err != nil {
		return nil, err
	}
	if 2*n >= before {
		return nil, nil
	}
	return []run.CoverageLine{{Stage: model.StagePublish, N: int64(n),
		Label: fmt.Sprintf("sharp drop: files indexed, against %d of generation %d", before, prev.Generation)}}, nil
}

// censusFiles is every census row as the file table stores it, in the census's path order, with the run's scope
// and, for a file of a language of several dialects (lang.Dialects), the dialect that language says it is compiled as.
func censusFiles(census *discover.Census, langs []lang.Language) store.Census {
	dialects := map[model.LanguageID]lang.Dialects{}
	for _, l := range langs {
		if d, ok := l.(lang.Dialects); ok {
			dialects[l.ID()] = d
		}
	}
	rows := make([]store.CensusFile, len(census.Rows))
	for i, r := range census.Rows {
		rows[i] = store.CensusFile{Path: r.Path, Lang: r.Lang, Class: r.Class, Skip: r.Skip, Size: r.Size, Content: model.Hash(r.Content),
			Scope: r.Scope, ScopeEntry: r.ScopeEntry, Conventions: discover.RoleConventions(r.Path)}
		if d, ok := dialects[r.Lang]; ok {
			rows[i].Dialect = d.DialectOf(r.Path)
		}
	}
	return store.Census{Files: rows, Scope: census.Scope}
}
