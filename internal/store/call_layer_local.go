package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The call-layer rows of indirect calls resolved inside their function: derive across stores, per
// indirect call, the callable values made in the function that its callee value can be (AcrossFuncValues); link
// stores, per value made, its creation row naming the callable (or the dispatch node of an interface method value).
// Publication joins the two into EdgeKFuncValue rows from the caller to that callable. It is a join of stored rows:
// nothing is decided here.

// linkSite is a call or creation op of a repository callable: its key and its op.
type linkSite struct {
	key model.KeyHash
	op  uint32
}

// linkEnd is the far end of one link row, as the row's table names it.
type linkEnd struct {
	t   *model.LinkTable
	ref model.LinkRef
	ok  bool // the creation row is exact
}

// localCalls adds the forward (and, into a repository callable, reverse) rows of every unit's locally resolved
// indirect calls. A row is exact when the call's value is exactly one value made in the function and its creation
// row is exact; a closed set's member when it is one of several made values and nothing else; Open (a candidate)
// when the value may also come from outside the function or a creation row is Open. Rows of one caller, callee and
// call mode are one row counting their sites, as link's portions count them.
func (w *layerBuild) localCalls(ctx context.Context) error {
	g := w.g
	n, err := u32(g.UnitCount(), "units")
	if err != nil {
		return err
	}
	for u := uint32(0); u < n; u++ {
		if g.LinkAbsent(u) != model.ReasonInvalid || g.CallAbsent(u) != model.ReasonInvalid {
			continue // its callables are absent from the call layer, or their calls are Absent
		}
		tabs, err := g.Links(ctx, u)
		if err != nil {
			return err
		}
		creation := map[linkSite][]linkEnd{}
		mode := map[linkSite]uint32{} // per indirect call, its fallback row's call-mode aux
		for _, t := range tabs {
			e := &t.Edges
			for i, k := range e.Kind {
				s := e.Src[i]
				if s.Unit != 0 {
					continue
				}
				at := linkSite{key: t.Keys[s.Key], op: s.Sub}
				switch {
				case k == model.EdgeKFallback:
					mode[at] = e.Aux[i]
				case (k == model.EdgeKStatic || k == model.EdgeKInterface) && e.Aux[i]&model.AuxCreation != 0:
					creation[at] = append(creation[at], linkEnd{t: t, ref: e.Dst[i], ok: e.Prov[i].Compl == model.CompletenessExact})
				}
			}
		}
		callers := map[model.KeyHash]bool{}
		for at := range mode {
			callers[at.key] = true
		}
		count, err := u32(g.CallableCount(u), "unit callables")
		if err != nil {
			return err
		}
		for i := uint32(0); i < count; i++ {
			c, err := g.Callable(ctx, u, i)
			if err != nil {
				return err
			}
			if !callers[c.Key] {
				continue
			}
			if err := w.localCallsOf(ctx, c, creation, mode); err != nil {
				return err
			}
		}
	}
	return nil
}

// localCallsOf adds callable c's locally resolved indirect calls.
func (w *layerBuild) localCallsOf(ctx context.Context, c CallableRow, creation map[linkSite][]linkEnd, mode map[linkSite]uint32) error {
	x, err := w.g.Across(ctx, c)
	if err != nil {
		return err
	}
	if x.Head.Status != model.DeriveComplete {
		return nil // its across facts are absent: no call of it is resolved (the record says why)
	}
	from, ok := w.byUnitKey[layerKey{c.Unit, c.Key}]
	if !ok {
		return corrupt("callable %x of unit %d has no call-layer node", c.Key[:4], c.Unit)
	}
	fv, rs := &x.FuncValues, &x.Resolve
	if len(fv.Call) != len(fv.Made) || len(rs.Kinds) != len(rs.Call) || len(rs.Reason) != len(rs.Call) {
		return corrupt("across resolve columns differ")
	}
	only := map[model.OpIx]bool{} // the calls whose value is only values made in the function
	for r, call := range rs.Call {
		only[call] = rs.Kinds[r] == model.ResolveLocal && rs.Reason[r] == model.ReasonInvalid
	}
	made := map[model.OpIx]int{}
	for _, call := range fv.Call {
		made[call]++
	}
	type rowKey struct {
		to  uint32
		aux uint32
	}
	rows := map[rowKey]layerCall{}
	var order []rowKey
	for r, call := range fv.Call {
		aux, ok := mode[linkSite{key: c.Key, op: uint32(call)}]
		if !ok {
			return corrupt("indirect call op %d of %x has no fallback row", call, c.Key[:4])
		}
		ends := creation[linkSite{key: c.Key, op: uint32(fv.Made[r])}]
		if len(ends) == 0 {
			return corrupt("value made by op %d of %s (%x) has no creation row", fv.Made[r], c.Name, c.Key[:4])
		}
		for _, e := range ends {
			to, found, err := w.linkEndNode(e)
			if err != nil {
				return err
			}
			if !found {
				continue // a declaration without a body: no node, as link's portions leave it
			}
			compl := model.CompletenessOpen
			switch {
			case !e.ok || !only[call] || len(ends) > 1:
			case made[call] == 1:
				compl = model.CompletenessExact
			default:
				compl = model.CompletenessClosedSet
			}
			k := rowKey{to: to, aux: aux}
			row, seen := rows[k]
			if !seen {
				order = append(order, k)
				row = layerCall{node: to, kind: model.EdgeKFuncValue, aux: aux, compl: compl}
			}
			row.sites++
			if compl == model.CompletenessOpen || row.compl == model.CompletenessExact && compl == model.CompletenessClosedSet {
				row.compl = compl
			}
			rows[k] = row
		}
	}
	for _, k := range order {
		row := rows[k]
		for len(w.fwd) <= int(max(from, row.node)) {
			w.fwd = append(w.fwd, nil)
		}
		w.fwd[from] = append(w.fwd[from], row)
		if w.unit[row.node] != model.NoIndex {
			for len(w.rev) <= int(row.node) {
				w.rev = append(w.rev, nil)
			}
			w.rev[row.node] = append(w.rev[row.node], layerCall{node: from, kind: row.kind, aux: row.aux, sites: row.sites, compl: row.compl})
		}
	}
	return nil
}

// linkEndNode is the call-layer node of link row end e: a repository callable by its unit and key (found false for
// a declaration without a body, which has no node), or an external declaration or dispatch node.
func (w *layerBuild) linkEndNode(e linkEnd) (node uint32, found bool, err error) {
	t, r := e.t, e.ref
	u := &t.Units
	if int(r.Unit) >= len(u.Kind) || int(r.Key) >= len(t.Keys) {
		return 0, false, corrupt("a link ref names unit row %d or key row %d past its tables", r.Unit, r.Key)
	}
	at := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return t.Strings.At(x)
	}
	key := t.Keys[r.Key]
	kind := u.Kind[r.Unit]
	if kind == model.LinkUnitRepo {
		gu, ok := w.g.UnitOfDir(at(u.Path[r.Unit]), at(u.Config[r.Unit]), at(u.Variant[r.Unit]), at(u.Dir[r.Unit]))
		if !ok {
			return 0, false, corrupt("a creation row names an unpublished unit")
		}
		if w.g.LinkAbsent(gu) != model.ReasonInvalid {
			kind = model.LinkUnitFailed // its link failed: the declaration is an external node of the failed unit
		} else {
			n, ok := w.byUnitKey[layerKey{gu, key}]
			return n, ok, nil
		}
	}
	names, ok := w.linkNames[t]
	if !ok {
		names = map[[2]uint32][2]string{}
		for i := range t.Names.Key {
			names[[2]uint32{t.Names.Unit[i], t.Names.Key[i]}] = [2]string{at(t.Names.Recv[i]), at(t.Names.Name[i])}
		}
		w.linkNames[t] = names
	}
	nm := names[[2]uint32{r.Unit, r.Key}]
	recv, name := nm[0], nm[1]
	pkg := at(u.Path[r.Unit])
	node, err = w.external(kind, pkg, recv, name, key)
	return node, true, err
}
