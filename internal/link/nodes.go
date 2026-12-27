package link

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// implementer is a type present in every run of a join: its package, name and owner unit, whether only a pointer
// to it implements (some method only in its pointer method set), and its row in each run.
type implementer struct {
	pkg, typ string
	owner    unitID
	ptr      uint8
	rows     [][]int       // its rows in each run's refs (several: a method declared once per build condition, or posted generic too); none in a run it is absent from (a partial implementer's)
	decl     model.KeyHash // its declaration key (MethodPostings.TypeDecl)
	tkey     model.KeyHash // its type key
	open     uint8         // 1: a partial implementer (partials)
}

// contract is one contract satisfied by method set with its implementers, as a node portion stores it
// (model.Implementers).
type contract struct {
	id     unitID // its declaring unit
	decl   model.KeyHash
	reason model.Reason
	impls  []implementer
}

// implUnit is the unit declaring implementer im: the unit listing it when the type is its own (under one of its
// module paths, modules), else the library package declaring it (a library type the unit's code mentions).
func implUnit(im implementer, mods *modules) unitID {
	if im.pkg == im.owner.path || mods.declares(im.owner, im.pkg) {
		return im.owner
	}
	return unitID{path: im.pkg, kind: model.LinkUnitLibrary}
}

// postingType is the joined identity of row i of p.
func postingType(p *model.MethodPostings, i int) (pkg, typ string, owner unitID) {
	return p.Strings.At(p.Pkg[i]), p.Strings.At(p.Type[i]), methodUnit(p, p.Owner[i])
}

func typeCmp(ap, at string, ao unitID, bp, bt string, bo unitID) int {
	switch {
	case ap != bp:
		if ap < bp {
			return -1
		}
		return 1
	case at != bt:
		if at < bt {
			return -1
		}
		return 1
	case idLess(ao, bo):
		return -1
	case idLess(bo, ao):
		return 1
	}
	return 0
}

// nodeCand is one candidate of a node being built: the declaration's unit and key, a library declaration's
// receiver and name, and whether only a pointer to the implementer reaches it.
type nodeCand struct {
	id         unitID
	key        model.KeyHash
	recv, name string
	ptr        uint8
	impl       model.KeyHash // the implementer's type key
}

// candSet collects candidates once each by (unit, key, implementer), keeping the smallest pointer flag (by value when
// the implementer reaches the declaration by value): a method two types share by embedding is a candidate per type.
type candSet struct {
	out []nodeCand
	at  map[[3]any]int
}

func (s *candSet) add(c nodeCand) {
	if s.at == nil {
		s.at = map[[3]any]int{}
	}
	k := [3]any{c.id, c.key, c.impl}
	if i, ok := s.at[k]; ok {
		s.out[i].ptr = min(s.out[i].ptr, c.ptr)
		return
	}
	s.at[k] = len(s.out)
	s.out = append(s.out, c)
}

// postingCand is the candidate row i of p reaches, and whether it resolved.
func postingCand(p *model.MethodPostings, i int, ptr uint8) (nodeCand, bool) {
	if p.Unit[i] == model.NoIndex {
		return nodeCand{}, false
	}
	return nodeCand{id: methodUnit(p, p.Unit[i]), key: p.Decl[i], recv: optAt(&p.Strings, p.Recv[i]), name: optAt(&p.Strings, p.Name[i]), ptr: ptr,
		impl: p.TypeKey[i]}, true
}

// ifaceNodes are the nodes of an interface's methods (sorted by method key, runs in that order), keyed with view
// (ifaceNodeKey): each method's
// candidates are its implementers' rows of that method, in implementer order. compl and reason are the set's
// completeness when every run is known; a run whose part is absent opens every node (InternalFailure) and gives
// none of them candidates (the intersection is unknown). called says, per method, whether some unit calls through
// its node, and taken whether some unit takes its method as a value.
func ifaceNodes(pkg, typ string, view []unitID, ms []ifaceMethod, runs []postingRun, compl model.Completeness, reason model.Reason, called, taken []bool,
	work *int64) ([]builtNode, error) {
	nodes, _, _, err := ifaceSet(pkg, typ, view, ms, runs, compl, reason, called, taken, work)
	return nodes, err
}

// ifaceSet is ifaceNodes with the interface's implementers (the join's types) and the set's completeness as the
// nodes state it. An interface with no method (a requested one whose members are all properties, as scanEmpty's
// are) has no node and lists no implementer: every type satisfies it by its method set (ReasonByShape).
func ifaceSet(pkg, typ string, view []unitID, ms []ifaceMethod, runs []postingRun, compl model.Completeness, reason model.Reason, called, taken []bool,
	work *int64) ([]builtNode, []implementer, model.Reason, error) {
	if len(ms) == 0 {
		// no method is held (a library interface whose members are function-typed properties): no node is built; a
		// call through one of its members keeps the completeness its own node reference states
		return nil, nil, reason, nil
	}
	for _, r := range runs {
		if r.absent != model.ReasonInvalid {
			compl, reason = model.CompletenessOpen, model.ReasonInternalFailure
			runs = nil
			break
		}
	}
	var impls, part []implementer
	if runs != nil {
		var unproved bool
		var err error
		if impls, unproved, err = instantiable(runs, join(runs, work), ms); err != nil {
			return nil, nil, 0, fmt.Errorf("interface %s.%s: %w", pkg, typ, err)
		}
		if unproved && compl != model.CompletenessOpen {
			// some instance's type argument has a constraint: whether the argument satisfies it is not decided
			compl, reason = model.CompletenessOpen, model.ReasonNotBuilt
		}
		first := runs[0].refs()
		for k := range impls {
			r := first[impls[k].rows[0][0]]
			impls[k].decl, impls[k].tkey = r.p.TypeDecl[r.i], r.p.TypeKey[r.i]
		}
		part = partials(runs, impls, work)
	}
	out := make([]builtNode, len(ms))
	for j, m := range ms {
		n := builtNode{ref: nodeRef{kind: model.DispatchInterface, key: ifaceNodeKey(pkg, typ, m.match, view), pkg: pkg, typ: typ, name: m.name,
			match: m.match, sig: m.sig, compl: compl, reason: reason}, called: called[j], taken: taken[j]}
		var cs candSet
		var refs []postingRef // none when a run is absent: no implementer is joined
		if runs != nil {
			refs = runs[j].refs()
		}
		for _, im := range impls {
			for _, x := range im.rows[j] {
				if c, ok := postingCand(refs[x].p, refs[x].i, im.ptr); ok {
					cs.add(c)
				}
			}
		}
		for _, im := range part {
			*work++
			if len(im.rows[j]) == 0 {
				// the type may implement the interface by a method its embedded unknown type has: which callable a
				// call through this node reaches on it is not stated
				if n.ref.compl != model.CompletenessOpen {
					n.ref.compl, n.ref.reason = model.CompletenessOpen, model.ReasonMissingType
				}
				continue
			}
			for _, x := range im.rows[j] {
				if c, ok := postingCand(refs[x].p, refs[x].i, im.ptr); ok {
					cs.add(c)
				}
			}
		}
		n.cands = cs.out
		out[j] = n
	}
	if len(part) > 0 && compl != model.CompletenessOpen {
		compl, reason = model.CompletenessOpen, model.ReasonMissingType
	}
	if compl != model.CompletenessOpen {
		reason = model.ReasonInvalid
	}
	return out, append(impls, part...), reason, nil
}

// structuralNode is a structural node: every repository method with the node's match key and signature (one
// posting run), by declaration in canonical order.
func structuralNode(n nodeRef, run postingRun, work *int64) builtNode {
	if run.absent != model.ReasonInvalid {
		n.compl, n.reason = model.CompletenessOpen, model.ReasonInternalFailure
		return builtNode{ref: n}
	}
	var cs candSet
	for _, r := range run.refs() {
		*work++
		c, ok := postingCand(r.p, r.i, r.p.Ptr[r.i])
		if ok && c.id.kind == model.LinkUnitRepo {
			cs.add(c)
			if run.generic(r) && n.compl != model.CompletenessOpen {
				// a generic type's method, by its match key alone: the node states no signature tree, so whether
				// some instance has the node's signature is not decided (ifaceSet decides it for an interface)
				n.compl, n.reason = model.CompletenessOpen, model.ReasonNotBuilt
			}
		}
	}
	sort.SliceStable(cs.out, func(i, j int) bool {
		a, b := cs.out[i], cs.out[j]
		if idLess(a.id, b.id) || idLess(b.id, a.id) {
			return idLess(a.id, b.id)
		}
		return bytes.Compare(a.key[:], b.key[:]) < 0
	})
	return builtNode{ref: n, cands: cs.out, called: true}
}

// builtNode is a node with its candidates, before encoding, whether some unit calls through it and whether some unit
// takes its method as a value. A fallback node has no candidate: reads are the posting keys its rule reads.
type builtNode struct {
	ref    nodeRef
	cands  []nodeCand
	reads  []fallbackPosting
	called bool
	taken  bool
}

// encodeNodes encodes nodes, sorted by key, as a node portion: per node its identity, completeness, whether it is
// called, candidates once and the canonical digest of its candidate set (a fallback node's: of the keys it reads);
// per repository unit with candidates its candidate sub-portion; and per fallback node the posting keys it reads.
func encodeNodes(nodes []builtNode, contracts []contract, cat *catalog.Catalog, mods *modules) *model.NodePortion {
	sort.Slice(nodes, func(i, j int) bool { return bytes.Compare(nodes[i].ref.key[:], nodes[j].ref.key[:]) < 0 })
	p := &model.NodePortion{}
	in := model.NewInterner(&p.Strings)
	ut := newUnitTable(&p.Units, in)
	nd, cd := &p.Nodes, &p.Candidates
	var all []nodeCand
	for _, b := range nodes {
		all = append(all, b.cands...)
	}
	rules := candRules(cat, p, all) // per candidate, in order: its rule state and the digest of its lookup
	at := 0
	for _, b := range nodes {
		n := b.ref
		first := uint32(len(cd.Key))
		var dig [][]byte
		for _, c := range b.cands {
			cd.Unit, cd.Key, cd.Ptr, cd.Recv = append(cd.Unit, ut.row(c.id)), append(cd.Key, c.key), append(cd.Ptr, c.ptr), append(cd.Recv, c.impl)
			p.CandRecv, p.CandName = append(p.CandRecv, optStr(in, c.recv)), append(p.CandName, optStr(in, c.name))
			dig = append(dig, []byte(c.id.path+"\x00"+c.id.config+"\x00"+c.id.variant+"\x00"+c.id.dir), c.key[:], []byte{c.ptr}, c.impl[:], rules[at])
			at++
		}
		nd.Kind, nd.Key, nd.Pkg, nd.Type = append(nd.Kind, n.kind), append(nd.Key, n.key), append(nd.Pkg, optStr(in, n.pkg)), append(nd.Type, optStr(in, n.typ))
		nd.Name, nd.Match, nd.Sig = append(nd.Name, optStr(in, n.name)), append(nd.Match, optStr(in, n.match)), append(nd.Sig, n.sig)
		nd.Cand = append(nd.Cand, model.Span{Off: first, N: uint32(len(cd.Key)) - first})
		nd.Compl, nd.Reason = append(nd.Compl, n.compl), append(nd.Reason, n.reason)
		nd.Basis, nd.Arity = append(nd.Basis, n.basis), append(nd.Arity, n.arity)
		row := uint32(len(nd.Key) - 1)
		for _, r := range b.reads {
			var m uint8
			if r.methods {
				m = 1
			}
			p.Reads.Node, p.Reads.Key, p.Reads.Methods = append(p.Reads.Node, row), append(p.Reads.Key, r.key), append(p.Reads.Methods, m)
			dig = append(dig, []byte("reads"), r.key[:], []byte{m})
		}
		nd.Digest = append(nd.Digest, digest(append(dig, []byte{byte(n.compl), byte(n.reason)})...))
		p.Called = append(p.Called, nodeCall(b.called, b.taken))
	}
	type sub struct {
		id   unitID
		key  model.KeyHash
		node uint32
	}
	var subs []sub
	for ni, b := range nodes {
		for _, c := range b.cands {
			if c.id.kind == model.LinkUnitRepo {
				subs = append(subs, sub{id: c.id, key: c.key, node: uint32(ni)})
			}
		}
	}
	// By unit (canonical order), key, then node: the order a stable sort by unit and key gives, since the rows are
	// listed by node. The units are ranked once, so the millions of rows of a large repository's node range compare
	// by an integer rather than by four strings (a stable merge sort over 7.5 M rows ran for two minutes).
	rank := idRanks(len(subs), func(i int) unitID { return subs[i].id })
	slices.SortFunc(subs, func(a, b sub) int {
		if c := cmp.Compare(rank[a.id], rank[b.id]); c != 0 {
			return c
		}
		if c := bytes.Compare(a.key[:], b.key[:]); c != 0 {
			return c
		}
		return cmp.Compare(a.node, b.node)
	})
	for i, x := range subs {
		if i == 0 || x.id != subs[i-1].id {
			p.SubUnit, p.SubSpan = append(p.SubUnit, ut.row(x.id)), append(p.SubSpan, model.Span{Off: uint32(len(p.SubKey))})
		}
		p.SubKey, p.SubNode = append(p.SubKey, x.key), append(p.SubNode, x.node)
		p.SubSpan[len(p.SubSpan)-1].N++
	}
	sort.SliceStable(contracts, func(i, j int) bool {
		a, b := contracts[i], contracts[j]
		if idLess(a.id, b.id) || idLess(b.id, a.id) {
			return idLess(a.id, b.id)
		}
		return bytes.Compare(a.decl[:], b.decl[:]) < 0
	})
	im := &p.Implementers
	for _, c := range contracts {
		first := uint32(len(im.ImplDecl))
		for _, x := range c.impls {
			im.ImplUnit, im.ImplDecl = append(im.ImplUnit, ut.row(implUnit(x, mods))), append(im.ImplDecl, x.decl)
			im.ImplType, im.ImplPtr, im.ImplOpen = append(im.ImplType, x.tkey), append(im.ImplPtr, x.ptr), append(im.ImplOpen, x.open)
		}
		im.Unit, im.Decl, im.Reason = append(im.Unit, ut.row(c.id)), append(im.Decl, c.decl), append(im.Reason, c.reason)
		im.Impl = append(im.Impl, model.Span{Off: first, N: uint32(len(im.ImplDecl)) - first})
	}
	return p
}

// findNode returns the row of node key in node portion p.
func findNode(p *model.NodePortion, key model.KeyHash) (int, bool) {
	k := p.Nodes.Key
	i := sort.Search(len(k), func(i int) bool { return bytes.Compare(k[i][:], key[:]) >= 0 })
	return i, i < len(k) && k[i] == key
}

// nodeCall is a node's Called value.
func nodeCall(called, taken bool) model.NodeCall {
	switch {
	case taken:
		return model.NodeTaken
	case called:
		return model.NodeCalled
	}
	return model.NodeNotCalled
}

// portionRef reads node row i of p without its candidates, whether it is called and whether its method is taken as
// a value.
func portionRef(p *model.NodePortion, i int) (ref nodeRef, called, taken bool) {
	nd := &p.Nodes
	return nodeRef{kind: nd.Kind[i], key: nd.Key[i], pkg: optAt(&p.Strings, nd.Pkg[i]), typ: optAt(&p.Strings, nd.Type[i]),
			name: optAt(&p.Strings, nd.Name[i]), match: optAt(&p.Strings, nd.Match[i]), sig: nd.Sig[i], compl: nd.Compl[i], reason: nd.Reason[i]},
		p.Called[i] != model.NodeNotCalled, p.Called[i] == model.NodeTaken
}

// portionNode reads node row i of p with its candidates.
func portionNode(p *model.NodePortion, i int) builtNode {
	ref, called, taken := portionRef(p, i)
	n := builtNode{ref: ref, called: called, taken: taken}
	nd := &p.Nodes
	sp := nd.Cand[i]
	for c := sp.Off; c < sp.Off+sp.N; c++ {
		cd := &p.Candidates
		n.cands = append(n.cands, nodeCand{id: unitAt(&p.Units, &p.Strings, cd.Unit[c]), key: cd.Key[c], impl: cd.Recv[c], recv: optAt(&p.Strings, p.CandRecv[c]),
			name: optAt(&p.Strings, p.CandName[c]), ptr: cd.Ptr[c]})
	}
	return n
}

// idRanks ranks the distinct unit identities of n rows (id gives row i's) in canonical order (idLess).
func idRanks(n int, id func(int) unitID) map[unitID]int {
	rank := map[unitID]int{}
	var ids []unitID
	for i := 0; i < n; i++ {
		if _, ok := rank[id(i)]; !ok {
			rank[id(i)] = 0
			ids = append(ids, id(i))
		}
	}
	sort.Slice(ids, func(i, j int) bool { return idLess(ids[i], ids[j]) })
	for r, x := range ids {
		rank[x] = r
	}
	return rank
}
