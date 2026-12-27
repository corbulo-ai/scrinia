package link

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// namedMethods are, per unit, the keys of its methods a fallback node of the generation reads by their name (sorted,
// each once): a call of a member of that name on a value of no established type (x.onDone(r)) may run
// the method and states no row to it, so its caller set is open (OpenDispatch), never closed with no caller. A
// fallback node stores no value, so the mark is a join of two stored sets: the method posting keys the fallback
// requests of every link unit read (fallbackPostings, the rule's one statement: the key of the name, whatever
// number of arguments the call passes), and the value-posting rows of every link unit under one of those keys (a
// method with a body is posted under its name: scan). Both are read from the link
// units' own portions, so a merge range or a node range that failed removes no mark. target resolves a posting
// row's unit to its row of units.
func namedMethods(ctx context.Context, rd store.Reader, units []store.Unit, links []run.Result,
	target func(t *model.LinkUnits, s *model.Strings, r uint32, from string) (int, error)) ([][]model.KeyHash, error) {
	each := func(f func(i int, v *portionView) error) error {
		for i, r := range links {
			if r.State == run.StateFailed {
				continue
			}
			o, err := readOutput(r.Output)
			if err != nil {
				return fmt.Errorf("%s: %w", r.ID.Name, err)
			}
			v, err := openPortions(ctx, rd, o.Portions)
			if err != nil {
				return fmt.Errorf("%s: %w", r.ID.Name, err)
			}
			if v.reqs == nil || v.values == nil {
				return errors.Join(fmt.Errorf("%w: %s: portions without node requests or value postings", store.ErrCorrupt, r.ID.Name), v.close())
			}
			if err := errors.Join(f(i, v), v.close()); err != nil {
				return err
			}
		}
		return ctx.Err()
	}
	read := map[model.KeyHash]bool{} // the method posting keys some fallback node reads
	err := each(func(_ int, v *portionView) error {
		r := v.reqs
		for q, k := range r.Key {
			if r.Kind[q] != model.RequestFallback || r.Basis[q] != model.FallbackNameArity {
				continue // only a name-arity node reads method keys
			}
			for _, p := range fallbackPostings(k, fallbackReq{basis: r.Basis[q], arity: r.Arity[q], name: optAt(&r.Strings, r.Name[q])}) {
				if p.methods {
					read[p.key] = true
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	named := make([][]model.KeyHash, len(units))
	if len(read) == 0 {
		return named, nil
	}
	err = each(func(i int, v *portionView) error {
		vp := v.values
		for r, k := range vp.Sig {
			if !read[k] || vp.Units.Kind[vp.Unit[r]] != model.LinkUnitRepo {
				continue
			}
			p, err := target(&vp.Units, &vp.Strings, vp.Unit[r], units[i].Name)
			if err != nil {
				return err
			}
			named[p] = append(named[p], vp.Key[r])
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for p := range named {
		sortKeys(named[p])
		named[p] = compactKeys(named[p])
	}
	return named, nil
}

// compactKeys removes the repeated keys of sorted ks, in place.
func compactKeys(ks []model.KeyHash) []model.KeyHash {
	out := ks[:0]
	for i, k := range ks {
		if i == 0 || k != ks[i-1] {
			out = append(out, k)
		}
	}
	return out
}
