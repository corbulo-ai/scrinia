package link

import (
	"context"
	"errors"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// callsMarks are a calls unit's failed-source markers: the callables whose caller
// set a failed unit could add to, opened InternalFailure: every callable (all), or those keys. Their rows are missing
// from those caller sets, which are therefore never closed. absent and absentKeys are the same for library code a call
// the generation does not hold may come from (unseenLibraryCallers), LibraryBodyNotImported. A body that failed to
// translate alone (store.FailedRows) opens no caller set: its unknown calls are one fact undecided at its site, the
// absence the failure table places at its file, which every answer over calls carries (§8.7 absent).
type callsMarks struct {
	all        bool
	keys       map[model.KeyHash]bool
	absent     model.Reason
	absentKeys map[model.KeyHash]model.Reason
}

// key is what the calls unit's key holds of its markers.
func (m *callsMarks) key() [][]byte {
	out := [][]byte{{boolByte(m.all), byte(m.absent)}}
	ks := make([]model.KeyHash, 0, len(m.keys))
	for k := range m.keys {
		ks = append(ks, k)
	}
	sortKeys(ks)
	for _, k := range ks {
		out = append(out, k[:])
	}
	ks = ks[:0]
	for k := range m.absentKeys {
		ks = append(ks, k)
	}
	sortKeys(ks)
	for _, k := range ks {
		out = append(out, append(k[:], byte(m.absentKeys[k])))
	}
	return out
}

// openCallable opens, with reason why, every callable of units us and the candidates of every interface those units
// declare: what code written in a body that imports exactly us could call.
func openCallable(ns *Nodes, ux *unitIndex, nl *nodeLookup, marks []*callsMarks, us []int, why model.Reason) error {
	for _, u := range us {
		if marks[u].absent == model.ReasonInvalid {
			marks[u].absent = why
		}
		a := ns.Unit[u]
		if a == (store.Addr{}) {
			continue // no node portion: the unit declares no interface (or its nodes failed: opened below)
		}
		p, err := nl.portion(a)
		if err != nil {
			return err
		}
		for k := range p.Nodes.Key {
			for _, c := range portionNode(p, k).cands {
				if q, ok := ux.row(c.id); ok {
					if _, has := marks[q].absentKeys[c.key]; !has {
						marks[q].absentKeys[c.key] = why
					}
				}
			}
		}
	}
	return nil
}

// callsMarkersOf computes every calls unit's markers from the failed units of the link stage:
//   - a unit whose link failed may call any callable of the packages its scan touches, and the candidates of the
//     interfaces it dispatches on (every method, when it calls through an interface type literal); one whose scan
//     failed too may call anything. The candidates of the signatures it calls through are taken as values, so their
//     caller sets are open already (OpenDispatch);
//   - a failed nodes unit, node range or node-request range leaves its interfaces' nodes without candidates: every
//     method declaration in their methods' postings may be one;
//   - a failed method-posting range leaves the nodes joining it without candidates: every method declaration of its
//     rows may be one.
func callsMarkersOf(ctx context.Context, in Input, scans, links []run.Result, m *Merged, ns *Nodes, mods *modules,
	ux *unitIndex) ([]*callsMarks, error) {
	n := len(in.Units)
	marks := make([]*callsMarks, n)
	for i := range marks {
		marks[i] = &callsMarks{keys: map[model.KeyHash]bool{}, absentKeys: map[model.KeyHash]model.Reason{}}
	}
	byPath := mods.units
	openKey := func(id unitID, key model.KeyHash) {
		if p, ok := ux.row(id); ok {
			marks[p].keys[key] = true
		}
	}
	pr := newPartReader(ctx, in.Reader, m)
	nl := newNodeLookup(ctx, in.Reader, ns, mods)
	release := func() error { return errors.Join(pr.close(), nl.close()) }
	fail := func(err error) ([]*callsMarks, error) { return nil, errors.Join(err, release()) }
	// decls opens every method declaration of the postings of (match key, signature key) k.
	decls := func(k methodSig) error {
		run, err := pr.methodRun(k.match, k.sig)
		if err != nil {
			return err
		}
		for _, r := range run.refs() {
			if r.p.Unit[r.i] != model.NoIndex {
				openKey(methodUnit(r.p, r.p.Unit[r.i]), r.p.Decl[r.i])
			}
		}
		return nil
	}
	// requests opens the declarations of the interface requests of rows [lo, hi) of r.
	requests := func(r *model.NodeRequests, lo, hi int) error {
		for q := lo; q < hi; q++ {
			if r.Kind[q] != model.RequestInterface {
				continue
			}
			ks := requestKeys(r, q)
			for _, k := range ks {
				if err := decls(k); err != nil {
					return err
				}
			}
		}
		return nil
	}
	// nodesOf opens the candidates of every node of interface (pkg, typ) in the node portion at a.
	nodesOf := func(a store.Addr, pkg, typ string) error {
		p, err := nl.portion(a)
		if err != nil {
			return err
		}
		for i := range p.Nodes.Key {
			if optAt(&p.Strings, p.Nodes.Pkg[i]) != pkg || optAt(&p.Strings, p.Nodes.Type[i]) != typ {
				continue
			}
			for _, c := range portionNode(p, i).cands {
				openKey(c.id, c.key)
			}
		}
		return nil
	}
	for i := 0; i < n; i++ {
		if links[i].State != run.StateFailed {
			continue
		}
		if scans[i].State == run.StateFailed {
			for _, mk := range marks {
				mk.all = true
			}
			continue
		}
		touches, err := scanTouches(ctx, in.Reader, scans, byPath, i, in.Catalog)
		if err != nil {
			return fail(err)
		}
		var ifaces [][2]string
		err = withScan(ctx, in.Reader, scans[i].Output, func(sc *model.LinkScan) error {
			str := func(x model.StrIx) string { return sc.Strings.At(x) }
			for k := range sc.Refs.Iface {
				ifaces = append(ifaces, [2]string{str(sc.Refs.IfacePkg[k]), str(sc.Refs.Iface[k])})
			}
			return nil
		})
		if err != nil {
			return fail(err)
		}
		for _, p := range touches {
			for _, u := range byPath[p] {
				marks[u].all = true
			}
		}
		for _, pt := range ifaces {
			pkg, typ := pt[0], pt[1]
			if typ == "" { // an interface type literal: any concrete method may be called
				for _, mk := range marks {
					mk.all = true
				}
				continue
			}
			if us, repo := byPath[pkg]; repo {
				for _, u := range us {
					if a := ns.Unit[u]; a != (store.Addr{}) {
						if err := nodesOf(a, pkg, typ); err != nil {
							return fail(err)
						}
					}
				}
				continue
			}
			if ri := m.part(structRequests, ifaceRequestKey(pkg, typ)); ri >= 0 && ns.Range[ri] != (store.Addr{}) {
				if err := nodesOf(ns.Range[ri], pkg, typ); err != nil {
					return fail(err)
				}
			}
		}
	}
	for u, r := range ns.UnitAbsent {
		if r == model.ReasonInvalid {
			continue
		}
		var ds []declared
		err := withScan(ctx, in.Reader, scans[u].Output, func(sc *model.LinkScan) error {
			ds = scanIfaces(sc, false)
			return nil
		})
		if err != nil {
			return fail(err)
		}
		for _, d := range ds {
			for _, me := range d.methods {
				if err := decls(methodSig{me.match, me.sig}); err != nil {
					return fail(err)
				}
			}
		}
	}
	for ri, r := range ns.RangeAbsent {
		if r == model.ReasonInvalid || m.Absent[structRequests][ri] != model.ReasonInvalid {
			continue // a failed request range is below
		}
		v, err := openPortions(ctx, in.Reader, m.Parts[structRequests][ri])
		if err != nil {
			return fail(err)
		}
		if err := errors.Join(requests(v.reqs, 0, len(v.reqs.Key)), v.close()); err != nil {
			return fail(err)
		}
	}
	if err := failedRanges(ctx, in.Reader, links, m, requests, openKey); err != nil {
		return fail(err)
	}
	if err := unseenLibraryCallers(ctx, in, scans, ns, ux, nl, marks); err != nil {
		return fail(err)
	}
	return marks, release()
}

// failedRanges opens, for every failed node-request or method-posting merge range, the declarations its rows could
// have given candidates: read from every link unit's own portion rows in the range.
func failedRanges(ctx context.Context, rd store.Reader, links []run.Result, m *Merged,
	requests func(*model.NodeRequests, int, int) error, openKey func(unitID, model.KeyHash)) error {
	failed := false
	for _, s := range []structure{structRequests, structMethods} {
		for _, r := range m.Absent[s] {
			failed = failed || r != model.ReasonInvalid
		}
	}
	if !failed {
		return nil
	}
	views, release, err := linkPortions(ctx, rd, links)
	if err != nil {
		return err
	}
	for _, s := range []structure{structRequests, structMethods} {
		for ri, r := range m.Absent[s] {
			if r == model.ReasonInvalid {
				continue
			}
			for _, v := range views {
				if v == nil {
					continue
				}
				lo, hi := m.Ranges[s][ri].Rows(portionKeys(v, s))
				if s == structRequests {
					if err := requests(v.reqs, lo, hi); err != nil {
						return errors.Join(err, release())
					}
					continue
				}
				p := v.methods
				for i := lo; i < hi; i++ {
					if p.Unit[i] != model.NoIndex {
						openKey(methodUnit(p, p.Unit[i]), p.Decl[i])
					}
				}
			}
		}
	}
	return release()
}
