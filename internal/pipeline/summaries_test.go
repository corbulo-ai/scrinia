package pipeline

import (
	"context"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/config"
	"github.com/corbulo-ai/scrinia/internal/derive/across"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// fakeSummarizer demands n callables of example.com/lib v1.0.0 (F0…Fn-1, two configurations each) and summarises
// Fi as "argument 0 reaches result 0" (Copy for even i); panicAt names the callable whose summary panics (none: -1);
// started counts the summaries begun.
type fakeSummarizer struct {
	n       int
	panicAt int
	started atomic.Int64
}

func (f *fakeSummarizer) LibraryDemand([]run.Result) ([]lang.LibraryCallable, error) {
	var out []lang.LibraryCallable
	for i := 0; i < f.n; i++ {
		for _, cfg := range []string{"linux/amd64", "linux/arm64"} {
			out = append(out, lang.LibraryCallable{Library: lang.Library{Ecosystem: "eco", Module: "example.com/lib", Version: "v1.0.0", Hash: "h1:x="},
				Pkg: "example.com/lib", Config: cfg, Name: fmt.Sprintf("F%03d", i)})
		}
	}
	return out, nil
}

func (f *fakeSummarizer) SummariesDone() {}

func (f *fakeSummarizer) Summarize(ctx context.Context, c lang.LibraryCallable, _ lang.LibraryRules) (*lang.LibrarySummary, error) {
	f.started.Add(1)
	var i int
	if _, err := fmt.Sscanf(c.Name, "F%03d", &i); err != nil {
		return nil, err
	}
	if i == f.panicAt {
		panic("summary of " + c.Name)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	how := model.HowDerived
	if i%2 == 0 {
		how = model.HowCopy
	}
	return &lang.LibrarySummary{Callable: c, Params: 1, Results: 1, Flows: []lang.SummaryFlow{{From: 0, To: 0, How: how}},
		Read: []lang.CalleeName{c.Identity()}}, nil
}

// noClock is the pass's clock in these tests: its time is reported, never decided on.
type noClock struct{}

func (noClock) Now() time.Time { return time.Time{} }

// summaryExec opens a run at width whose cache is cache (a run of the same project there reuses the units another
// settled), closed when the test ends.
func summaryExec(t *testing.T, width int, cache string) *run.Executor {
	t.Helper()
	root := t.TempDir()
	cfg := config.Config{Checkout: filepath.Join(root, "checkout"), Out: filepath.Join(root, "out"), Cache: cache,
		Scratch: filepath.Join(root, "scratch"), Project: "p", Repository: "r", Commit: "c", Claim: 1 << 30, Width: width,
		CacheBound: 1 << 40, ScratchBound: 1 << 30, Store: filepath.Join(root, "store"), Retain: 3}
	require.NoError(t, cfg.Validate(capacity.MinClaimBytes()))
	lim, err := capacity.Effective(cfg.Claim, width)
	require.NoError(t, err)
	exec, err := run.Open(cfg, lim, run.Options{Mode: run.ModeRun, Clock: noClock{}})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := exec.Close(run.OutcomeCompleted)
		require.NoError(t, err)
	})
	return exec
}

func passAt(t *testing.T, width int, f *fakeSummarizer) ([]*lang.LibrarySummary, *catalog.Catalog, error) {
	t.Helper()
	sums, cat, _, err := passIn(t, summaryExec(t, width, t.TempDir()), f, run.Key{})
	return sums, cat, err
}

// passIn runs the pass of f's demand in exec with the summaries' inputs key inputs, and returns its coverage lines.
func passIn(t *testing.T, exec *run.Executor, f *fakeSummarizer, inputs run.Key) ([]*lang.LibrarySummary, *catalog.Catalog, []run.CoverageLine, error) {
	t.Helper()
	cat, err := catalog.New()
	require.NoError(t, err)
	lib, err := across.NewLibrary(cat)
	require.NoError(t, err)
	cat2, _, sums, lines, err := summaryPass(context.Background(), exec, []summarySource{{s: f}}, cat, lib, inputs)
	return sums, cat2, lines, err
}

// The pass's output is identical at width 1 and width 8: the same merged summaries in the same order (a callee's two
// configurations merge into one), and the same catalogue.
func TestSummaryPassWidths(t *testing.T) {
	t.Parallel()
	one, cat1, err := passAt(t, 1, &fakeSummarizer{n: 40, panicAt: -1})
	require.NoError(t, err)
	eight, cat8, err := passAt(t, 8, &fakeSummarizer{n: 40, panicAt: -1})
	require.NoError(t, err)
	require.Len(t, one, 40)
	require.Equal(t, one, eight)
	require.Equal(t, cat1.Version(), cat8.Version())
	es := cat8.LookupAt(catalog.Fn("example.com/lib", "F002"), "v1.0.0").Entries
	require.Len(t, es, 1)
	require.Equal(t, []catalog.Flow{{From: catalog.Arg(0), To: catalog.Res(0), How: catalog.HowCopy}}, es[0].Summary.Flows)
	require.True(t, es[0].Summary.Complete)
}

// A panic in one callable's summary is that callable's alone: it is recorded open (InternalFailure, the panic named),
// every other callable is summarised, and the pass does not fail.
func TestSummaryPassPanic(t *testing.T) {
	t.Parallel()
	sums, cat, err := passAt(t, 4, &fakeSummarizer{n: 10, panicAt: 3})
	require.NoError(t, err)
	require.Len(t, sums, 10)
	for _, s := range sums {
		if s.Callable.Name == "F003" {
			require.Equal(t, []lang.SummaryOpen{{Reason: model.ReasonInternalFailure, About: "summary of F003"}}, s.Open)
			require.Empty(t, cat.Lookup(catalog.Fn("example.com/lib", "F003")), "an open summary stating nothing is no rule")
			continue
		}
		require.True(t, s.Complete(), s.Callable.Name)
	}
}

// A cancelled pass fails with the context's error and stops starting summaries.
func TestSummaryPassCancelled(t *testing.T) {
	t.Parallel()
	cat, err := catalog.New()
	require.NoError(t, err)
	lib, err := across.NewLibrary(cat)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeSummarizer{n: 200, panicAt: -1}
	_, _, _, _, err = summaryPass(ctx, summaryExec(t, 2, t.TempDir()), []summarySource{{s: f}}, cat, lib, run.Key{})
	require.ErrorIs(t, err, context.Canceled)
	require.Less(t, f.started.Load(), int64(400), "a cancelled pass does not run every summary")
}

// A summary invoking one input several times (two methods of an interface argument, a function value twice with
// different arguments) is one catalogue callback per input, which the catalogue accepts; what one callback cannot
// state (the second method, the second input handed a parameter) makes the rule incomplete. An invocation's result
// left unplaced is consumed.
func TestSummaryEntryMergesCallbacks(t *testing.T) {
	t.Parallel()
	c := lang.LibraryCallable{Library: lang.Library{Ecosystem: "eco", Module: "example.com/lib", Version: "v1.0.0"}, Pkg: "example.com/lib", Name: "F"}
	a := &lang.CalleeName{Pkg: "example.com/lib", Recv: "I", Name: "A"}
	b := &lang.CalleeName{Pkg: "example.com/lib", Recv: "I", Name: "B"}
	s := &lang.LibrarySummary{Callable: c, Params: 3, Results: 1,
		Flows: []lang.SummaryFlow{{From: 2, To: 0, How: model.HowDerived}},
		Callbacks: []lang.SummaryCallback{
			{Input: 0, Method: a}, {Input: 0, Method: b},
			{Input: 1, Args: []lang.SummaryArg{{Param: 0, From: 2}}, Results: []lang.SummaryCallbackResult{{Result: 1, To: 0}}},
			{Input: 1, Args: []lang.SummaryArg{{Param: 0, From: 0}}},
		}}
	e, err := summaryEntry(s)
	require.NoError(t, err)
	require.Len(t, e.Summary.Callbacks, 2)
	require.False(t, e.Summary.Complete)
	require.Equal(t, []catalog.Returned{{How: catalog.HowDerived}, {To: ptr(catalog.Res(0)), How: catalog.HowDerived}}, e.Summary.Callbacks[1].Results)
	_, err = catalog.New(&catalog.Package{ID: summaryPackageID, Name: "s", Kind: catalog.PackageSummary, Entries: []catalog.Entry{e}})
	require.NoError(t, err)
}

func ptr[T any](v T) *T { return &v }

// The union of one callee's summaries under several configurations takes the signature the callee is declared with:
// a configuration declaring no such callable states none and does not override it, whichever comes first; two declared
// signatures are not one callee's — the union states nothing but what was read, open. A summary naming a result the
// callee does not declare fails alone (no entry, open NotBuilt), never an index out of range.
func TestUnionSummariesSignature(t *testing.T) {
	t.Parallel()
	c := lang.LibraryCallable{Library: lang.Library{Ecosystem: "eco", Module: "example.com/lib", Version: "v1.0.0"}, Pkg: "example.com/lib", Name: "F"}
	read := []lang.CalleeName{{Pkg: "example.com/lib", Name: "F"}}
	undeclared := &lang.LibrarySummary{Callable: c, Read: read, Open: []lang.SummaryOpen{{Reason: model.ReasonMissingDependency}}}
	body := &lang.LibrarySummary{Callable: c, Params: 1, Results: 1, Read: read, Flows: []lang.SummaryFlow{{From: 0, To: 0, How: model.HowDerived}}}
	u := unionSummaries(c, []*lang.LibrarySummary{undeclared, body})
	require.Equal(t, [2]int{1, 1}, [2]int{u.Params, u.Results})
	require.Equal(t, body.Flows, u.Flows)

	other := &lang.LibrarySummary{Callable: c, Params: 2, Results: 1, Read: read, Flows: []lang.SummaryFlow{{From: 1, To: 0, How: model.HowCopy}}}
	u = unionSummaries(c, []*lang.LibrarySummary{body, other})
	require.Empty(t, u.Flows)
	require.Equal(t, read, u.Read)
	require.Contains(t, u.Open, lang.SummaryOpen{Reason: model.ReasonHostDependent, About: "declared with different signatures by build configuration"})

	cat, err := catalog.New()
	require.NoError(t, err)
	bad := &lang.LibrarySummary{Callable: c, Flows: []lang.SummaryFlow{{From: 0, To: 0, How: model.HowDerived}}}
	require.Empty(t, summaryPackage([]*lang.LibrarySummary{bad}, cat).Entries)
	require.Equal(t, model.ReasonNotBuilt, bad.Open[0].Reason)
	require.Contains(t, bad.Open[0].About, "names result 0 of 0 declared")
}

// A rule wins over a summary at a version one of its rule sets holds, also for a callee with rule sets for several
// ranges (a lookup stating no version answers none of them): F has hand rules at v1.0.0 and v2.0.0, so its summaries
// at those versions are no entries; at v3.0.0, which no set holds or neighbours, the summary is F's entry there.
func TestSummaryPackageRuledAtItsVersion(t *testing.T) {
	t.Parallel()
	rule := func(v string) catalog.Entry {
		e := catalog.Rule(catalog.Fn("example.com/lib", "F"), catalog.Entry{Summary: &catalog.Summary{Params: 1, NResults: 1,
			Flows: []catalog.Flow{{From: catalog.Arg(0), To: catalog.Res(0), How: catalog.HowCopy}}}})
		e.Module, e.Versions = "example.com/lib", catalog.Versions{Min: v, Max: v}
		return e
	}
	cat, err := catalog.New(&catalog.Package{ID: 7, Name: "lib", Entries: []catalog.Entry{rule("v1.0.0"), rule("v2.0.0")}})
	require.NoError(t, err)
	sum := func(v string) *lang.LibrarySummary {
		lib := lang.Library{Ecosystem: "eco", Module: "example.com/lib", Version: v}
		return &lang.LibrarySummary{Callable: lang.LibraryCallable{Library: lib, Pkg: "example.com/lib", Name: "F"}, Params: 1, Results: 1,
			Flows: []lang.SummaryFlow{{From: 0, To: 0, How: model.HowDerived}}}
	}
	p := summaryPackage([]*lang.LibrarySummary{sum("v1.0.0"), sum("v2.0.0"), sum("v3.0.0")}, cat)
	require.Len(t, p.Entries, 1)
	require.Equal(t, catalog.Versions{Min: "v3.0.0", Max: "v3.0.0"}, p.Entries[0].Versions)
}

// A rule that says of a callee what its effect is and nothing else leaves the rest to the callee's summary, whose own
// effects do not count: a log call is no file write because its library reports a failure to a file.
func TestSummaryPackageBesideAnEffectRule(t *testing.T) {
	t.Parallel()
	cat, err := catalog.New(&catalog.Package{ID: 7, Name: "lib", Entries: []catalog.Entry{
		catalog.Rule(catalog.Fn("example.com/lib", "F"), catalog.Entry{Labels: []model.LabelKind{model.LabelLog}}),
		catalog.Rule(catalog.Fn("example.com/lib", "G"), catalog.Entry{Labels: []model.LabelKind{model.LabelLog}, Roles: []catalog.OperandRole{{Role: model.EffectData, At: catalog.Arg(0)}}}),
	}})
	require.NoError(t, err)
	sum := func(name string) *lang.LibrarySummary {
		lib := lang.Library{Ecosystem: "eco", Module: "example.com/lib", Version: "v1.0.0"}
		return &lang.LibrarySummary{Callable: lang.LibraryCallable{Library: lib, Pkg: "example.com/lib", Name: name}, Params: 1, Results: 1,
			Flows:   []lang.SummaryFlow{{From: 0, To: 0, How: model.HowDerived}},
			Effects: []lang.SummaryEffect{{Label: model.LabelFile, Role: model.EffectData, Input: 0}}}
	}
	p := summaryPackage([]*lang.LibrarySummary{sum("F"), sum("G")}, cat)
	require.Len(t, p.Entries, 1)
	require.Equal(t, "F", p.Entries[0].Callee.Name)
	require.Empty(t, p.Entries[0].Labels)
	require.Empty(t, p.Entries[0].Roles)
	require.Len(t, p.Entries[0].Summary.Flows, 1)
}

// A rule may say of a callee what its effect is and which argument is what to it, and leave the rest to the callee's summary: a query
// builder's rule names the text, and the builder that comes back is made of it as the library's code says.
func TestSummaryPackageBesideRoles(t *testing.T) {
	t.Parallel()
	role := []catalog.OperandRole{{Role: model.EffectQuery, At: catalog.Arg(0)}}
	cat, err := catalog.New(&catalog.Package{ID: 7, Name: "lib", Entries: []catalog.Entry{
		catalog.Rule(catalog.Fn("example.com/lib", "F"), catalog.Entry{Labels: []model.LabelKind{model.LabelStore}, Roles: role, Beside: true}),
		catalog.Rule(catalog.Fn("example.com/lib", "G"), catalog.Entry{Roles: role, Beside: true}),
	}})
	require.NoError(t, err)
	lib := lang.Library{Ecosystem: "eco", Module: "example.com/lib", Version: "v1.0.0"}
	var sums []*lang.LibrarySummary
	for _, name := range []string{"F", "G"} {
		sums = append(sums, &lang.LibrarySummary{Callable: lang.LibraryCallable{Library: lib, Pkg: "example.com/lib", Name: name}, Params: 1, Results: 1,
			Flows:   []lang.SummaryFlow{{From: 0, To: 0, How: model.HowDerived}},
			Effects: []lang.SummaryEffect{{Label: model.LabelFile, Role: model.EffectData, Input: 0}}})
	}
	p := summaryPackage(sums, cat)
	require.Len(t, p.Entries, 2)
	for _, e := range p.Entries {
		require.Empty(t, e.Labels, "the rule's to state")
		require.Empty(t, e.Roles, "the rule's to state")
		require.Len(t, e.Summary.Flows, 1)
	}
}

// A summary the catalogue cannot state as a rule fails alone: no entry, the summary open (NotBuilt, the catalogue's
// refusal named), the package built from the others.
func TestSummaryPackageRefusedRuleFailsAlone(t *testing.T) {
	t.Parallel()
	cat, err := catalog.New()
	require.NoError(t, err)
	lib := lang.Library{Ecosystem: "eco", Module: "example.com/lib", Version: "v1.0.0"}
	bad := &lang.LibrarySummary{Callable: lang.LibraryCallable{Library: lib, Pkg: "example.com/lib", Name: "Bad"}, Params: 1,
		Callbacks: []lang.SummaryCallback{{Input: 0, Method: &lang.CalleeName{Pkg: "example.com/lib", Recv: "I"}}}}
	good := &lang.LibrarySummary{Callable: lang.LibraryCallable{Library: lib, Pkg: "example.com/lib", Name: "Good"}, Params: 1, Results: 1,
		Flows: []lang.SummaryFlow{{From: 0, To: 0, How: model.HowCopy}}}
	p := summaryPackage([]*lang.LibrarySummary{bad, good}, cat)
	require.Len(t, p.Entries, 1)
	require.Equal(t, "Good", p.Entries[0].Callee.Name)
	require.Len(t, bad.Open, 1)
	require.Equal(t, model.ReasonNotBuilt, bad.Open[0].Reason)
	require.Contains(t, bad.Open[0].About, "names no interface method")
	require.True(t, good.Complete())
}

// A second run whose summaries' inputs are unchanged summarises nothing: every summary is its unit's output, reused,
// and the pass's output is the first run's. Inputs that differ (a held version added, a manifest's selection
// changed) summarise every callable again.
func TestSummaryPassReusesUnchangedInputs(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	inputs := run.KeyOf([]byte("held v1"))
	cold := &fakeSummarizer{n: 12, panicAt: -1}
	first, cat1, _, err := passIn(t, summaryExec(t, 4, cache), cold, inputs)
	require.NoError(t, err)
	require.EqualValues(t, 24, cold.started.Load())

	warm := &fakeSummarizer{n: 12, panicAt: -1}
	second, cat2, lines, err := passIn(t, summaryExec(t, 4, cache), warm, inputs)
	require.NoError(t, err)
	require.Zero(t, warm.started.Load(), "a run with unchanged inputs summarises nothing")
	require.Equal(t, first, second)
	require.Equal(t, cat1.Version(), cat2.Version())
	require.Contains(t, lines, run.CoverageLine{Stage: model.StageResolve, Label: "library summaries reused", N: 24, Written: true})

	changed := &fakeSummarizer{n: 12, panicAt: -1}
	third, _, _, err := passIn(t, summaryExec(t, 4, cache), changed, run.KeyOf([]byte("held v2")))
	require.NoError(t, err)
	require.EqualValues(t, 24, changed.started.Load(), "other inputs summarise every callable again")
	require.Equal(t, first, third)
}

// TestSitedSummaries: summaries that hold at calls of their own stay apart where they differ and are one, at the calls of
// both, where they do not. The catalogue's rule does not know the call: it is what holds at every one, with no condition told.
func TestSitedSummaries(t *testing.T) {
	c := lang.LibraryCallable{Pkg: "lib", Recv: "Own", Name: "guard()"}
	at := func(config, site string, flows ...lang.SummaryFlow) *lang.LibrarySummary {
		s := &lang.LibrarySummary{Callable: c, Params: 1, Results: 1, Flows: flows, NoReturn: site == "c",
			Returns: &lang.SummaryCondition{Kind: model.LibCondAllOf}, Sites: []lang.LibrarySite{{File: "v", Callable: site}}}
		s.Callable.Config = config
		return s
	}
	flow := lang.SummaryFlow{From: 0, To: 0, How: model.HowCopy}
	merged := mergeSummaries([]*lang.LibrarySummary{at("1", "a", flow), at("2", "b", flow), at("3", "c")})
	require.Len(t, merged, 2)
	require.Equal(t, []lang.LibrarySite{{File: "v", Callable: "a"}, {File: "v", Callable: "b"}}, merged[0].Sites)
	require.Equal(t, []lang.LibrarySite{{File: "v", Callable: "c"}}, merged[1].Sites)
	rule := ruledSummaries(merged)
	require.Len(t, rule, 1)
	require.Equal(t, []lang.SummaryFlow{flow}, rule[0].Flows)
	require.False(t, rule[0].NoReturn)
	require.False(t, rule[0].Complete())
	require.Nil(t, rule[0].Returns)
}

// TestSummariesOfOneVersionLockedTwice: two lockfiles of a checkout state one version with checksums of their own (one of the
// published archive, one of an archive the tool packs). It is one version: a function has one summary of it at the calls of both where they agree,
// and one catalogue rule also where they do not. Another version stays apart.
func TestSummariesOfOneVersionLockedTwice(t *testing.T) {
	at := func(version, hash, config, site string, flows ...lang.SummaryFlow) *lang.LibrarySummary {
		return &lang.LibrarySummary{Params: 1, Results: 1, Flows: flows, Sites: []lang.LibrarySite{{File: "v", Callable: site}},
			Callable: lang.LibraryCallable{Library: lang.Library{Ecosystem: "eco", Module: "@acme/os", Version: version, Hash: hash},
				Pkg: "@acme/os/Sugar.sol", Recv: "Sugar", Name: "arr(uint256)", Config: config}}
	}
	flow := lang.SummaryFlow{From: 0, To: 0, How: model.HowCopy}
	for name, c := range map[string]struct {
		sums []*lang.LibrarySummary
		want map[string][]string // per summary, its version and first call → its calls
	}{
		"agree":  {[]*lang.LibrarySummary{at("4.4.0", "sha512-a", "1", "a", flow), at("4.4.0", "packed:b", "1", "b", flow), at("5.0.0-rc.0", "sha512-c", "1", "c", flow)}, map[string][]string{"4.4.0 a": {"a", "b"}, "5.0.0-rc.0 c": {"c"}}},
		"differ": {[]*lang.LibrarySummary{at("4.4.0", "sha512-a", "1", "a", flow), at("4.4.0", "packed:b", "2", "b")}, map[string][]string{"4.4.0 a": {"a"}, "4.4.0 b": {"b"}}},
	} {
		t.Run(name, func(t *testing.T) {
			merged := mergeSummaries(c.sums)
			got := map[string][]string{}
			versions := map[string]bool{}
			for _, s := range merged {
				k := s.Callable.Library.Version + " " + s.Sites[0].Callable
				for _, l := range s.Sites {
					got[k] = append(got[k], l.Callable)
				}
				versions[s.Callable.Library.Version] = true
			}
			require.Equal(t, c.want, got)
			base, err := catalog.New()
			require.NoError(t, err)
			pkg := summaryPackage(ruledSummaries(merged), base)
			require.Len(t, pkg.Entries, len(versions))
			_, err = catalog.New(pkg)
			require.NoError(t, err)
		})
	}
}
