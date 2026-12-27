package pipeline

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// annotate derives an explained function group in memory (once) and prints each body's facts, then its link
// facts from the scratch generation g (the same printer as -explain -generation).
func annotate(ctx context.Context, g *store.Generation, target string) func(w io.Writer, group []lang.ExplainBody, i int) error {
	var ds []*model.Derived
	var links *store.LinkPrinter
	file, _, _ := strings.Cut(target, ":")
	return func(w io.Writer, group []lang.ExplainBody, i int) error {
		if ds == nil {
			in := make([]derive.Input, len(group))
			for k, b := range group {
				in[k] = derive.Input{Body: b.Body, Ord: b.Ord, Lines: b.Lines, Nesting: b.Nesting}
			}
			var err error
			if ds, err = derive.Group(in, uint64(capacity.Constant(capacity.MaxDeriveWork)), uint8(capacity.MaxDeriveWork)); err != nil {
				return err
			}
			for k, b := range group {
				// The stored facts are the ones derived with the repository's never-returning callables.
				if d, ok, err := storedDerived(ctx, g, file, b.Name); err != nil {
					return err
				} else if ok {
					ds[k] = d
				}
			}
		}
		if err := translate.PrintDerived(w, group[i].Body, ds[i]); err != nil {
			return err
		}
		if links == nil {
			var err error
			if links, err = store.NewLinkPrinter(ctx, g); err != nil {
				return err
			}
		}
		rows, err := g.Files(ctx, file)
		if err != nil {
			return err
		}
		for _, r := range rows {
			cs, err := g.Callables(ctx, r.Unit, group[i].Name)
			if err != nil {
				return err
			}
			for _, c := range cs {
				if c.Name == group[i].Name && c.File == r.Key {
					return links.PrintLinks(ctx, w, c)
				}
			}
		}
		return fmt.Errorf("%w: %s is not in the published checkout", store.ErrNotFound, group[i].Name)
	}
}

// deriveAll runs the Derive step over every part and returns each unit's derived blobs (per unit, per part)
// and the step's counters as coverage lines; nil when the step was only planned.
func deriveAll(ctx context.Context, exec *run.Executor, recs []store.Unit, rd store.Reader, cat *catalog.Catalog, failed *failureLog) ([][]store.DerivedRef, []run.CoverageLine, error) {
	st, nr, groupOf, err := derive.Step(recs, rd, func(key, addr store.Addr) (bool, error) { return rd.Present(ctx, exec.Output, key, addr) }, noReturns(cat), ruled(cat), catches(cat))
	if err != nil {
		return nil, nil, err
	}
	res, err := exec.Step(ctx, st)
	if err != nil {
		return nil, nil, err
	}
	if planned(res) {
		return nil, nil, nil
	}
	out := make([][]store.DerivedRef, len(recs))
	totals := run.Counts{}
	// A callable is counted once however many units' exports name it: by its declaration key.
	never := map[model.KeyHash]bool{}
	members := make([][]int, nr) // per never-returns unit, its build units
	for ui, g := range groupOf {
		members[g] = append(members[g], ui)
	}
	for g, r := range res[:nr] {
		if r.State == run.StateFailed {
			// Its callers' calls into its members have an unknown status (they cut nothing); the unit fails alone,
			// its absence that of its build units.
			failed.add(r, nil, members[g])
			totals.Add(run.CountNoReturnFailed, r.Err.Class.String()+" "+r.Err.Reason.String(), 1)
			continue
		}
		es, err := derive.ReadExports(r.Output)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", r.ID.Name, err)
		}
		for _, e := range es {
			for _, d := range e.Decl {
				never[d] = true
			}
		}
	}
	totals.Add(run.CountNeverReturning, "", int64(len(never)))
	// A named unit without a record is not dropped: its importers' calls into it have an unknown status.
	t, s := store.IdentityTable(recs)
	for _, u := range recs {
		_, unpublished := u.Imports(t, s)
		for _, p := range unpublished {
			totals.Add(run.CountImportsUnpublished, p, 1)
		}
	}
	i := nr
	for ui, u := range recs {
		for range u.Rec.Parts.Addr {
			r := res[i]
			i++
			if r.State == run.StateFailed {
				// The part fails alone: its bodies' facts are Absent with the failure's reason.
				failed.add(r, nil, []int{ui})
				out[ui] = append(out[ui], store.DerivedRef{Absent: r.Err.Reason})
				totals.Add(run.CountDerivePartsFailed, r.Err.Class.String()+" "+r.Err.Reason.String(), 1)
				continue
			}
			c, err := derive.Counts(r.Output)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", r.ID.Name, err)
			}
			out[ui] = append(out[ui], c.Head)
			counts, err := c.Counts.Counts(&c.Strings)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", r.ID.Name, err)
			}
			totals.Merge(counts)
		}
	}
	return out, totals.Lines(), nil
}

// heal re-runs, once and inside this run, every resolve unit whose parts are missing from both the store and the
// run cache: their outputs in resolved are replaced. A part still missing after the re-run is
// a tool failure, never skipped.
func heal(ctx context.Context, exec *run.Executor, rs run.Step, resolved []run.Result, rd store.Reader) (int, error) {
	lost := func(r run.Result) (bool, error) {
		if r.State == run.StateFailed || r.Output == nil {
			return false, nil
		}
		us, err := store.ReadUnits([]store.UnitOutput{{Name: r.ID.Name, Output: r.Output}})
		if err != nil || len(us) == 0 {
			return false, err
		}
		for k, a := range us[0].Rec.Parts.Addr {
			ok, err := rd.Present(ctx, exec.Output, us[0].Rec.Parts.Key[k], a)
			if err != nil || !ok {
				return !ok, err
			}
		}
		return false, nil
	}
	var roots []int
	for i, r := range resolved {
		l, err := lost(r)
		if err != nil {
			return 0, err
		}
		if l {
			roots = append(roots, i)
		}
	}
	if len(roots) == 0 {
		return 0, nil
	}
	sub := run.Restrict(rs, roots)
	res, err := exec.Step(ctx, sub)
	if err != nil {
		return 0, err
	}
	byName := map[string]run.Result{}
	for _, r := range res {
		byName[r.ID.Name] = r
	}
	for _, i := range roots {
		r, ok := byName[rs.Units[i].ID.Name]
		if !ok {
			return 0, fmt.Errorf("re-running %s to restore its parts: no result", rs.Units[i].ID.Name)
		}
		if l, err := lost(r); err != nil || l {
			return 0, errors.Join(err, fmt.Errorf("%s: a part is still lost after re-running its unit: %w", r.ID.Name, store.ErrLost))
		}
		resolved[i] = r
	}
	return len(roots), nil
}

// noReturns is the catalogue's never-returning callees in derive's terms.
func noReturns(cat *catalog.Catalog) derive.NoReturn {
	out := derive.NoReturn{}
	for c, k := range cat.NoReturns() {
		out[derive.CallKey(c.Pkg, c.Recv, c.Name, 0)] = k
	}
	return out
}

// ruled is the library callees the catalogue has a rule of, in derive's terms (deferring one makes no recovered
// return reachable).
func ruled(cat *catalog.Catalog) derive.Ruled {
	out := derive.Ruled{}
	for _, c := range cat.Ruled() {
		out[derive.CallKey(c.Pkg, c.Recv, c.Name, 0)] = true
	}
	return out
}

// catches is the library callees a catalogue rule states stop the panics raised inside their call, in derive's terms.
func catches(cat *catalog.Catalog) derive.Catches {
	out := derive.Catches{}
	for _, c := range cat.Catches() {
		out[derive.CallKey(c.Pkg, c.Recv, c.Name, 0)] = true
	}
	return out
}

// storedDerived reads the published derived facts of the callable name in file.
func storedDerived(ctx context.Context, g *store.Generation, file, name string) (*model.Derived, bool, error) {
	rows, err := g.Files(ctx, file)
	if err != nil {
		return nil, false, err
	}
	for _, r := range rows {
		cs, err := g.Callables(ctx, r.Unit, name)
		if err != nil {
			return nil, false, err
		}
		for _, c := range cs {
			if c.Name == name && c.File == r.Key {
				d, err := g.Derived(ctx, c)
				return d, err == nil, err
			}
		}
	}
	return nil, false, nil
}
