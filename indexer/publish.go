package indexer

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/internal/boundary"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// afterPublish records the published generation in the run's coverage: its number, its units and the time and
// resident memory of opening its manifest; with ProjectLink it runs the project step (returning what the project
// manifest holds); it records the store's census, and with GC it applies retention.
func afterPublish(ctx context.Context, cfg Config, ex *run.Executor, dir store.Dir, p store.Pointer) (string, error) {
	before := rss()
	start := cfg.Now()
	g, err := store.OpenGeneration(ctx, dir, p)
	if err != nil {
		return "", err
	}
	units := len(g.Manifest.Units.ImportPath)
	opened := cfg.Now().Sub(start)
	after := rss()
	if err := g.Close(); err != nil {
		return "", err
	}
	ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: "generation number", N: int64(p.Generation)})
	ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: "units in the manifest", N: int64(units)})
	ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: "manifest open: microseconds", N: opened.Microseconds()})
	ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: "manifest open: resident bytes added", N: after - before})
	var link string
	if cfg.ProjectLink {
		text, err := projectLink(ctx, dir, cfg.Project)
		if err != nil {
			return text, fmt.Errorf("project link: %w", err)
		}
		link = text
	}
	if err := storeCensus(ctx, ex, dir, cfg.Project); err != nil {
		return link, err
	}
	if !cfg.GC {
		return link, nil
	}
	res, err := dir.GC(ctx, cfg.Project, cfg.Retain, cfg.StoreBound)
	if err != nil {
		return link, err
	}
	ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: "retention: pointers removed", N: int64(res.Pointers)})
	ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: "retention: blobs removed", N: int64(res.Blobs)})
	ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: "retention: bytes removed", N: res.Bytes})
	ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: "retention: generations dropped for the store bound", N: int64(res.DroppedForBound)})
	ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: "retention: generations kept for a reader lease", N: int64(res.Leased)})
	ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: "retention: project manifest pointers removed", N: int64(res.ProjectPointers)})
	for _, n := range res.DroppedProjects {
		ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: "retention: dropped project manifest (older than the project manifests kept)", N: int64(n)})
	}
	// Every drop is reported by name.
	for _, d := range res.Dropped {
		why := "older than the generations kept"
		if d.ForBound {
			why = "to fit the store bound"
		}
		ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: fmt.Sprintf("retention: dropped generation of %s (%s)", d.Repository, why),
			N: int64(d.Generation)})
	}
	return link, nil
}

// storeCensus reports what the project's store holds by blob kind, in kind order: every retained generation of its
// repositories and the blobs a later run reuses (before retention, when GC applies it).
func storeCensus(ctx context.Context, ex *run.Executor, dir store.Dir, project string) error {
	census, err := dir.Census(ctx, project)
	if err != nil {
		return err
	}
	kinds := make([]store.Kind, 0, len(census))
	for k := range census {
		kinds = append(kinds, k)
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })
	for _, k := range kinds {
		ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: fmt.Sprintf("store blobs of kind %s", k), N: census[k].Blobs})
		ex.Coverage(run.CoverageLine{Stage: model.StagePublish, Label: fmt.Sprintf("store bytes of kind %s", k), N: census[k].Bytes})
	}
	return nil
}

// LinkProject is the project step on its own: under the project's writer lease it builds
// the project manifest from every repository's latest generation in the store at root and publishes it, returning
// what the published manifest holds as text. A store whose repositories cannot be linked (none, or one another
// version wrote) wraps held.ErrNotFound or held.ErrNeedsReindex.
func LinkProject(ctx context.Context, root, project string) (string, error) {
	dir := store.Dir{Root: root}
	if err := dir.Sweep(project); err != nil {
		return "", fmt.Errorf("indexer: %w", err)
	}
	pins, err := dir.OpenPins(project)
	if err != nil {
		return "", fmt.Errorf("indexer: %w", err)
	}
	dir.Pins = pins
	text, err := projectLink(ctx, dir, project)
	if err = errors.Join(err, pins.Close()); err != nil {
		return text, fmt.Errorf("indexer: project link: %w", err)
	}
	return text, nil
}

// projectLink is the project step: it publishes the project manifest of every
// repository's latest generation and returns what the published manifest holds, read back from the store.
func projectLink(ctx context.Context, dir store.Dir, project string) (string, error) {
	pub, err := dir.LinkProject(ctx, project)
	if err != nil {
		return "", err
	}
	pr, err := dir.OpenProject(ctx, project, pub.Pointer.Number)
	if err != nil {
		return "", err
	}
	var w strings.Builder
	state := "published"
	if !pub.Published {
		state = "unchanged (the latest project manifest already is this one)"
	}
	fmt.Fprintf(&w, "project %s manifest %d %s: %s (format %d, model %d)\n", project, pr.Pointer.Number, state, pr.Pointer.Manifest,
		pr.Pointer.Format, pr.Pointer.Model)
	printProject(&w, &pr.Manifest)
	return w.String(), pr.Close()
}

// printProject writes a project manifest: its repositories at their generations, its module map with every
// ambiguity and the repositories declaring it, its project requirements, and the counts.
func printProject(w *strings.Builder, pm *store.ProjectManifestRecord) {
	s := &pm.Strings
	repo := func(r uint32) string { return s.At(pm.Repos.Repository[r]) }
	for i := range pm.Repos.Repository {
		fmt.Fprintf(w, "repository %s generation %d at %s: manifest %s\n", repo(uint32(i)), pm.Repos.Generation[i],
			s.At(pm.Repos.Commit[i]), pm.Repos.Manifest[i])
	}
	mt := &pm.Modules
	module := func(m uint32) string { return s.At(mt.Ecosystem[m]) + " " + s.At(mt.Name[m]) }
	provider := func(m uint32) string {
		if mt.Provider[m] != model.NoIndex {
			return "provider " + repo(mt.Provider[m])
		}
		var names []string
		for p := mt.ProvFirst[m]; p < mt.ProvFirst[m]+mt.ProvCount[m]; p++ {
			if n := repo(pm.Providers.Repo[p]); len(names) == 0 || names[len(names)-1] != n {
				names = append(names, n)
			}
		}
		return fmt.Sprintf("ambiguous between %s (%s)", strings.Join(names, ", "), strings.TrimPrefix(mt.Reason[m].String(), "Reason"))
	}
	ambiguous := 0
	for i := range mt.Name {
		if mt.Provider[i] == model.NoIndex {
			ambiguous++
		}
		fmt.Fprintf(w, "module %s: %s\n", module(uint32(i)), provider(uint32(i)))
	}
	q := &pm.Requirements
	for i := range q.Repo {
		requested := "no version"
		if q.Requested[i] != model.NoStr {
			requested = s.At(q.Requested[i])
		}
		fmt.Fprintf(w, "requirement %s → %s %s (%s): %s\n", repo(q.Repo[i]), module(q.Module[i]), requested,
			strings.TrimPrefix(q.Form[i].String(), "Form"), provider(q.Module[i]))
	}
	fmt.Fprintf(w, "project: %d repositories, %d modules, %d ambiguous, %d project requirements\n", len(pm.Repos.Repository),
		len(mt.Name), ambiguous, len(q.Repo))
}

// stallTick is how often the run's ledger is read for a stall: well under run.StallQuiet, so a stall event comes
// within seconds of the quiet passing.
const stallTick = 5 * time.Second

// watchStalls emits a stall event naming the longest-running units whenever no unit has settled for
// run.StallQuiet, at most once per run.StallQuiet while the stall lasts (run.Stalls over the run's ledger); a
// ledger it cannot read is a notice.
func watchStalls(ctx context.Context, cfg Config, ser *boundary.Serial, notice func(string, ...any)) (stop func() error) {
	st := run.NewStalls(cfg.Out)
	return capacity.Every(ctx, "index stall watch", stallTick, func(context.Context) {
		line, ok, err := st.Check(cfg.Now())
		switch {
		case err != nil:
			notice("reading the ledger for stalls: %v", err)
		case ok:
			ser.Deliver(Event{Kind: EventStall, Text: line})
		}
	})
}

// peakRSS reads the process's peak resident set (VmHWM) from /proc; 0 when unavailable.
func peakRSS() int64 { return procStatus("VmHWM:") }

// rss reads the process's resident set (VmRSS) from /proc; 0 when unavailable.
func rss() int64 { return procStatus("VmRSS:") }

// procStatus is the bytes of a kB field of /proc/self/status; 0 when unavailable.
func procStatus(field string) int64 {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(sc.Text(), field); ok {
			kb, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "kB")), 10, 64)
			if err == nil {
				return kb << 10
			}
		}
	}
	return 0
}
