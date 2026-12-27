package golang

import (
	"context"
	"fmt"
	"go/types"
	"sort"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// The library summary pass. A repository resolve unit records the held library functions and
// methods its code uses (libraryDemand: the demand list). After the resolve step, each distinct one is summarised once
// for the run from the held source: its package is parsed and type-checked (summary_load.go: no link, no graph,
// nothing translated), its body is read, and only the calls the repository's values reach — or whose results are
// returned to, or written for, the repository — are followed (summary_walk.go). The summary is applied at the
// repository's calls as the callee's rule (no library code enters the graph) and stored at each call.

// libraryDemand are the held library functions and methods unit u's code uses (types.Info.Uses): a function or a
// concrete method whose package is a held library unit of the run under u's configuration. An interface method is no
// library callable (its call dispatches to the repository's implementations). Sorted, distinct.
func (p *plan) libraryDemand(u *unit, info *types.Info) []libraryUse {
	loaded := p.loadedLibraryUnits(u)
	seen := map[libraryUse]bool{}
	for _, obj := range info.Uses {
		f, ok := obj.(*types.Func)
		if !ok || f.Pkg() == nil {
			continue
		}
		f = f.Origin()
		lu := loaded[f.Pkg().Path()]
		if lu == nil {
			continue
		}
		recv, ok := concreteRecv(f)
		if !ok {
			continue
		}
		l := lu.module.Library
		seen[libraryUse{Module: l.Module, Version: l.Version, Hash: l.Hash, Pkg: lu.importPath, Recv: recv, Name: f.Name(),
			Config: lu.config.String()}] = true
	}
	out := make([]libraryUse, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return useText(out[i]) < useText(out[j]) })
	return out
}

func useText(l libraryUse) string {
	return strings.Join([]string{l.Module, l.Version, l.Pkg, l.Recv, l.Name, l.Config}, "\x00")
}

// concreteRecv is a function's receiver type name: "" for a function; false for an interface's method (abstract).
func concreteRecv(f *types.Func) (string, bool) {
	sig, ok := f.Type().(*types.Signature)
	if !ok || sig.Recv() == nil {
		return "", ok
	}
	t := sig.Recv().Type()
	if pt, isPtr := t.(*types.Pointer); isPtr {
		t = pt.Elem()
	}
	switch x := t.(type) {
	case *types.Named:
		if types.IsInterface(x) {
			return "", false
		}
		return x.Origin().Obj().Name(), true
	case *types.Alias:
		if n, isNamed := types.Unalias(x).(*types.Named); isNamed && !types.IsInterface(n) {
			return n.Origin().Obj().Name(), true
		}
	}
	return "", false
}

// loadedLibraryUnits are the held library units whose declarations u's type check names, by import path: the units of
// u's imports' closure (u.deps, transitively: the export data the check loads), so each is the version u's own
// resolution chose (the one u's module requires, or, for a package reaching u only through a library resolved under
// another module's requirement, that one). For a package several directories declare (two versions of one library)
// the one u's check loads is the one of u's identity (pkgIDs). A unit is not looked up by u's configuration: one unit
// serves every configuration its files are the same under (unitFor), and is made under the first, so a cgo unit's
// testify was a unit of the cgo-off configuration, and the lookup by configuration found none.
func (p *plan) loadedLibraryUnits(u *unit) map[string]*unit {
	out := map[string]*unit{}
	seen := map[int]bool{}
	stack := append([]int(nil), u.deps...)
	for len(stack) > 0 {
		d := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[d] {
			continue
		}
		seen[d] = true
		c := p.units[d]
		stack = append(stack, c.deps...)
		if c.variant != variantProd || !c.isLibrary() || c.module.Path == stdModule {
			continue
		}
		if id, shared := u.pkgIDs[c.importPath]; shared && c.pkgID != id {
			continue
		}
		out[c.importPath] = c
	}
	return out
}

// LibraryDemand is every held library callable the run's repository resolve units use (lang.LibrarySummarizer),
// sorted and distinct.
func (s *steps) LibraryDemand(resolved []run.Result) ([]lang.LibraryCallable, error) {
	if s.plan == nil {
		return nil, fmt.Errorf("library demand: the resolve step was not planned")
	}
	if len(resolved) != len(s.plan.units) {
		return nil, fmt.Errorf("library demand: %d resolve results for %d units", len(resolved), len(s.plan.units))
	}
	seen := map[lang.LibraryCallable]bool{}
	for i, r := range resolved {
		if r.State == run.StateFailed || r.Output == nil {
			continue // a unit that failed uses nothing the run knows of; its failure is recorded with it
		}
		rec, err := decodeRecord(r.Output)
		if err != nil {
			return nil, fmt.Errorf("library demand: %s: %w", unitName(s.plan.units[i]), err)
		}
		for _, l := range rec.Library {
			seen[lang.LibraryCallable{Library: lang.Library{Ecosystem: libraryEcosystem, Module: l.Module, Version: l.Version, Hash: l.Hash},
				Pkg: l.Pkg, Config: l.Config, Recv: l.Recv, Name: l.Name}] = true
		}
	}
	out := make([]lang.LibraryCallable, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return callableText(out[i]) < callableText(out[j]) })
	return out, nil
}

func callableText(c lang.LibraryCallable) string {
	return strings.Join([]string{c.Library.Module, c.Library.Version, c.Pkg, c.Config, c.Recv, c.Name}, "\x00")
}

// Summarize is callable c's summary (lang.LibrarySummarizer), read from the held source line.
func (s *steps) Summarize(ctx context.Context, c lang.LibraryCallable, rules lang.LibraryRules) (*lang.LibrarySummary, error) {
	sm, err := s.summarizer(rules)
	if err != nil {
		return nil, err
	}
	return sm.root(ctx, c)
}

// SummaryBytes is the held source bytes of demanded callable c's package (lang.LibrarySummaryBytes): the files its
// configuration selects, which its summary loads with their bodies first.
func (s *steps) SummaryBytes(c lang.LibraryCallable, rules lang.LibraryRules) (int64, error) {
	sm, err := s.summarizer(rules)
	if err != nil {
		return 0, err
	}
	return sm.rootBytes(c)
}

// summarizer is the run's summary state (created on first use; one set of rules per run).
func (s *steps) summarizer(rules lang.LibraryRules) (*summarizer, error) {
	s.sumOnce.Do(func() {
		if s.plan == nil {
			s.sumErr = fmt.Errorf("library summaries: the resolve step was not planned")
			return
		}
		s.sum = newSummarizer(s.plan, rules)
	})
	if s.sumErr != nil {
		return nil, s.sumErr
	}
	if s.sum.rules != rules {
		return nil, fmt.Errorf("library summaries: one run summarises against one set of rules")
	}
	return s.sum, nil
}

// SummariesDone releases the run's summary state (lang.LibrarySummarizer): its loaded packages and summaries.
func (s *steps) SummariesDone() {
	s.sum, s.sumErr = nil, fmt.Errorf("library summaries: the run's summary pass is over")
}

// sumState is the steps' summary state.
type sumState struct {
	sumOnce sync.Once
	sum     *summarizer
	sumErr  error
}
