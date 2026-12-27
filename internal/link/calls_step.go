package link

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// inSource is one incoming links blob of a calls unit: the unit that wrote it and its address.
type inSource struct {
	unit int
	addr store.Addr
}

// takenRef is a run of a unit's values-taken portion naming one target unit: rows [lo, hi) of the portion at addr.
type takenRef struct {
	addr   store.Addr
	lo, hi int
}

// subRef is one candidate sub-portion of a calls unit: span span of the node portion at addr.
type subRef struct {
	addr store.Addr
	span int
}

// callsSources are, per unit, what its calls unit reads of other units: the
// incoming links blobs written into it, the values-taken rows naming it, the candidate sub-portions naming it and
// its methods the generation's fallback nodes read by name (namedMethods).
type callsSources struct {
	dir   *store.InTable
	taken [][]takenRef
	subs  [][]subRef
	named [][]model.KeyHash
}

// in are the incoming links blobs written into unit u, from the incoming directory.
func (cs *callsSources) in(u int) []inSource {
	lo, hi := inRows(cs.dir, u)
	out := make([]inSource, 0, hi-lo)
	for k := lo; k < hi; k++ {
		out = append(out, inSource{unit: int(cs.dir.Source[k]), addr: cs.dir.Addr[k]})
	}
	return out
}

// callsSourcesOf builds the directory of the calls units' sources from the incoming directory dir, the link units'
// values-taken portions, the node portions' sub-portion tables and the join of the method postings with the keys
// the fallback requests read (namedMethods). It holds addresses and row ranges, and the keys of that join.
func callsSourcesOf(ctx context.Context, rd store.Reader, units []store.Unit, links []run.Result, ns *Nodes, dir *store.InTable) (*callsSources, error) {
	ux := newUnitIndex(units)
	n := len(units)
	var err error
	cs := &callsSources{dir: dir, taken: make([][]takenRef, n), subs: make([][]subRef, n)}
	target := func(t *model.LinkUnits, s *model.Strings, r uint32, from string) (int, error) {
		id := unitAt(t, s, r)
		p, ok := ux.row(id)
		if !ok {
			return 0, fmt.Errorf("%w: %s names unit %s, not published", store.ErrCorrupt, from, id.path)
		}
		return p, nil
	}
	for i, r := range links {
		if r.State == run.StateFailed {
			continue
		}
		o, err := readOutput(r.Output)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.ID.Name, err)
		}
		v, err := openPortions(ctx, rd, o.Portions)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.ID.Name, err)
		}
		vt := v.taken
		if vt == nil {
			return nil, errors.Join(fmt.Errorf("%w: %s: portions without values taken", store.ErrCorrupt, r.ID.Name), v.close())
		}
		for lo := 0; lo < len(vt.Target); {
			hi := lo
			for hi < len(vt.Target) && vt.Target[hi] == vt.Target[lo] {
				hi++
			}
			p, err := target(&vt.Units, &vt.Strings, vt.Target[lo], units[i].Name)
			if err != nil {
				return nil, errors.Join(err, v.close())
			}
			cs.taken[p] = append(cs.taken[p], takenRef{addr: o.Portions, lo: lo, hi: hi})
			lo = hi
		}
		if err := v.close(); err != nil {
			return nil, err
		}
	}
	for _, a := range append(append([]store.Addr(nil), ns.Unit...), ns.Range...) {
		if a == (store.Addr{}) {
			continue
		}
		v, err := openPortions(ctx, rd, a)
		if err != nil {
			return nil, err
		}
		if v.nodes == nil {
			return nil, errors.Join(fmt.Errorf("%w: blob %s is not a node portion", store.ErrCorrupt, a), v.close())
		}
		p := v.nodes
		for k, u := range p.SubUnit {
			t, err := target(&p.Units, &p.Strings, u, "a node portion")
			if err != nil {
				return nil, errors.Join(err, v.close())
			}
			cs.subs[t] = append(cs.subs[t], subRef{addr: a, span: k})
		}
		if err := v.close(); err != nil {
			return nil, err
		}
	}
	if cs.named, err = namedMethods(ctx, rd, units, links, target); err != nil {
		return nil, err
	}
	return cs, nil
}

// CallsStep plans the calls units after the nodes units: one per build unit whose
// link did not fail, writing its forward and reverse call-layer portions. Unit i of the result is the calls unit of
// the i-th unit the returned positions list. A calls unit reads its unit's call rows, the callable tables of the units
// it calls and of the units calling it, the incoming links blobs written into it, the values-taken rows naming it,
// the nodes it calls through and the candidate sub-portions naming it, and the failed sources that could call it; its
// key holds those, and of the repository only whether an entry loads its unit (loadedUnits) and whether some unit
// names a callee that selects methods by reflection or calls back a method of an operand of unknown type
// (selectionsOf), with the catalogue's reflective filters. escapes are, per unit, its accessor group's result, whose
// type escapes open the caller sets of reflectively selectable methods (reflectiveMethods).
//
// The keys and the units read the node portions and the values-taken portions through views mapped once for the
// step (sharedPortions); release unmaps them, after the step's units have run.
func CallsStep(ctx context.Context, in Input, scans, links []run.Result, m *Merged, ns *Nodes, dir *store.InTable,
	escapes []run.Result) (st run.Step, plan []int, release func() error, err error) {
	views := newSharedPortions(in.Reader)
	st, plan, err = callsStep(ctx, in, scans, links, m, ns, dir, escapes, views)
	if err != nil {
		return run.Step{}, nil, nil, errors.Join(err, views.close())
	}
	return st, plan, views.close, nil
}

func callsStep(ctx context.Context, in Input, scans, links []run.Result, m *Merged, ns *Nodes, dir *store.InTable,
	escapes []run.Result, views *sharedPortions) (run.Step, []int, error) {
	stamp, err := stamp()
	if err != nil {
		return run.Step{}, nil, err
	}
	ux := newUnitIndex(in.Units)
	ids := ux.ids()
	mods, err := newModules(in.Units, in.FileModules)
	if err != nil {
		return run.Step{}, nil, err
	}
	srcs, err := callsSourcesOf(ctx, in.Reader, in.Units, links, ns, dir)
	if err != nil {
		return run.Step{}, nil, err
	}
	marks, err := callsMarkersOf(ctx, in, scans, links, m, ns, mods, ux)
	if err != nil {
		return run.Step{}, nil, err
	}
	loaded, err := loadedUnits(ctx, in, scans, ux)
	if err != nil {
		return run.Step{}, nil, err
	}
	selects, err := selectionsOf(ctx, in, links)
	if err != nil {
		return run.Step{}, nil, err
	}
	// callablesKey is what a key holds of unit p's callable table: the keys in unit-wide index order, or that its
	// link failed (calls into it end at its failed-unit declaration).
	callablesKey := func(p int) ([]byte, error) {
		if links[p].State == run.StateFailed {
			return []byte("link failed " + in.Units[p].Name), nil
		}
		sh, err := scanHead(scans[p].Output)
		if err != nil {
			return nil, err
		}
		return append([]byte(in.Units[p].Name), sh.Callables[:]...), nil
	}
	st := run.Step{Stage: model.StageLink, Phase: "calls", Memory: capacity.ResolveMemory}
	var plan []int
	for i := range in.Units {
		if err := ctx.Err(); err != nil {
			return run.Step{}, nil, err
		}
		if links[i].State == run.StateFailed {
			continue
		}
		i, u := i, &in.Units[i]
		lh, callees, dg, err := callsKeyInputs(ctx, views, in, links, ns, mods, srcs, i)
		if err != nil {
			return run.Step{}, nil, err
		}
		// The unit's identity: its portions name it, and two units can have equal call rows.
		self := &rowHash{}
		self.unit(ids[i])
		parts := append([][]byte{[]byte("link calls"), self.b, lh[:]}, stamp...)
		others := map[int]bool{}
		for _, id := range callees {
			if r, ok := ux.row(id); ok {
				others[r] = true
			}
		}
		for _, s := range srcs.in(i) {
			others[s.unit] = true
			parts = append(parts, s.addr[:])
		}
		for _, p := range sortedInts(others) {
			k, err := callablesKey(p)
			if err != nil {
				return run.Step{}, nil, err
			}
			parts = append(parts, k)
		}
		parts = append(append(append(parts, dg[:]), marks[i].key()...), routedKey(in, i), []byte{boolByte(loaded[i])}, selects.key(),
			escapesKey(escapes[i]))
		key := run.KeyOf(parts...)
		plan = append(plan, i)
		st.Units = append(st.Units, run.Spec{
			ID:      run.UnitID{Step: model.StageLink, Kind: run.UnitBuildUnit, Name: "calls " + u.Name},
			Cost:    unitCost(u) / 4,
			Library: isLibrary(u),
			Key:     func([]run.Result) (run.Key, error) { return key, nil },
			Work: func(ctx context.Context, ru run.Unit, _ []run.Result) ([]byte, error) {
				return callsUnit(ctx, ru, in, views, scans, links, ns, ids, mods, ux, srcs, marks[i], loaded[i], selects, escapes[i], i)
			},
			// No Holds: the call-layer portions it names are the generation's (Manifest.Units.CallFwd, Manifest.Rev),
			// which retention keeps while the generation is kept.
			Reuse: storedCheck(in.Reader, callsHolds),
		})
	}
	return st, plan, nil
}

// callsHolds is what a calls unit's output names that its reuse reads: its forward and reverse call-layer portions.
func callsHolds(out []byte) ([][32]byte, error) {
	c, err := readCalls(out)
	if err != nil {
		return nil, err
	}
	return blobsHeld(append([]store.Addr{c.Forward}, c.Reverse...)...), nil
}

func sortedInts(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}
