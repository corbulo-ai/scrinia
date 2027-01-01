package link

import (
	"context"
	"errors"
	"fmt"
	"github.com/corbulo-ai/scrinia/internal/catalog"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// NodeUnit is one unit of NodesStep: a declaring unit's nodes (unit ≥ 0) or a node range (request range part
// index).
type NodeUnit struct {
	unit  int
	rng   int
	iface []declared
	empty []declared
}

// Unit is the declaring unit whose nodes the unit builds (an index of Input.Units); -1 for a node range.
func (n NodeUnit) Unit() int { return n.unit }

// NodesStep plans the nodes units from the scans, the link units' results and the merged structures: a nodes unit
// per build unit declaring a repository interface (its node portion: every method's node with its implementers), and a node range unit per range part of the merged node requests (the
// library-interface, structural and fallback nodes requested in it). A failed request range has no unit: its
// nodes read Absent.
func NodesStep(ctx context.Context, in Input, scans, links []run.Result, m *Merged) (run.Step, []NodeUnit, error) {
	stamp, err := stamp()
	if err != nil {
		return run.Step{}, nil, err
	}
	mods, err := newModules(in.Units, in.FileModules)
	if err != nil {
		return run.Step{}, nil, err
	}
	fm, err := markersOf(ctx, in.Reader, in.Units, mods, scans, links, in.Catalog)
	if err != nil {
		return run.Step{}, nil, err
	}
	pr := newPartReader(ctx, in.Reader, m)
	st := run.Step{Stage: model.StageLink, Phase: "nodes", Memory: capacity.ResolveMemory}
	var plan []NodeUnit
	// A node is counted once by its identity: an interface two build units of one path declare is counted by the
	// first of them in canonical order.
	countedKeys := map[model.KeyHash]bool{}
	fail := func(err error) (run.Step, []NodeUnit, error) { return run.Step{}, nil, errors.Join(err, pr.close()) }
	ids, views, byPath := make([]unitID, len(in.Units)), make([][]unitID, len(in.Units)), map[string][]int{}
	var libraryIDs []unitID // the library slice's units, in canonical order
	for i := range in.Units {
		ids[i], views[i] = unitIDOf(&in.Units[i]), unitView(&in.Units[i])
		byPath[ids[i].path] = append(byPath[ids[i].path], i)
		if mods.library(ids[i]) {
			libraryIDs = append(libraryIDs, ids[i])
		}
	}
	sealHidden, err := sealHiddenOf(pr)
	if err != nil {
		return fail(err)
	}
	for i := range in.Units {
		if scans[i].State == run.StateFailed {
			continue
		}
		var ds, empty []declared
		var methods model.KeyHash
		err := withScan(ctx, in.Reader, scans[i].Output, func(sc *model.LinkScan) error {
			ds, empty, methods = scanIfaces(sc, false), scanEmpty(sc), sc.Head.Methods
			return nil
		})
		if err != nil {
			return fail(err)
		}
		if len(ds) == 0 && len(empty) == 0 {
			continue
		}
		u := &in.Units[i]
		path := ids[i].path
		marks := fm.byPath[path]
		parts := append([][]byte{[]byte("link nodes"), []byte(u.Name), methods[:]}, stamp...)
		for _, mk := range marks {
			parts = append(parts, []byte("failed "+mk))
		}
		hidden := sealHidden(path) // code of path the index does not see may declare a sealed interface's implementer
		parts = append(parts, []byte{byte(hidden)})
		// A sealed interface has a node per view of its package (sealedGroups); an open one has one node.
		groups := sealedGroups(i, ids, views, byPath)
		for _, g := range groups {
			for _, v := range append([][]unitID{g.view, g.full}, g.others...) {
				parts = append(parts, []byte("view "+viewText(v)))
			}
		}
		counted := map[model.KeyHash]bool{}
		library := isLibrary(u) // its interfaces' nodes list their own library declarations (addLibraryDecls)
		for _, d := range ds {
			for _, me := range d.methods {
				if library {
					c := libraryDecl(in.Catalog, d.pkg, d.typ, me.name)
					parts = append(parts, []byte("library decl "+c.id.path+"\x00"+c.recv+"\x00"+c.name))
				}
				for _, k := range append((methodSig{me.match, me.sig}).keys(), memberValueKey(d.pkg, d.typ, me.name)) {
					dg, err := pr.methodDigest(k)
					if err != nil {
						return fail(err)
					}
					parts = append(parts, dg)
				}
				for _, g := range d.groups(groups) {
					k := ifaceNodeKey(d.pkg, d.typ, me.match, g.view)
					cg, err := pr.calledDigest(k)
					if err != nil {
						return fail(err)
					}
					parts = append(parts, cg)
					if !countedKeys[k] {
						countedKeys[k], counted[k] = true, true
						parts = append(parts, []byte("counts"), k[:])
					}
				}
			}
		}
		key := run.KeyOf(parts...)
		nu := NodeUnit{unit: i, rng: -1, iface: ds, empty: empty}
		self := ids[i]
		plan = append(plan, nu)
		st.Units = append(st.Units, run.Spec{
			ID:      run.UnitID{Step: model.StageLink, Kind: run.UnitBuildUnit, Name: "nodes " + u.Name},
			Cost:    unitCost(u) / 8,
			Library: isLibrary(u),
			Key:     func([]run.Result) (run.Key, error) { return key, nil },
			Work: func(ctx context.Context, _ run.Unit, _ []run.Result) ([]byte, error) {
				pr := newPartReader(ctx, in.Reader, m)
				var nodes []builtNode
				var contracts []contract
				var work int64
				for _, d := range nu.iface {
					compl, reason := model.CompletenessOpen, model.ReasonOutsideCode
					switch {
					case d.closed && len(marks) > 0:
						reason = model.ReasonInternalFailure
					case d.closed && hidden != model.ReasonInvalid:
						reason = hidden
					case d.closed:
						compl, reason = model.CompletenessClosedSet, model.ReasonInvalid
					}
					for gi, g := range d.groups(groups) {
						ns, impls, why, err := pr.interfaceNodes(d, g.view, compl, reason, &work)
						if err != nil {
							return nil, errors.Join(err, pr.close())
						}
						if d.closed {
							sealCands(ns, g.full, g.others, &work)
						}
						if library {
							addLibraryDecls(ns, d, in.Catalog)
						}
						nodes = append(nodes, ns...)
						if why == model.ReasonInvalid && !d.sealed {
							// its methods are sealed, not its implementers: outside code implements it by embedding
							why = model.ReasonOutsideCode
						}
						if gi == 0 && d.structural { // the implementers are the postings' types, whatever the view
							contracts = append(contracts, contract{id: self, decl: d.decl, reason: why, impls: impls})
						}
					}
				}
				for _, d := range nu.empty {
					contracts = append(contracts, contract{id: self, decl: d.decl, reason: model.ReasonByShape})
				}
				return putNodes(ctx, in.Reader, in.Catalog, mods, nodes, contracts, func(k model.KeyHash) bool { return counted[k] }, pr.close())
			},
			// No Holds: its node portion is the generation's (Manifest.Units.Nodes), kept while the generation is.
			Reuse: nodesPresent(in.Reader, in.Catalog),
		})
	}
	for ri := range m.Ranges[structRequests] {
		if m.Absent[structRequests][ri] != model.ReasonInvalid {
			continue
		}
		ri := ri
		addr := m.Parts[structRequests][ri]
		v, err := openPortions(ctx, in.Reader, addr)
		if err != nil {
			return fail(err)
		}
		parts := append([][]byte{[]byte("link node range"), addr[:]}, stamp...)
		hiddenOf := map[string]model.Reason{} // per sealing package of a closed structural node: sealHidden
		hierKeyed := false
		r := v.reqs
		var reads int64 // the value-posting keys the range's fallback nodes read: their rows of the portion's Reads
		for q := range r.Key {
			for _, ms := range requestKeys(r, q) {
				for _, k := range ms.keys() {
					dg, err := pr.methodDigest(k)
					if err != nil {
						return fail(errors.Join(err, v.close()))
					}
					parts = append(parts, dg)
				}
			}
			switch r.Kind[q] {
			case model.RequestInterface:
				for x := r.Methods[q].Off; x < r.Methods[q].Off+r.Methods[q].N; x++ {
					mg, err := pr.methodDigest(memberValueKey(optAt(&r.Strings, r.Pkg[q]), optAt(&r.Strings, r.Type[q]), r.Strings.At(r.MName[x])))
					if err != nil {
						return fail(errors.Join(err, v.close()))
					}
					parts = append(parts, mg)
					cg, err := pr.calledDigest(ifaceNodeKey(optAt(&r.Strings, r.Pkg[q]), optAt(&r.Strings, r.Type[q]), r.Strings.At(r.MMatch[x]), nil))
					if err != nil {
						return fail(errors.Join(err, v.close()))
					}
					parts = append(parts, cg)
				}
			case model.RequestStructural:
				cg, err := pr.calledDigest(r.Key[q])
				if err != nil {
					return fail(errors.Join(err, v.close()))
				}
				parts = append(parts, cg)
				// A closed structural node opens only on a failure of a unit of its sealing package, or on code of it
				// the index does not see.
				if seal := optAt(&r.Strings, r.Seal[q]); r.Compl[q] != model.CompletenessOpen {
					for _, f := range fm.of[seal] {
						parts = append(parts, []byte("failed "+seal+" "+f))
					}
					if _, ok := hiddenOf[seal]; !ok {
						hiddenOf[seal] = sealHidden(seal)
						parts = append(parts, []byte("hidden "+seal), []byte{byte(hiddenOf[seal])})
					}
				}
			case model.RequestVirtual, model.RequestNominal, model.RequestNominalVirtual, model.RequestNominalSuper:
				// a virtual or nominal node reads the hierarchy postings generation-wide (its class's subtree, its
				// method's overrides; its instances' bases and slots) and which of their units are a library's
				if !hierKeyed {
					hierKeyed = true
					for hi, a := range m.Parts[structHierarchy] {
						parts = append(parts, []byte("hierarchy"), a[:], []byte{byte(m.Absent[structHierarchy][hi])})
					}
					for _, id := range libraryIDs {
						parts = append(parts, []byte("library "+id.path+"\x00"+id.config+"\x00"+id.variant+"\x00"+id.dir))
					}
				}
			case model.RequestFallback:
				// the node is its request's rule (basis, argument count, member name: the request part's rows, in
				// the key by its address): no posting row is read, so no value of the generation re-runs the unit
				reads += int64(len(fallbackPostings(r.Key[q], fallbackReq{basis: r.Basis[q], arity: r.Arity[q], name: optAt(&r.Strings, r.Name[q])})))
			case model.RequestInvalid, model.RequestCalled:
			}
		}
		rows := int64(len(r.Key))
		if err := v.close(); err != nil {
			return fail(err)
		}
		key := run.KeyOf(parts...)
		failedOf := fm.of
		plan = append(plan, NodeUnit{unit: -1, rng: ri})
		st.Units = append(st.Units, run.Spec{
			ID: run.UnitID{Step: model.StageLink, Kind: run.UnitPart, Name: "nodes " + rangeName(structRequests, m.Ranges[structRequests][ri])},
			// what the unit holds: the range's request rows read and encoded, and the keys its fallback nodes read,
			// built and encoded (fallbackReadBytes each, twice). MergeStep cut the range by both.
			Cost: 2*rowBytes[structRequests]*rows + 2*fallbackReadBytes*reads,
			Key:  func([]run.Result) (run.Key, error) { return key, nil },
			Work: func(ctx context.Context, _ run.Unit, _ []run.Result) ([]byte, error) {
				return nodeRange(ctx, in.Reader, in.Catalog, mods, m, addr, failedOf, hiddenOf)
			},
			// No Holds: its node range part is the generation's (Manifest.NodeRanges), kept while the generation is.
			Reuse: nodesPresent(in.Reader, in.Catalog),
		})
	}
	return st, plan, pr.close()
}

// nodeRange builds the nodes of the requests in the request part at addr. A closed structural node opens
// (InternalFailure) only when a unit of its sealing package failed in link (failedOf), or with the reason of its
// sealing package's code the index does not see (hiddenOf: sealHidden): only that package's types can declare a
// method matching it, so no other failure or hidden code can remove a candidate.
func nodeRange(ctx context.Context, rd store.Reader, cat *catalog.Catalog, mods *modules, m *Merged, addr store.Addr, failedOf map[string][]string,
	hiddenOf map[string]model.Reason) ([]byte, error) {
	v, err := openPortions(ctx, rd, addr)
	if err != nil {
		return nil, err
	}
	pr := newPartReader(ctx, rd, m)
	release := func() error { return errors.Join(v.close(), pr.close()) }
	r := v.reqs
	var nodes []builtNode
	var contracts []contract
	var work int64
	for q := range r.Key {
		ms := requestKeys(r, q)
		switch r.Kind[q] {
		case model.RequestInterface:
			sp := r.Methods[q]
			d := declared{pkg: optAt(&r.Strings, r.Pkg[q]), typ: optAt(&r.Strings, r.Type[q])}
			for x := sp.Off; x < sp.Off+sp.N; x++ {
				d.methods = append(d.methods, ifaceMethod{name: r.Strings.At(r.MName[x]), match: r.Strings.At(r.MMatch[x]), sig: r.MSig[x],
					tree: optAt(&r.Strings, r.MTree[x])})
			}
			ns, impls, why, err := pr.interfaceNodes(d, nil, model.CompletenessOpen, model.ReasonOutsideCode, &work)
			if err != nil {
				return nil, errors.Join(err, release())
			}
			nodes = append(nodes, ns...)
			if r.Structural[q] != 0 {
				contracts = append(contracts, contract{id: unitID{path: d.pkg, kind: model.LinkUnitLibrary}, decl: externalKey(d.pkg, "", d.typ),
					reason: why, impls: impls})
			}
		case model.RequestStructural:
			rn, err := pr.methodRun(ms[0].match, ms[0].sig)
			if err != nil {
				return nil, errors.Join(err, release())
			}
			n := nodeRef{kind: model.DispatchStructural, key: r.Key[q], name: optAt(&r.Strings, r.Name[q]), match: optAt(&r.Strings, r.Match[q]),
				sig: r.Sig[q], compl: r.Compl[q], reason: r.Reason[q]}
			if seal := optAt(&r.Strings, r.Seal[q]); n.compl != model.CompletenessOpen && len(failedOf[seal]) > 0 {
				n.compl, n.reason = model.CompletenessOpen, model.ReasonInternalFailure
			} else if n.compl != model.CompletenessOpen && hiddenOf[seal] != model.ReasonInvalid {
				n.compl, n.reason = model.CompletenessOpen, hiddenOf[seal]
			}
			b := structuralNode(n, rn, &work)
			if b.taken, err = pr.taken(r.Key[q]); err != nil {
				return nil, errors.Join(err, release())
			}
			nodes = append(nodes, b)
		case model.RequestFallback:
			// Open (OutsideCode): outside code makes values too. The node is the open marker: it stores the posting
			// keys its basis reads and no value
			n := builtNode{ref: nodeRef{kind: model.DispatchFallback, key: r.Key[q], sig: r.Key[q], compl: model.CompletenessOpen,
				reason: model.ReasonOutsideCode, basis: r.Basis[q], arity: r.Arity[q], name: optAt(&r.Strings, r.Name[q])}, called: true}
			n.reads = fallbackPostings(r.Key[q], fallbackReq{basis: r.Basis[q], arity: r.Arity[q], name: n.ref.name})
			work += int64(len(n.reads))
			nodes = append(nodes, n)
		case model.RequestVirtual:
			n := nodeRef{kind: model.DispatchVirtual, key: r.Key[q], pkg: optAt(&r.Strings, r.Pkg[q]), typ: optAt(&r.Strings, r.Type[q]),
				name: optAt(&r.Strings, r.Name[q]), match: optAt(&r.Strings, r.Match[q]), sig: r.Sig[q], compl: r.Compl[q], reason: r.Reason[q]}
			b, err := pr.virtualNode(n, r.Class[q], r.Target[q], mods, &work)
			if err != nil {
				return nil, errors.Join(err, release())
			}
			nodes = append(nodes, b)
		case model.RequestNominal, model.RequestNominalVirtual, model.RequestNominalSuper:
			b, err := pr.nominalRequest(r, q, mods.langs, &work)
			if err != nil {
				return nil, errors.Join(err, release())
			}
			nodes = append(nodes, b)
		case model.RequestCalled: // a statement about another node, not a node
		case model.RequestInvalid:
			return nil, errors.Join(fmt.Errorf("%w: node request %d has no kind", store.ErrCorrupt, q), release())
		}
	}
	return putNodes(ctx, rd, cat, mods, nodes, contracts, func(model.KeyHash) bool { return true }, release())
}

// putNodes encodes nodes as a node portion blob, puts it and returns the unit's output: the portion's address and the
// counters of the called nodes it counts (counted: a node two build units of one path build is counted by one), after
// the release error, if any.
func putNodes(ctx context.Context, rd store.Reader, cat *catalog.Catalog, mods *modules, nodes []builtNode, contracts []contract,
	counted func(model.KeyHash) bool, release error) ([]byte, error) {
	if release != nil {
		return nil, release
	}
	b := store.NewBuilder(store.KindPortion, store.NewStamps(0))
	if err := b.Add(store.SecNodePortion, 0, 0, encodeNodes(nodes, contracts, cat, mods)); err != nil {
		return nil, err
	}
	data, err := b.Bytes()
	if err != nil {
		return nil, err
	}
	a, _, err := putBlob(ctx, rd, data)
	if err != nil {
		return nil, err
	}
	counts := run.Counts{}
	for _, n := range nodes {
		switch {
		case !n.called || !counted(n.ref.key):
		case n.ref.kind == model.DispatchFallback:
			counts.Add(run.CountFallbackNodes, "", 1)
		default:
			counts.Add(run.CountDispatchNodes, "", 1)
			counts.Add(run.CountDispatchCandidates, "", int64(len(n.cands)))
			if n.ref.compl == model.CompletenessOpen {
				counts.Add(run.CountDispatchNodesOpen, n.ref.reason.String(), 1)
			}
		}
	}
	out := &store.NodesOutput{Portion: a}
	rows, err := store.CounterRowsOf(counts, model.NewInterner(&out.Strings))
	if err != nil {
		return nil, err
	}
	out.Counts = rows
	ob := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	if err := ob.Add(store.SecNodesOutput, 0, 0, out); err != nil {
		return nil, err
	}
	return ob.Bytes()
}

// readNodesOutput views a nodes unit's output.
func readNodesOutput(out []byte) (*store.NodesOutput, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecNodesOutput)
	if !ok {
		return nil, fmt.Errorf("%w: nodes output without its record", store.ErrCorrupt)
	}
	var r store.NodesOutput
	return &r, b.View(i, store.SecNodesOutput, &r)
}

// sealHiddenOf states, of a sealing package (a unit path: callsSealed, sealedView), the reason of the first unit of
// that path whose code the index does not see (a HierarchyHidden row: a declaration the parser skipped, which may be a
// method of the package's types), or the reason the rows of the zero key are absent: a sealed interface's or a
// closed structural node's candidates are the package's types' methods, so hidden code there may add one. Hidden code
// of another package declares no method of the package's types and leaves its nodes closed.
func sealHiddenOf(pr *partReader) (func(path string) model.Reason, error) {
	zero, absent, err := pr.hierarchyRows(model.KeyHash{})
	if err != nil {
		return nil, err
	}
	return func(path string) model.Reason {
		if absent != model.ReasonInvalid {
			return absent
		}
		return hiddenReason(zero, func(id unitID) bool { return id.path == path })
	}, nil
}
