package typescript

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The library summary pass. A repository unit records the library callables its bodies name
// (libraryUses: the demand list). After the resolve step each distinct one is summarised once: the declaration the
// repository's code names is followed to the callable that runs — through the entry that exports it and that
// entry's run-time file (summary_access.go) — that one callable is translated in memory by the body translator
// (summary_runtime.go: no unit, no store, nothing published), and the neutral summariser reads its ops
// (lang.OpSummarizer). No library body enters the graph.

// secDemand is a resolve unit output's demand record: the library callables its owned files' bodies name.
const secDemand = secSurface + 3

// demandRecord are the library callables one resolve unit's bodies name, by declaring module, receiver and name.
type demandRecord struct {
	Uses struct {
		Pkg, Recv, Name []model.StrIx
	}
	Strings model.Strings
}

// libraryUse is one library callable a body names.
type libraryUse struct{ pkg, recv, name string }

// libraryUses adds to uses the function and method symbols of a body sub-unit's output that a library file of the
// run declares.
func (p *plan) libraryUses(out []byte, uses map[libraryUse]bool) error {
	b, err := store.Parse(out)
	if err != nil {
		return err
	}
	for i, e := range b.Entries() {
		if e.Kind != store.SecBody {
			continue
		}
		var body model.Body
		if err := b.View(i, store.SecBody, &body); err != nil {
			return err
		}
		y := &body.Syms
		for s, k := range y.Kind {
			if (k != model.SymFunction && k != model.SymMethod) || y.Pkg[s] == model.NoStr || y.Name[s] == model.NoStr {
				continue
			}
			pkg := body.Strings.At(y.Pkg[s])
			if f, ok := p.byPath[pkg]; !ok || !p.isLibrary(f) {
				continue
			}
			u := libraryUse{pkg: pkg, name: body.Strings.At(y.Name[s])}
			if y.Recv[s] != model.NoStr {
				u.recv = body.Strings.At(y.Recv[s])
			}
			uses[u] = true
		}
	}
	return nil
}

// addDemand writes the unit's demand record.
func addDemand(b *store.Builder, uses map[libraryUse]bool) error {
	if len(uses) == 0 {
		return nil
	}
	list := make([]libraryUse, 0, len(uses))
	for u := range uses {
		list = append(list, u)
	}
	sort.Slice(list, func(i, j int) bool {
		x, y := list[i], list[j]
		return x.pkg+"\x00"+x.recv+"\x00"+x.name < y.pkg+"\x00"+y.recv+"\x00"+y.name
	})
	r := &demandRecord{}
	in := model.NewInterner(&r.Strings)
	for _, u := range list {
		r.Uses.Pkg, r.Uses.Recv, r.Uses.Name = append(r.Uses.Pkg, in.Intern(u.pkg)), append(r.Uses.Recv, in.Intern(u.recv)), append(r.Uses.Name, in.Intern(u.name))
	}
	return b.Add(secDemand, 0, 0, r)
}

// summarizer is the state the summaries of one run share: the entry surfaces and callable declarations of the
// library units, and the run-time reading of library code. One summary is made at a time; the files they begin with are read
// before (summary_reads.go).
type summarizer struct {
	mu       sync.Mutex
	surfaces map[string]*surface           // library declaration modules' export surfaces, by path
	kinds    map[libraryUse]uint8          // the callables library units declare, with their callable kind
	rt       *runtimeWorld                 // nil until the first summary
	sums     map[string]*lang.OpSummarizer // per configuration
}

// LibraryDemand is every library callable the run's repository units name (lang.LibrarySummarizer), sorted and
// distinct: a function, a method of a class, a constructor or an accessor a library unit declares, under the
// configuration of the unit naming it. A method of an interface is none: its call dispatches to the implementers.
func (s *steps) LibraryDemand(resolved []run.Result) ([]lang.LibraryCallable, error) {
	p := s.plan
	if p == nil {
		return nil, fmt.Errorf("library demand: the resolve step was not planned")
	}
	if len(resolved) != len(p.units) {
		return nil, fmt.Errorf("library demand: %d resolve results for %d units", len(resolved), len(p.units))
	}
	z := &summarizer{surfaces: map[string]*surface{}, kinds: map[libraryUse]uint8{}, sums: map[string]*lang.OpSummarizer{}}
	s.sum = z
	type use struct {
		u      libraryUse
		config string
	}
	var uses []use
	for i, r := range resolved {
		if r.State == run.StateFailed || r.Output == nil {
			continue // a unit that failed names nothing the run knows of; its failure is recorded with it
		}
		u := p.units[i]
		b, err := store.Parse(r.Output)
		if err != nil {
			return nil, fmt.Errorf("library demand: %s: %w", u.name, err)
		}
		if p.isLibrary(u.files[0]) {
			if err := z.indexLibraryUnit(r.Output, b); err != nil {
				return nil, fmt.Errorf("library demand: %s: %w", u.name, err)
			}
			continue
		}
		k, ok := b.First(secDemand)
		if !ok {
			continue
		}
		var d demandRecord
		if err := b.View(k, secDemand, &d); err != nil {
			return nil, fmt.Errorf("library demand: %s: %w", u.name, err)
		}
		for n := range d.Uses.Pkg {
			uses = append(uses, use{libraryUse{d.Strings.At(d.Uses.Pkg[n]), d.Strings.At(d.Uses.Recv[n]), d.Strings.At(d.Uses.Name[n])}, p.configs[u.config].label})
		}
	}
	seen := map[lang.LibraryCallable]bool{}
	for _, x := range uses {
		f, ok := p.byPath[x.u.pkg]
		lp := p.libPkg[f]
		if !ok || lp == nil || !demanded(z.kinds, x.u) {
			continue
		}
		seen[lang.LibraryCallable{Library: lp.lib, Pkg: x.u.pkg, Config: x.config, Recv: x.u.recv, Name: x.u.name}] = true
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

// demanded reports whether u names a callable a library unit declares that has code of its own to summarise.
func demanded(kinds map[libraryUse]uint8, u libraryUse) bool {
	k, ok := kinds[u]
	if !ok {
		return false
	}
	switch model.CallableKind(k) {
	case model.CallableFunction, model.CallableMethod, model.CallableConstructor, model.CallableGetter, model.CallableSetter, model.CallableClosure:
		return true
	case model.CallableInvalid, model.CallableInterfaceMethod, model.CallablePackageInit, model.CallableInitFunc, model.CallableModifier,
		model.CallableImplicitGetter, model.CallableReceive, model.CallableFallback:
	}
	return false
}

// indexLibraryUnit reads a library unit's output: its modules' export surfaces and the callables they declare.
func (z *summarizer) indexLibraryUnit(out []byte, b *store.Blob) error {
	sfs, err := viewSurfaces(out)
	if err != nil {
		return err
	}
	for _, sf := range sfs {
		z.surfaces[sf.path] = sf
	}
	for i, e := range b.Entries() {
		if e.Kind != secUnitTypes {
			continue
		}
		var f model.FileFragment
		if err := b.View(i, secUnitTypes, &f); err != nil {
			return err
		}
		path := f.Strings.At(f.Header.Package)
		d := &f.Decls
		for x, k := range d.Kind {
			if k != model.DeclCallable || d.Name[x] == model.NoStr {
				continue
			}
			u := libraryUse{pkg: path, name: f.Strings.At(d.Name[x])}
			if d.Recv[x] != model.NoStr {
				u.recv = f.Strings.At(d.Recv[x])
			}
			if _, dup := z.kinds[u]; !dup {
				z.kinds[u] = d.Sub[x]
			}
		}
	}
	return nil
}

// Summarize is callable c's summary (lang.LibrarySummarizer): read from the run-time code its declaration stands
// for, line. A callable whose run-time code is not established is open with the reason
// (summary_access.go), never guessed.
func (s *steps) Summarize(ctx context.Context, c lang.LibraryCallable, rules lang.LibraryRules) (*lang.LibrarySummary, error) {
	z := s.sum
	if z == nil {
		return nil, fmt.Errorf("library summary of %s: the demand list was not read", c.Name)
	}
	if err := s.readFirst(ctx, z, c); err != nil {
		return nil, err
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	z.rt.ctx = ctx
	ci := z.rt.configOf(c.Config)
	sm := z.sums[c.Config]
	if sm == nil {
		sm = lang.NewOpSummarizer(&runtimeSource{w: z.rt, ci: ci}, rules)
		z.sums[c.Config] = sm
	}
	code, reason, about, err := z.rt.declared(ci, c)
	if err != nil {
		return nil, fmt.Errorf("library summary of %s %s: %w", c.Pkg, joinRecv(c.Recv, c.Name), err)
	}
	if reason != model.ReasonInvalid {
		return &lang.LibrarySummary{Callable: c, Open: []lang.SummaryOpen{{Reason: reason, About: about}}}, nil
	}
	return sm.Summarize(c, code)
}

// BodiesWalked is how many callable bodies the run's summaries read (lang.BodiesWalked), over every configuration.
func (s *steps) BodiesWalked() int64 {
	z := s.sum
	if z == nil {
		return 0
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	n := int64(0)
	for _, sm := range z.sums {
		n += sm.Reads()
	}
	return n
}

// SummariesDone releases what the run's summaries shared.
func (s *steps) SummariesDone() { s.sum = nil }
