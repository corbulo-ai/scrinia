package pipeline

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive/across"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// publishedNames adds to out the published identities of the library declarations of one language's resolve units,
// when the language's library units declare under another identity than the one a library is imported under
// (lang.Publisher).
func publishedNames(lg lang.Language, steps lang.Steps, resolved []run.Result, out []catalog.Published) ([]catalog.Published, error) {
	pb, ok := steps.(lang.Publisher)
	if !ok {
		return out, nil
	}
	names, err := pb.PublishedNames(resolved)
	if err != nil {
		return nil, fmt.Errorf("%s: published names: %w", lg.Name(), err)
	}
	for _, n := range names {
		out = append(out, catalog.Published{Pkg: n.Pkg, Path: n.Path, Module: n.Module, Base: n.Base, Name: n.Name})
	}
	return out, nil
}

// withPublished is the run's catalogue and library answering by published names: the rules, which name a library
// by the identity it is imported under, then bind on the library declarations the run read from source. Both
// unchanged when the run publishes no name.
func withPublished(cat *catalog.Catalog, lib *across.Library, published []catalog.Published) (*catalog.Catalog, *across.Library, error) {
	if len(published) == 0 {
		return cat, lib, nil
	}
	cat = cat.WithPublished(published)
	lib, err := across.NewLibrary(cat)
	if err != nil {
		return nil, nil, err
	}
	return cat, lib, nil
}
