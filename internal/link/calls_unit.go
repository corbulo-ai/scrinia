package link

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// callsUnit builds unit self's forward and reverse call-layer portions: its static, interface
// and function-value calls to repository callables and external declarations, a call through a node reaching the
// node, whose candidates are stored once; the calls into it from the incoming links blobs; the rows from the called
// nodes it has candidates in; and per callable its caller-set completeness.
func callsUnit(ctx context.Context, ru run.Unit, in Input, views *sharedPortions, scans, links []run.Result, ns *Nodes, ids []unitID, mods *modules, ux *unitIndex,
	srcs *callsSources, marks *callsMarks, loaded bool, selects librarySelections, escapes run.Result, self int) (out []byte, err error) {
	phase := ru.Profile().Phase // its top-level passes
	done := phase("outgoing calls")
	v, err := openLink(ctx, in.Reader, links[self].Output)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, v.close()) }()
	o := v.tables
	counts := run.Counts{}
	uc := newUnitCalls(&o.Callables)
	if !loaded {
		// no entry loads the unit: its initialisers never run, so they are no entries (loadedUnits)
		for i := range uc.flags {
			uc.flags[i] &^= model.CallableInit
		}
	}
	callables := map[int]map[model.KeyHash]uint32{self: uc.at}
	unlinked := map[int]map[model.KeyHash]bool{} // per unit read, its declarations ExportUnlinked
	// callableAt is the unit-wide index of key in unit p's callable table (p's link did not fail).
	callableAt := func(p int, key model.KeyHash) (uint32, bool, error) {
		at, ok := callables[p]
		if !ok || unlinked[p] == nil {
			fill := !ok
			if fill {
				at = map[model.KeyHash]uint32{}
			}
			un := map[model.KeyHash]bool{}
			err := withScan(ctx, in.Reader, scans[p].Output, func(sc *model.LinkScan) error {
				for i, k := range sc.Callables.Key {
					if fill {
						at[k] = uint32(i)
					}
				}
				for r, k := range sc.Exports.Key {
					if sc.Exports.Flags[r]&model.ExportUnlinked != 0 {
						un[k] = true
					}
				}
				return nil
			})
			if err != nil {
				return 0, false, err
			}
			callables[p], unlinked[p] = at, un
		}
		i, ok := at[key]
		return i, ok, nil
	}
	nl := sharedNodeLookup(ctx, views, ns, mods)
	nodes := outputNodes(o)
	names := map[[2]any][2]string{}
	for i := range o.Names.Key {
		names[[2]any{o.Names.Unit[i], o.Names.Key[i]}] = [2]string{optAt(&o.Strings, o.Names.Recv[i]), optAt(&o.Strings, o.Names.Name[i])}
	}
	calledBy := map[uint32]model.Reason{} // the unit's callables a library calls, and why their callers are open (calledBack)
	c := &o.Calls
	for i, k := range c.Kind {
		if c.Src[i].Unit != 0 {
			counts.Add(run.CountCallRowsNotCallable, "", 1) // a call row is always from the unit's own body
			continue
		}
		from, ok := uc.at[c.Src[i].Key]
		if !ok {
			counts.Add(run.CountCallRowsNotCallable, "", 1)
			continue
		}
		dst := c.Dst[i]
		id := unitAt(&o.Units, &o.Strings, dst.Unit)
		exact := c.Prov[i].Compl == model.CompletenessExact
		aux := layerAux(k, c.Aux[i])
		var node nodeRef
		if id.kind == model.LinkUnitDispatch {
			// The site's row is to the node; the node's set may be open where the site's interface is sealed (an
			// implementer's unit failed), and the row is then open too.
			node = nodes[dst.Key]
			_, repo := mods.units[node.pkg]
			compl, reason, err := nl.head(node, repo)
			if err != nil {
				return nil, err
			}
			node.compl, node.reason = compl, reason
			exact = exact && compl != model.CompletenessOpen
		}
		if !exact && aux&model.AuxCreation == 0 { // a function value made is no call of its callable
			uc.open[from]++
		}
		nm := names[[2]any{dst.Unit, dst.Key}]
		switch id.kind {
		case model.LinkUnitRepo:
			p, ok := ux.row(id)
			if !ok {
				counts.Add(run.CountCallRowsUnpublished, "", 1)
				continue
			}
			if links[p].State == run.StateFailed {
				// The callee's unit failed to link: the row stays, to the unit's declaration, Open.
				fid := id
				fid.kind = model.LinkUnitFailed
				add(uc.fwd, from, end{unit: -1, ext: extEnd{id: fid, key: dst.Key}}, k, aux, false)
				counts.Add(run.CountCallRowsIntoFailedLink, "", 1)
				continue
			}
			to, ok, err := callableAt(p, dst.Key)
			if err != nil {
				return nil, err
			}
			if !ok && unlinked[p][dst.Key] {
				// a callable whose key another callable of its unit shares (failRepeated): which body runs is not
				// known; the row stays, to its declaration, Open, as a call into a unit whose link failed
				fid := id
				fid.kind = model.LinkUnitFailed
				add(uc.fwd, from, end{unit: -1, ext: extEnd{id: fid, key: dst.Key}}, k, aux, false)
				counts.Add(run.CountCallRowsIntoFailedLink, "", 1)
				continue
			}
			if !ok {
				counts.Add(run.CountCallRowsNoBody, "", 1) // a declaration without a body: not a node
				continue
			}
			add(uc.fwd, from, end{unit: p, idx: to}, k, aux, exact)
			if p == self {
				add(uc.rev, to, end{unit: self, idx: from}, k, aux, exact)
				if k == model.EdgeKCallback {
					called(calledBy, to, c.Reason[i])
				}
			}
		case model.LinkUnitLibrary, model.LinkUnitMissing, model.LinkUnitFailed:
			if id.kind == model.LinkUnitFailed {
				counts.Add(run.CountCallRowsIntoFailedLink, "", 1)
			}
			add(uc.fwd, from, end{unit: -1, ext: extEnd{id: id, key: dst.Key, recv: nm[0], name: nm[1]}}, k, aux, exact)
		case model.LinkUnitFallback:
			// an indirect call's fallback node: listed by a break, never a call-layer row
		case model.LinkUnitDispatch:
			add(uc.fwd, from, end{unit: -1, ext: extEnd{id: id, key: dst.Key, recv: nm[0], name: nm[1]}}, k, aux, exact)
		case model.LinkUnitInvalid, model.LinkUnitOpaque:
		}
	}
	done()
	done = phase("incoming calls")
	for _, s := range srcs.in(self) {
		if err := uc.incoming(ctx, in.Reader, ids[s.unit], s, callableAt, calledBy); err != nil {
			return nil, err
		}
	}
	done()
	done = phase("open caller sets")
	// The caller sets that may be larger than the stored rows: callable from outside the repository, taken as a
	// value (a literal or a function whose value is used other than as the callee of its call: its callers are also
	// the calls that value reaches, spec 1 row 33), a method a library calls by reflection, a method of a type
	// implementing an open interface, or callable by a unit that failed. A literal only called where it is written has exactly its stored rows. Taken as a value
	// is marked last: a caller set open UsedAsValue is open for no other reason. Callable from outside is marked just
	// before it: an exported function that a library calls too has the library's reason, where that has one of its own.
	// A callable carrying a macro the index does not expand (CallableMacroApplied: a Rust proc-macro attribute such
	// as #[rstest] or #[fixture]) may be registered or called by the code the macro writes.
	for i, f := range uc.flags {
		if f&model.CallableMacroApplied != 0 {
			uc.mark(uint32(i), model.ReasonUnexpandedMacro)
		}
	}
	// A callable a library calls (by reflection, a registration naming methods by prefix; or a callback a rule
	// states) has callers no call in code states.
	for i := range uc.keys {
		if r, ok := calledBy[uint32(i)]; ok {
			uc.mark(uint32(i), r)
		}
	}
	if err := uc.reflectiveMethods(ctx, in, scans[self].Output, selects, escapes); err != nil {
		return nil, err
	}
	taken := map[uint32]bool{}
	err = eachTaken(ctx, views, srcs.taken[self], func(k model.KeyHash) {
		if i, ok := uc.at[k]; ok {
			taken[i] = true
		}
	})
	if err != nil {
		return nil, err
	}
	// An open interface opens its implementers' methods' caller sets, the interface first in (package, name) order
	// giving the reason.
	type ifaceOpen struct {
		pkg, typ string
		reason   model.Reason
	}
	opens := map[uint32]ifaceOpen{}
	// a method a fallback node reads by its name (an untyped value's member call) may be called by that
	// call, which states no row to it: its caller set is open (OpenDispatch), never closed with no caller. The node
	// stores no value: the methods are the join of the method postings with the keys the nodes read (namedMethods)
	named := map[uint32]bool{}
	for _, k := range srcs.named[self] {
		if i, ok := uc.at[k]; ok { // a method without a body is not a callable of the call layer
			named[i] = true
		}
	}
	err = eachSub(ctx, views, srcs.subs[self], func(s subRow) {
		i, ok := uc.at[s.key]
		if !ok {
			return // a candidate without a body is not a callable of the call layer
		}
		n := s.node
		if s.taken {
			// the node's method is taken as a value: the calls that value reaches call this candidate too (spec 1
			// row 33), as for a creation row into a declared function
			taken[i] = true
		}
		if s.called {
			switch n.kind {
			case model.DispatchFallback: // never followed, and it stores no candidate: no sub-portion row names one
			case model.DispatchInterface, model.DispatchStructural, model.DispatchVirtual:
				add(uc.rev, i, end{unit: -1, ext: extEnd{id: unitID{kind: model.LinkUnitDispatch, path: n.pkg}, key: n.key, recv: n.typ, name: n.name}},
					model.EdgeKInterface, 0, n.compl != model.CompletenessOpen)
			case model.DispatchInvalid:
			}
		}
		if n.kind != model.DispatchInterface || n.compl != model.CompletenessOpen {
			return
		}
		if o, ok := opens[i]; !ok || n.pkg < o.pkg || n.pkg == o.pkg && n.typ < o.typ {
			opens[i] = ifaceOpen{pkg: n.pkg, typ: n.typ, reason: n.reason}
		}
	})
	if err != nil {
		return nil, err
	}
	for i := range uc.keys {
		if o, ok := opens[uint32(i)]; ok {
			uc.mark(uint32(i), o.reason)
		}
		if named[uint32(i)] {
			uc.mark(uint32(i), model.ReasonOpenDispatch)
		}
	}
	for i, k := range uc.keys {
		if marks.all || marks.keys[k] {
			uc.mark(uint32(i), model.ReasonInternalFailure)
		}
		if why, ok := marks.absentKeys[k]; ok {
			uc.mark(uint32(i), why)
		}
		if marks.absent != model.ReasonInvalid {
			uc.mark(uint32(i), marks.absent)
		}
	}
	// A callable a routed file exports under one of its rules' export names is called by the framework (an entry by
	// convention, derive across's): open, OutsideCode, as a registered function's caller set is (routedCallables).
	if routed := routedFiles(in, self); len(routed) > 0 {
		err = withScan(ctx, in.Reader, scans[self].Output, func(sc *model.LinkScan) error {
			for r := range routedCallables(routed, sc) {
				k := sc.Callables.Key[r]
				i, ok := uc.at[k]
				if !ok {
					return fmt.Errorf("%w: scan callable %x is not in the unit's call layer", store.ErrCorrupt, k[:4])
				}
				uc.mark(i, model.ReasonOutsideCode)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for i, f := range uc.flags {
		if f&model.CallableOutside != 0 {
			uc.mark(uint32(i), model.ReasonOutsideCode)
		}
	}
	for i := range uc.keys {
		if taken[uint32(i)] {
			uc.mark(uint32(i), model.ReasonUsedAsValue)
			uc.flags[i] |= model.CallableValueTaken
		}
	}
	uc.count(counts)
	done()
	defer phase("store")()
	return putCalls(ctx, ru, in.Reader, uc, ids, self, counts)
}

// incoming adds the calls into unit self of the incoming links blob s as reverse rows: every call row from a
// callable of s's unit to a callable of self (row 0 of an incoming blob's unit table is its target).
func (uc *unitCalls) incoming(ctx context.Context, rd store.Reader, source unitID, s inSource,
	callableAt func(int, model.KeyHash) (uint32, bool, error), calledBy map[uint32]model.Reason) error {
	m, err := rd.Source.Open(ctx, rd.Project, s.addr)
	if err != nil {
		return &run.ToolError{Err: err}
	}
	var t model.LinkTable
	i, ok := m.First(store.SecLinks)
	if !ok {
		return errors.Join(fmt.Errorf("%w: links blob without its table", store.ErrCorrupt), m.Close())
	}
	if err := m.View(i, store.SecLinks, &t); err != nil {
		return errors.Join(err, m.Close())
	}
	if err := store.CheckLinks(&t); err != nil {
		return errors.Join(err, m.Close())
	}
	ed := &t.Edges
	for k, kind := range ed.Kind {
		if !layerRow(kind) || ed.Dst[k].Unit != 0 || unitAt(&t.Units, &t.Strings, ed.Src[k].Unit) != source {
			continue
		}
		from, ok, err := callableAt(s.unit, t.Keys[ed.Src[k].Key])
		if err != nil {
			return errors.Join(err, m.Close())
		}
		to, found := uc.at[t.Keys[ed.Dst[k].Key]]
		if !ok || !found {
			continue // the caller's unit counts a row from or to no callable
		}
		add(uc.rev, to, end{unit: s.unit, idx: from}, kind, layerAux(kind, ed.Aux[k]), ed.Prov[k].Compl == model.CompletenessExact)
		if kind == model.EdgeKCallback {
			called(calledBy, to, ed.Reason[k])
		}
	}
	return m.Close()
}

// called records that a library calls callable i by a row of reason r; reflection is kept over outside code.
func called(by map[uint32]model.Reason, i uint32, r model.Reason) {
	if by[i] != model.ReasonReflection {
		by[i] = calledBack(r)
	}
}

// putCalls writes the unit's two call-layer portions and returns the calls unit's output; what it wrote in this run
// is reported through unit ru (Wrote), never in the output.
func putCalls(ctx context.Context, ru run.Unit, rd store.Reader, uc *unitCalls, ids []unitID, self int, counts run.Counts) ([]byte, error) {
	out := &store.CallsOutput{}
	for _, rev := range []bool{false, true} {
		shards, err := uc.portions(ids, self, rev)
		if err != nil {
			return nil, err
		}
		for _, data := range shards {
			countBlob(counts, store.KindCallLayer, data)
			a, wrote, err := putBlob(ctx, rd, data)
			if err != nil {
				return nil, err
			}
			if wrote {
				if err := errors.Join(ru.Wrote(run.CountLayerBlobsWritten, 1), ru.Wrote(run.CountLayerBytesWritten, int64(len(data)))); err != nil {
					return nil, err
				}
			}
			if rev {
				out.Reverse = append(out.Reverse, a)
			} else {
				out.Forward = a
			}
		}
	}
	rows, err := store.CounterRowsOf(counts, model.NewInterner(&out.Strings))
	if err != nil {
		return nil, err
	}
	out.Counts = rows
	b := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	if err := b.Add(store.SecCalls, 0, 0, out); err != nil {
		return nil, err
	}
	return b.Bytes()
}
