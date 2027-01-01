package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/derive/across"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/osv"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Libraries is a run's held dependencies: the held directory the languages declare them from (given to the
// languages, lang.WithLibraries) and the run's OSV report.
type Libraries struct {
	Held       string         // the held directory; "" when the run holds none
	Advisories []osv.Advisory // the OSV report's advisories
	OSV        bool           // the run was given an OSV report: its advisories are stored (even none)
	// Manifests are the library manifest rules the summaries' key reads the checkout by (summaryInputs); nil: no
	// checkout file is a manifest.
	Manifests ManifestRules
}

// librariesRun is what publication stores of the run's held dependencies: the summaries at the calls (against the
// catalogue without them, base) and the advisories.
type librariesRun struct {
	base *catalog.Catalog
	sums []*lang.LibrarySummary
	gaps []lang.LibraryEntry // the types whose library functions are not all known
	libs *Libraries
}

// summarySource is one language's summary pass with its resolve step's results and its code's version.
type summarySource struct {
	s        lang.LibrarySummarizer
	resolved []run.Result
	version  [32]byte // the language's code version (lang.Language.Version): the code its summaries run
}

// summaryPass runs after the languages' resolve steps, every held library callable the repository uses
// (the demand list) is summarised once from its held source, one unit per callable of a step of its own (Derive, phase
// "library summaries": a summary is one library function's derived facts, read by link and derive across); the summaries of one callee and version under several configurations merge
// (mergeSummaries). A unit's key is its callable, the language's and derive's code versions, the catalogue the line stops at (its
// rules and published names) and inputs (summaryInputs: the held versions and how the manifests select them), so a
// run whose libraries and code are unchanged reuses every summary it or its base made. The catalogue the rest
// of the run reads is the run's with one summary package added (summaryPackage): a callee no other rule states is then
// a ruled library callee whose rule is its summary. It returns that catalogue, its library, the merged summaries and
// the pass's coverage lines; with no demand, the catalogue and library given.
func summaryPass(ctx context.Context, exec *run.Executor, srcs []summarySource, cat *catalog.Catalog, lib *across.Library,
	inputs run.Key) (*catalog.Catalog, *across.Library, []*lang.LibrarySummary, []run.CoverageLine, error) {
	type job struct {
		s       lang.LibrarySummarizer
		c       lang.LibraryCallable
		version [32]byte
	}
	var jobs []job
	for _, src := range srcs {
		d, err := src.s.LibraryDemand(src.resolved)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		for _, c := range d {
			jobs = append(jobs, job{src.s, c, src.version})
		}
	}
	if len(jobs) == 0 {
		return cat, lib, nil, nil, nil
	}
	start := exec.Now()
	rules := SummaryRules(cat)
	catVersion := cat.Version()
	published, err := json.Marshal(cat.PublishedNames())
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("library summaries: the catalogue's published names: %w", err)
	}
	deriveVersion, err := derive.Version() // the summaries' conditions are read from derive's facts
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("library summaries: the version of derive: %w", err)
	}
	specs := make([]run.Spec, len(jobs))
	charged := int64(0)
	for i, j := range jobs {
		name := "library summary " + j.c.Pkg + "." + j.c.Recv + "." + j.c.Name + " [" + j.c.Config + "]"
		cost := int64(0)
		// a summariser that makes one summary at a time under its own lock (TypeScript's, the kit's) states no source
		// bytes: what its summaries read is the run's shared reading, held by whichever unit holds the lock. TypeScript's
		// reads files before it takes the lock, and states their parse (LibrarySummaryHeap)
		if b, ok := j.s.(lang.LibrarySummaryBytes); ok {
			n, err := b.SummaryBytes(j.c, rules)
			if err != nil {
				return nil, nil, nil, nil, fmt.Errorf("library summaries: the cost of %s: %w", name, err)
			}
			cost = capacity.SummaryCost(n)
			charged += cost
		}
		if h, ok := j.s.(lang.LibrarySummaryHeap); ok {
			n := h.SummaryHeap(j.c)
			cost, charged = cost+n, charged+n
		}
		lb := j.c.Library
		specs[i] = run.Spec{
			ID:   run.UnitID{Step: model.StageDerive, Kind: run.UnitFunction, Name: name},
			Cost: cost,
			Key: func([]run.Result) (run.Key, error) {
				return run.KeyOf([]byte("library summary"), j.version[:], deriveVersion[:], catVersion[:], published, inputs[:],
					[]byte(lb.Ecosystem), []byte(lb.Module), []byte(lb.Version), []byte(lb.Hash),
					[]byte(j.c.Pkg), []byte(j.c.Config), []byte(j.c.Recv), []byte(j.c.Name)), nil
			},
			Work: func(ctx context.Context, _ run.Unit, _ []run.Result) ([]byte, error) {
				var s *lang.LibrarySummary
				err := capacity.Recover(func() error {
					var err error
					s, err = j.s.Summarize(ctx, j.c, rules)
					return err
				})
				if pe, ok := err.(*capacity.PanicError); ok { //nolint:errorlint // Recover returns the panic itself, never wrapped
					// an irreducible unit: this callable alone is unresolved, named, with the panic
					s, err = &lang.LibrarySummary{Callable: j.c, Read: []lang.CalleeName{j.c.Identity()},
						Open: []lang.SummaryOpen{{Reason: model.ReasonInternalFailure, About: fmt.Sprint(pe.Value)}}}, nil
				}
				if err != nil {
					return nil, err
				}
				return json.Marshal(s)
			},
		}
	}
	res, err := exec.Step(ctx, run.Step{Stage: model.StageDerive, Phase: "library summaries", Memory: capacity.ResolveMemory, Units: specs})
	notHeld := map[string]int{}
	walked := int64(0)
	for _, src := range srcs {
		if w, ok := src.s.(lang.BodiesWalked); ok {
			walked += w.BodiesWalked()
		}
		if c, ok := src.s.(lang.NotHeldCalls); ok {
			for lib, n := range c.CallsIntoNotHeld() {
				notHeld[lib] += n
			}
		}
		src.s.SummariesDone()
	}
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("library summaries: %w", err)
	}
	if len(res) != len(jobs) {
		return nil, nil, nil, nil, fmt.Errorf("library summaries: the step returned %d results for %d units", len(res), len(jobs))
	}
	sums := make([]*lang.LibrarySummary, len(jobs))
	failed, reused := 0, 0
	for i, r := range res {
		if r.State == run.StateFailed {
			return nil, nil, nil, nil, fmt.Errorf("library summaries: %s: %s", specs[i].ID.Name, r.Err.Error())
		}
		if r.State == run.StateReused {
			reused++
		}
		s := &lang.LibrarySummary{}
		if err := json.Unmarshal(r.Output, s); err != nil {
			return nil, nil, nil, nil, fmt.Errorf("library summaries: %s: %w: %w", specs[i].ID.Name, store.ErrCorrupt, err)
		}
		if len(s.Open) == 1 && s.Open[0].Reason == model.ReasonInternalFailure {
			failed++
		}
		if at, ok := jobs[i].s.(lang.LibrarySites); ok {
			s.Sites = at.SitesOf(jobs[i].c)
		}
		if at, ok := jobs[i].s.(lang.LibraryEntries); ok {
			s.Entries = at.EntriesOf(jobs[i].c)
		}
		sums[i] = s
	}
	merged := mergeSummaries(sums)
	pkg := summaryPackage(ruledSummaries(merged), cat)
	cat2, err := catalog.New(append(append([]*catalog.Package(nil), cat.Packages()...), pkg)...)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("the run's catalogue with its library summaries: %w", err)
	}
	cat2 = cat2.WithPublished(cat.PublishedNames())
	lib2, err := across.NewLibrary(cat2)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	lines := summaryLines(sums, merged, len(pkg.Entries), failed, reused, walked, charged, exec.Now().Sub(start).Milliseconds())
	return cat2, lib2, merged, append(lines, notHeldLines(notHeld)...), nil
}

// entryGaps are the repository's types whose library functions are not all known (lang.LibraryEntries).
func entryGaps(srcs []summarySource) []lang.LibraryEntry {
	var out []lang.LibraryEntry
	for _, src := range srcs {
		if e, ok := src.s.(lang.LibraryEntries); ok {
			out = append(out, e.EntryGaps()...)
		}
	}
	return out
}

// notHeldLines are the coverage lines of the calls the summaries could not follow into a library that is not held
// (lang.NotHeldCalls): their number, and the number per library. A run fetches the libraries the repository's code
// imports and none of the libraries those import, so this is what a second level of fetching would close.
func notHeldLines(notHeld map[string]int) []run.CoverageLine {
	libs := make([]string, 0, len(notHeld))
	total := int64(0)
	for lib, n := range notHeld {
		libs = append(libs, lib)
		total += int64(n)
	}
	sort.Strings(libs)
	// the calls this run's summaries walked: a summary reused from the cache or the base walks none, so the count is
	// the run's work, in its report and never in the manifest
	out := []run.CoverageLine{{Stage: model.StageResolve, Label: "library calls into libraries not held", N: total, Written: true}}
	for _, lib := range libs {
		name := lib
		if name == "" {
			name = "a module the repository does not require"
		}
		out = append(out, run.CoverageLine{Stage: model.StageResolve, Label: "library calls into a library not held: " + name, N: int64(notHeld[lib]), Written: true})
	}
	return out
}

// summaryLines are the pass's coverage lines: how many callables (per configuration) and callees were summarised,
// complete, applied as rules, failed alone; the bodies each read (median and most); the reasons open; and, in the run's
// report alone, the summaries reused, the bodies the pass walked, the bytes its units were charged together
// (capacity.SummaryCost) and the pass's time.
func summaryLines(sums, merged []*lang.LibrarySummary, applied, failed, reused int, walked, charged, millis int64) []run.CoverageLine {
	line := func(label string, n int64, written bool) run.CoverageLine {
		return run.CoverageLine{Stage: model.StageResolve, Label: "library summaries " + label, N: n, Written: written}
	}
	complete := 0
	reasons := map[model.Reason]int64{}
	for _, s := range merged {
		if s.Complete() {
			complete++
		}
		seen := map[model.Reason]bool{}
		for _, o := range s.Open {
			if !seen[o.Reason] {
				seen[o.Reason] = true
				reasons[o.Reason]++
			}
		}
	}
	reads := make([]int, len(sums))
	for i, s := range sums {
		reads[i] = len(s.Read)
	}
	sort.Ints(reads)
	out := []run.CoverageLine{line("demanded (per configuration)", int64(len(sums)), false), line("callees", int64(len(merged)), false),
		line("complete", int64(complete), false), line("applied as rules", int64(applied), false),
		line("bodies read per callable, median", int64(reads[len(reads)/2]), false), line("bodies read per callable, most", int64(reads[len(reads)-1]), false),
		line("failed alone (internal failure)", int64(failed), false),
		// the run's work (a reused summary walks no body): its report alone, never the manifest
		line("reused", int64(reused), true), line("bodies walked", walked, true),
		line("units charged bytes", charged, true),
		line("pass milliseconds", millis, true)}
	for _, r := range model.ReasonValues() {
		if n := reasons[r]; n > 0 {
			out = append(out, line("open: "+r.String(), n, false))
		}
	}
	return out
}

// summarised is the callee and version a summary is of. A version has one code, whatever checksum a lockfile states of it: one is of
// the published archive, another of the one the tool packs, so a checkout with two lockfiles states two, and the checksum is no part of the version.
type summarised struct{ mod, ver, pkg, recv, name string }

func summarisedOf(c lang.LibraryCallable) summarised {
	return summarised{c.Library.Module, c.Library.Version, c.Pkg, c.Recv, c.Name}
}

// mergeSummaries merges the summaries of one callee and version under several configurations: equal ones are one; a
// callee whose summaries differ by configuration is their union, open HostDependent (what holds depends on the build
// configuration). Sorted by callee and version.
func mergeSummaries(sums []*lang.LibrarySummary) []*lang.LibrarySummary {
	groups := map[summarised][]*lang.LibrarySummary{}
	var keys []summarised
	for _, s := range sums {
		k := summarisedOf(s.Callable)
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], s)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		return strings.Join([]string{a.mod, a.ver, a.pkg, a.recv, a.name}, "\x00") < strings.Join([]string{b.mod, b.ver, b.pkg, b.recv, b.name}, "\x00")
	})
	out := make([]*lang.LibrarySummary, 0, len(keys))
	for _, k := range keys {
		g := groups[k]
		if slices.ContainsFunc(g, func(s *lang.LibrarySummary) bool { return s.Sites != nil }) {
			out = append(out, bySites(g)...)
			continue
		}
		first := *g[0]
		first.Callable.Config = ""
		same := true
		for _, s := range g[1:] {
			o := *s
			o.Callable = first.Callable
			same = same && reflect.DeepEqual(&first, &o)
		}
		if same {
			out = append(out, &first)
			continue
		}
		out = append(out, unionSummaries(first.Callable, g))
	}
	return out
}

// bySites are the distinct summaries among g (of one callee and version), which each hold at calls of their own: equal ones are one, at the calls of all.
func bySites(g []*lang.LibrarySummary) []*lang.LibrarySummary {
	var out []*lang.LibrarySummary
	for _, s := range g {
		same := slices.IndexFunc(out, func(o *lang.LibrarySummary) bool {
			a, b := *o, *s
			a.Callable, a.Sites, a.Entries, b.Callable, b.Sites, b.Entries = lang.LibraryCallable{}, nil, nil, lang.LibraryCallable{}, nil, nil
			return reflect.DeepEqual(&a, &b)
		})
		if same < 0 {
			c := *s
			c.Sites, c.Entries = slices.Clone(s.Sites), slices.Clone(s.Entries)
			out = append(out, &c)
			continue
		}
		o := out[same]
		o.Callable.Config = min(o.Callable.Config, s.Callable.Config)
		o.Sites, o.Entries = append(o.Sites, s.Sites...), append(o.Entries, s.Entries...)
	}
	return out
}

// ruledSummaries are the summaries a catalogue rule is made of, one per callee and version: of several that hold at different
// calls, what holds at every one (unionSummaries), since a rule does not know the call.
func ruledSummaries(merged []*lang.LibrarySummary) []*lang.LibrarySummary {
	var out []*lang.LibrarySummary
	for i := 0; i < len(merged); {
		c := merged[i].Callable
		c.Config = ""
		j := i
		for j < len(merged) && summarisedOf(merged[j].Callable) == summarisedOf(c) {
			j++
		}
		if j == i+1 {
			out = append(out, merged[i])
		} else {
			out = append(out, unionSummaries(c, merged[i:j]))
		}
		i = j
	}
	return out
}

// unionSummaries is the union of summaries of one callee under several configurations, open HostDependent. Its
// signature is the one the callee is declared with: a summary under a configuration that declares no such callable
// states none (no parameter, no result). Declared with two signatures, the summaries' inputs and results are not one
// callee's: the union states nothing but what was read, open.
func unionSummaries(c lang.LibraryCallable, g []*lang.LibrarySummary) *lang.LibrarySummary {
	type signature struct {
		params   int
		variadic bool
		results  int
	}
	var sig signature
	for _, s := range g {
		switch d := (signature{s.Params, s.Variadic, s.Results}); {
		case d == signature{}:
		case sig == signature{}:
			sig = d
		case d != sig:
			return readOnlyUnion(c, g, lang.SummaryOpen{Reason: model.ReasonHostDependent,
				About: "declared with different signatures by build configuration"})
		}
	}
	u := &lang.LibrarySummary{Callable: c, Params: sig.params, Variadic: sig.variadic, Results: sig.results, NoReturn: true}
	flows := map[[2]int32]model.FlowHow{}
	writes := map[lang.SummaryWrite]bool{}
	effects := map[lang.SummaryEffect]bool{}
	for _, s := range g {
		for _, f := range s.Flows {
			k := [2]int32{f.From, f.To}
			if old, ok := flows[k]; !ok || old == model.HowCopy {
				flows[k] = f.How
			}
		}
		for _, w := range s.Writes {
			writes[w] = true
		}
		for _, e := range s.Effects {
			effects[e] = true
		}
		u.Callbacks = append(u.Callbacks, s.Callbacks...)
		u.Panics = u.Panics || s.Panics
		u.NoReturn = u.NoReturn && s.NoReturn
	}
	for k, how := range flows {
		u.Flows = append(u.Flows, lang.SummaryFlow{From: k[0], To: k[1], How: how})
	}
	sort.Slice(u.Flows, func(i, j int) bool {
		return u.Flows[i].From < u.Flows[j].From || u.Flows[i].From == u.Flows[j].From && u.Flows[i].To < u.Flows[j].To
	})
	for w := range writes {
		u.Writes = append(u.Writes, w)
	}
	sort.Slice(u.Writes, func(i, j int) bool {
		return u.Writes[i].Below < u.Writes[j].Below || u.Writes[i].Below == u.Writes[j].Below && u.Writes[i].From < u.Writes[j].From
	})
	for e := range effects {
		u.Effects = append(u.Effects, e)
	}
	sort.Slice(u.Effects, func(i, j int) bool { return fmt.Sprint(u.Effects[i]) < fmt.Sprint(u.Effects[j]) })
	by := "its summary differs by build configuration"
	if slices.ContainsFunc(g, func(s *lang.LibrarySummary) bool { return s.Sites != nil }) {
		by = "its summary differs by the object it runs on"
	}
	unionReads(u, g, lang.SummaryOpen{Reason: model.ReasonHostDependent, About: by})
	return u
}

// readOnlyUnion is the union of g that states nothing but what was read (Read, Stops, Named), open why and each
// summary's own open reasons.
func readOnlyUnion(c lang.LibraryCallable, g []*lang.LibrarySummary, why lang.SummaryOpen) *lang.LibrarySummary {
	u := &lang.LibrarySummary{Callable: c}
	unionReads(u, g, why)
	return u
}

// unionReads sets u's Read, Stops, Named and Open to the union of g's, with why open too, each sorted.
func unionReads(u *lang.LibrarySummary, g []*lang.LibrarySummary, why lang.SummaryOpen) {
	open := map[lang.SummaryOpen]bool{why: true}
	lists := [3]map[lang.CalleeName]bool{{}, {}, {}}
	for _, s := range g {
		for _, o := range s.Open {
			open[o] = true
		}
		for i, l := range [3][]lang.CalleeName{s.Read, s.Stops, s.Named} {
			for _, n := range l {
				lists[i][n] = true
			}
		}
	}
	for o := range open {
		u.Open = append(u.Open, o)
	}
	sort.Slice(u.Open, func(i, j int) bool {
		return u.Open[i].Reason < u.Open[j].Reason || u.Open[i].Reason == u.Open[j].Reason && u.Open[i].About < u.Open[j].About
	})
	sorted := func(m map[lang.CalleeName]bool) []lang.CalleeName {
		out := make([]lang.CalleeName, 0, len(m))
		for n := range m {
			out = append(out, n)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Less(out[j]) })
		return out
	}
	u.Read, u.Stops, u.Named = sorted(lists[0]), sorted(lists[1]), sorted(lists[2])
}
