// Package pipeline runs the index steps in order through run: discover, then for every language its parse and
// resolve steps. It names no language; languages contribute their steps through the lang interface.
package pipeline

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive/across"
	"github.com/corbulo-ai/scrinia/internal/discover"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/scope"
)

// ErrDiscoverFailed is returned when the census itself could not be produced: no later step can run.
var ErrDiscoverFailed = fmt.Errorf("discover failed")

// Explain is an -explain request: the target ("file" or "file:function") and where its translation is written.
type Explain struct {
	Target string
	Out    io.Writer
	// Links is where the whole checkout is published first (a scratch store), so the explained functions' link
	// facts print exactly as -explain -generation prints them.
	Links *store.Publication
}

// Run executes discover, every language's parse and resolve steps, then (with pub) the Publish step, and writes
// the generation's pointer last; it returns the pointer published (nil when nothing was, also when the executor's
// run stops before publication: run.Options.Until). With explain, each language's resolve step is restricted to what the target needs and the target's translation is written
// instead; nothing is published. sc is the scope the checkout is read under (nil: none given).
func Run(ctx context.Context, exec *run.Executor, src discover.FileSource, sc *scope.Matcher, langs []lang.Language, formats []lang.Format, cat *catalog.Catalog,
	lib *across.Library, lim *capacity.Limits, explain *Explain, pub *store.Publication) (ptr *store.Pointer, err error) {
	return runIndex(ctx, exec, src, sc, langs, formats, cat, lib, lim, explain, pub, nil)
}

// RunLibraries is Run with the run's held dependencies: langs declare them from libs.Held (lang.WithLibraries),
// the summary pass reads them after the resolve step, the generation stores the summaries at the repository's calls
// and, with an OSV report, the advisories.
func RunLibraries(ctx context.Context, exec *run.Executor, src discover.FileSource, sc *scope.Matcher, langs []lang.Language, formats []lang.Format, cat *catalog.Catalog,
	lib *across.Library, lim *capacity.Limits, pub *store.Publication, libs *Libraries) (*store.Pointer, error) {
	return runIndex(ctx, exec, src, sc, langs, formats, cat, lib, lim, nil, pub, libs)
}

// runIndex is Run with the run's held dependencies libs (nil: none given).
func runIndex(ctx context.Context, exec *run.Executor, src discover.FileSource, sc *scope.Matcher, langs []lang.Language, formats []lang.Format, cat *catalog.Catalog,
	lib *across.Library, lim *capacity.Limits, explain *Explain, pub *store.Publication, libs *Libraries) (ptr *store.Pointer, err error) {
	var gen *store.Generation
	if explain != nil {
		if explain.Links == nil {
			return nil, errors.New("explain needs a scratch publication for its link facts")
		}
		p, err := Run(ctx, exec, src, sc, langs, formats, cat, lib, lim, nil, explain.Links)
		if err != nil {
			return nil, fmt.Errorf("publishing the checkout for the link facts: %w", err)
		}
		if p == nil {
			return nil, errors.New("explain: the checkout was not published (planned only)")
		}
		if gen, err = store.OpenGeneration(ctx, explain.Links.Source, *p); err != nil {
			return nil, err
		}
		defer func() { err = errors.Join(err, gen.Close()) }()
	}
	if pub != nil {
		// a unit output another layout wrote (in the run cache or the base generation's table) is read by the names
		// the run's store keeps for that layout
		store.UseNames(pub.Source.Names)
	}
	var outBase *store.BaseOutputs // the table the run reads its cache misses from; nil: none
	if pub != nil && pub.Base != "" {
		var why string
		outBase, why, err = store.OpenBaseOutputs(ctx, pub.Source, pub.Project, pub.Base)
		if err != nil {
			return nil, fmt.Errorf("reading the base generation's unit-output table: %w", err)
		}
		if outBase == nil {
			exec.Coverage(run.CoverageLine{Stage: model.StageDiscover, Label: "base: no unit outputs read: " + why})
		} else {
			exec.UseBase(outBase)
			defer func() {
				label := fmt.Sprintf("base: unit outputs read from %s generation %d", outBase.Pointer.Repository, outBase.Pointer.Generation)
				exec.Coverage(run.CoverageLine{Stage: model.StageDiscover, Label: label, N: exec.FromBase()})
				if packs, n := outBase.PackReads(); packs > 0 {
					exec.Coverage(run.CoverageLine{Stage: model.StageDiscover, Label: fmt.Sprintf("base: unit-output packs read in one pass (%d bytes)", n), N: packs})
				}
				if gone := outBase.Gone(); gone > 0 {
					exec.Coverage(run.CoverageLine{Stage: model.StageDiscover, Label: "base: unit outputs whose blob retention dropped (run again)", N: gone})
				}
				err = errors.Join(err, outBase.Close())
			}()
		}
	}
	var units []store.UnitOutput
	var modules []*model.ModuleFacts // the languages' module portions, in language order
	var coverage []run.CoverageLine
	var summarizers []summarySource
	var published []catalog.Published // the published identities of the languages' library declarations
	failed := &failureLog{}
	complete := true
	listing, err := discover.Scan(ctx, src, langs, formats, sc, lim)
	if err != nil {
		return nil, err
	}
	res, err := exec.Step(ctx, listing.Step())
	if err != nil {
		return nil, err
	}
	if res[0].Output == nil && res[0].State == run.StatePlanned {
		return nil, nil
	}
	if res[0].Err != nil {
		return nil, fmt.Errorf("%w: %s", ErrDiscoverFailed, res[0].Err.Message)
	}
	census, err := discover.Decode(res[0].Output)
	if err != nil {
		return nil, err
	}
	report := func(l run.CoverageLine) {
		exec.Coverage(l)
		coverage = append(coverage, l)
	}
	for _, c := range census.Coverage() {
		report(run.CoverageLine{Stage: model.StageDiscover, Label: c.Label, N: c.N})
	}
	// what the resolve units that ran did in this run (run.Unit.Wrote: a dependent language's emit rounds, processes
	// and files): run-report lines only, never in the manifest
	wrote := run.Counts{}
	for _, lg := range langs {
		files := census.Files(lg.ID())
		if len(files) == 0 || !exec.Runs(model.StageParse) {
			continue
		}
		files = append(files, census.Along(lg)...)
		steps := lang.WithCheckoutLibraries(lg, lang.CheckoutLibraryFiles(lg, census.ThirdParty(lg.ID()), census.ToolVendored(lg.ID()))).Steps()
		parsed, err := exec.Step(ctx, steps.Parse(files, src, lim))
		if err != nil {
			return nil, err
		}
		if planned(parsed) {
			complete = false
			continue
		}
		for i, r := range parsed {
			failed.add(r, []string{files[i].Path}, nil) // a file that does not parse: its own unit
		}
		if !exec.Runs(model.StageResolve) {
			continue
		}
		if err := giveRecords(steps, formats, cat); err != nil {
			return nil, err
		}
		var rs run.Step
		if err := exec.Planning(model.StageResolve, ResolvePlanPhase(lg), func() (err error) {
			rs, err = steps.Resolve(ctx, files, parsed, src, lim)
			return err
		}); err != nil {
			return nil, fmt.Errorf("%s: planning resolve: %w", lg.Name(), err)
		}
		if explain != nil {
			focused, ok, err := steps.Focus(rs, explain.Target)
			if err != nil {
				return nil, fmt.Errorf("%s: focusing %s: %w", lg.Name(), explain.Target, err)
			}
			if !ok {
				continue
			}
			if _, err := exec.Step(ctx, focused); err != nil {
				return nil, err
			}
			return nil, steps.Explain(explain.Out, annotate(ctx, gen, explain.Target))
		}
		resolved, err := exec.Step(ctx, rs)
		if err != nil {
			return nil, err
		}
		if planned(resolved) {
			complete = false
			continue
		}
		if sz, ok := steps.(lang.LibrarySummarizer); ok {
			summarizers = append(summarizers, summarySource{s: sz, resolved: resolved, version: lg.Version()})
		}
		if published, err = publishedNames(lg, steps, resolved, published); err != nil {
			return nil, err
		}
		lines, err := steps.Coverage(resolved)
		if err != nil {
			return nil, fmt.Errorf("%s: coverage: %w", lg.Name(), err)
		}
		mf, err := steps.Modules()
		if err != nil {
			return nil, fmt.Errorf("%s: modules: %w", lg.Name(), err)
		}
		if mf != nil {
			modules = append(modules, mf)
		}
		for _, l := range lines {
			report(l)
		}
		if pub != nil {
			healed, err := heal(ctx, exec, rs, resolved, store.Reader{Source: pub.Source, Project: pub.Project})
			if err != nil {
				return nil, err
			}
			if healed > 0 {
				// store history: a run-report line only, never in the manifest
				exec.Coverage(run.CoverageLine{Stage: model.StageResolve, Label: "units re-run to restore parts lost from the store and the run cache", N: int64(healed)})
			}
		}
		for i, r := range resolved {
			if r.State == run.StateFailed {
				// It failed before publishing: no unit row holds it, so the failure table names its checkout files (a
				// held library's, which no file row holds, are none: the failure is then the generation's absence).
				fs, err := steps.UnitFiles(i)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", lg.Name(), err)
				}
				failed.add(r, checkoutPaths(fs), nil)
				continue
			}
			if r.Output != nil {
				units = append(units, store.UnitOutput{Name: rs.Units[i].ID.Name, Output: r.Output})
			}
		}
		for _, r := range resolved {
			wrote.Merge(r.Wrote)
		}
	}
	for _, l := range wrote.Lines() {
		exec.Coverage(l)
	}
	if explain != nil {
		return nil, fmt.Errorf("no language translates %s", explain.Target)
	}
	du, ok, err := readData(ctx, exec, formats, census, src, cat, report, failed)
	if err != nil {
		return nil, err
	}
	units, complete = append(units, du...), complete && ok
	if pub == nil || !complete || !exec.Runs(model.StageDerive) {
		return nil, nil
	}
	guard, err := censusGuard(ctx, pub, census)
	if err != nil {
		return nil, err
	}
	for _, l := range guard { // compared with the previous generation: a run-report line only, never in the manifest
		exec.Coverage(l)
	}
	if cat, lib, err = withPublished(cat, lib, published); err != nil {
		return nil, err
	}
	base := cat
	inputs, err := summaryInputs(census.Rows, src, libs)
	if err != nil {
		return nil, err
	}
	cat, lib, sums, slines, err := summaryPass(ctx, exec, summarizers, cat, lib, inputs)
	if err != nil {
		return nil, err
	}
	for _, l := range slines {
		exec.Coverage(l)
		if !l.Written { // the pass's time is a fact of the run, not of the generation: never in the manifest
			coverage = append(coverage, l)
		}
	}
	// the library rules derive across does not apply in full, each with the forms that keep it out: a call of one is a
	// NotBuilt gap, and the generation says which rules made them
	for _, na := range lib.NotApplied() {
		report(run.CoverageLine{Stage: model.StageAcross, Label: "library rule not applied: " + na.What + ": " + strings.Join(na.Forms, "; "), N: 1})
	}
	return publish(ctx, exec, pub, langs, formats, cat, lib, lim, units, modules, coverage, censusFiles(census, langs), failed,
		&librariesRun{base: base, sums: sums, gaps: entryGaps(summarizers), libs: libs}, outBase)
}

// publish runs the Publish step and writes the pointer last (O3): a failure before leaves the previous
// generation the readable one.
func publish(ctx context.Context, exec *run.Executor, pub *store.Publication, langs []lang.Language, formats []lang.Format, cat *catalog.Catalog,
	lib *across.Library, lim *capacity.Limits, units []store.UnitOutput, modules []*model.ModuleFacts, coverage []run.CoverageLine,
	census store.Census, failed *failureLog, lr *librariesRun, outBase *store.BaseOutputs) (*store.Pointer, error) {
	recs, err := store.ReadUnits(units)
	if err != nil {
		return nil, fmt.Errorf("reading publication records: %w", err)
	}
	for i, r := range recs {
		failed.translated(i, r)
	}
	rd := store.Reader{Source: pub.Source, Project: pub.Project}
	derived, lines, err := deriveAll(ctx, exec, recs, rd, cat, failed)
	if err != nil || derived == nil {
		return nil, err
	}
	for _, l := range lines {
		exec.Coverage(l)
	}
	if !exec.Runs(model.StageLink) {
		return nil, nil
	}
	routes := fileRoutes(cat, recs, modules)
	linked, llines, err := linkAll(ctx, exec, recs, rd, cat, fileModules(langs, formats), routes, lim, failed)
	if err != nil || linked == nil {
		return nil, err
	}
	if exec.Runs(model.StageAcross) {
		// Derive across reads the parts, their derived blobs and link's rows of their calls: it runs after link.
		alines, err := acrossAll(ctx, exec, recs, derived, linked, rd, langs, formats, lib, routes, failed)
		if err != nil || alines == nil {
			return nil, err
		}
		llines = append(llines, alines...)
	}
	var stored []run.CoverageLine
	for _, l := range llines {
		exec.Coverage(l)
		// What a run wrote is a fact of the run, not of the generation: the manifest of an unchanged rerun is the same.
		if !l.Written {
			stored = append(stored, l)
		}
	}
	if !exec.Runs(model.StagePublish) {
		return nil, nil
	}
	names := make([]store.LanguageName, 0, len(langs)+len(formats))
	for _, l := range langs {
		effects := cat.Labels(l.ID())
		if own, ok := l.(lang.OwnEffects); ok {
			effects = append(effects, own.OwnEffects()...)
		}
		open := false
		if u, ok := l.(lang.UnruledCallsOpen); ok {
			open = u.UnruledCallsOpen()
		}
		events := cat.Events(l.ID())
		if own, ok := l.(lang.OwnEvents); ok {
			events = append(events, own.OwnEvents()...)
		}
		bio := false
		if b, ok := l.(lang.BlockingIO); ok && b.BlockingIO() {
			bio = true
			// its sleeps, network and store calls, lock takes and waits block (the memgraph load labels them): the
			// coverage lists the label where its catalogue states any of them
			waits := slices.ContainsFunc(events, func(k model.EventKind) bool {
				return k == model.EventLockAcquire || k == model.EventRLockAcquire || k == model.EventJoin || k == model.EventAcquire
			})
			if waits || slices.ContainsFunc(effects, func(k model.LabelKind) bool {
				return k == model.LabelSleep || k == model.LabelNetwork || k == model.LabelStore
			}) {
				effects = append(effects, model.LabelBlocking)
			}
		}
		unset := store.UnsetInvalid
		if u, ok := l.(lang.UnsetFields); ok {
			unset = u.UnsetField()
		}
		var dialects []store.DialectName
		if d, ok := l.(lang.Dialects); ok {
			for _, x := range d.Dialects() {
				dialects = append(dialects, store.DialectName{Name: x.Name, Profile: x.Profile})
			}
		}
		names = append(names, store.LanguageName{ID: l.ID(), Name: l.Name(), Effects: effects, UnruledOpen: open, Events: events, BlockingIO: bio, Unset: unset,
			Profile: l.Profile(), Dialects: dialects})
	}
	for _, f := range formats {
		names = append(names, store.LanguageName{ID: f.ID(), Name: f.Name(), Effects: cat.Labels(f.ID()), Events: cat.Events(f.ID()), Format: true})
	}
	st, err := pub.Step(recs, derived, linked, modules, append(append(coverage, lines...), stored...), census, failed.rows, names)
	if err != nil {
		return nil, fmt.Errorf("planning publication: %w", err)
	}
	res, err := exec.Step(ctx, st)
	if err != nil {
		return nil, err
	}
	gen := res[len(res)-1]
	if planned(res) {
		return nil, nil
	}
	if gen.State == run.StateFailed {
		return nil, fmt.Errorf("publication failed: %s", gen.Err.Message)
	}
	for _, r := range res[:len(res)-1] {
		if r.State == run.StateFailed {
			return nil, fmt.Errorf("publishing %s failed: %s", r.ID.Name, r.Err.Message)
		}
	}
	if len(gen.Output) != 32 {
		return nil, fmt.Errorf("publication returned %d bytes, not the manifest's address", len(gen.Output))
	}
	next := store.NewPointer(pub.Project, pub.Repository, pub.Commit, store.Addr(gen.Output[:32]))
	layer, err := PublicationRuns(ctx, exec, pub.Source, next, lim, formats, cat)
	if err != nil {
		return nil, err
	}
	facts, err := libraryCallsRun(ctx, exec, pub.Source, next, lr.sums, lr.gaps, lr.base)
	if err != nil {
		return nil, fmt.Errorf("the generation's library summaries: %w", err)
	}
	layer = append(layer, facts...)
	if lr.libs != nil && lr.libs.OSV {
		lines, err := advisoriesRun(ctx, exec, pub.Source, next, lr.libs.Advisories, lr.libs.Held, langs)
		if err != nil {
			return nil, fmt.Errorf("the generation's advisories: %w", err)
		}
		layer = append(layer, lines...)
	}
	starts, err := startsRun(ctx, exec, pub.Source, next, cat)
	if err != nil {
		return nil, fmt.Errorf("the functions the generation's programs start: %w", err)
	}
	layer = append(layer, starts...)
	outputs, err := storeUnitOutputs(ctx, exec, pub, next, outBase)
	if err != nil {
		return nil, fmt.Errorf("storing the generation's unit-output table: %w", err)
	}
	layer = append(layer, outputs...)
	p, err := pub.Source.Publish(ctx, next)
	if err != nil {
		return nil, err
	}
	g, err := store.OpenGeneration(ctx, pub.Source, p)
	if err != nil {
		return nil, fmt.Errorf("opening the published generation: %w", err)
	}
	sizes, err := store.Summary(res[:len(res)-1], &g.Manifest)
	if err != nil {
		return nil, errors.Join(err, g.Close())
	}
	for _, l := range append(sizes, layer...) {
		exec.Coverage(l)
	}
	if err := g.Close(); err != nil {
		return nil, err
	}
	return &p, nil
}

// planned reports whether a step was only planned (-plan) without outputs: later steps cannot be planned from it.
func planned(rs []run.Result) bool {
	for _, r := range rs {
		if r.State == run.StatePlanned && r.Output == nil {
			return true
		}
	}
	return false
}

// storeCallLayer writes the call layer of the generation pointer p names (store.BuildCallLayer) before the pointer
// is published, so every published generation has one; a manifest whose record is stored already (an unchanged
// rerun) reuses it. A failure fails the publication: the pointer is not moved. Its lines: the record's nodes, rows
// and bytes (the generation's), and whether this run built it, in how long and how many test-runner entry rows
// name a callable no node has (the run's).
func storeCallLayer(ctx context.Context, exec *run.Executor, src store.Source, p store.Pointer) ([]run.CoverageLine, error) {
	g, err := store.OpenGeneration(ctx, src, p)
	if err != nil {
		return nil, err
	}
	line := func(label string, n int64, written bool) run.CoverageLine {
		return run.CoverageLine{Stage: model.StagePublish, Label: "call layer " + label, N: n, Written: written}
	}
	var r *model.CallLayer
	r, ok, err := g.CallLayer(ctx)
	built, size, unplaced, micros := int64(0), 0, 0, int64(0)
	if errors.Is(err, store.ErrNeedsReindex) {
		err = nil // a call layer this reader cannot read is built again, as a missing one is
	}
	if err == nil && !ok {
		start := exec.Now()
		if r, unplaced, err = store.BuildCallLayer(ctx, g); err == nil {
			built = 1
			micros = exec.Now().Sub(start).Microseconds()
			size, err = g.PutCallLayer(ctx, r)
		}
	}
	if err != nil {
		return nil, errors.Join(err, g.Close())
	}
	if built == 0 {
		data, err := store.EncodeGenCallLayer(r)
		if err != nil {
			return nil, errors.Join(err, g.Close())
		}
		size = len(data)
	}
	lines := []run.CoverageLine{line("nodes", int64(r.Head.Nodes), false), line("forward rows", int64(len(r.Fwd.To)), false), line("reverse rows", int64(len(r.Rev.To)), false),
		line("bytes", int64(size), false), line("built this run (0: reused)", built, true)}
	if built == 1 {
		lines = append(lines, line("build microseconds", micros, true),
			line("test entry rows naming no node (marks unknown)", int64(unplaced), true))
	}
	return lines, g.Close()
}
