package link

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// nodeRef is a dispatch node's identity as a link output names it (one row of its Nodes table).
type nodeRef struct {
	kind        model.DispatchKind
	key         model.KeyHash
	pkg, typ    string // the interface type (DispatchInterface)
	name, match string
	overload    string // of a nominal type's member that shares its name with others (sym.overload)
	sig         model.KeyHash
	compl       model.Completeness
	reason      model.Reason
	seal        string              // a closed structural node's sealing package (sym.seal)
	basis       model.FallbackBasis // a fallback node's basis
	arity       uint32              // a fallback node of basis FallbackArity or FallbackNameArity: the call's argument count
}

// ifaceNodeKey is the key of the node of interface type (pkg, typ)'s method with match key match. A sealed
// repository interface has one node per view (sealedView): the units of its package whose declarations the calling
// build holds; every other interface has one node, view nil.
func ifaceNodeKey(pkg, typ, match string, view []unitID) model.KeyHash {
	parts := [][]byte{[]byte("interface node"), []byte(pkg), []byte(typ), []byte(match)}
	for _, u := range view {
		parts = append(parts, []byte(u.config+"\x00"+u.variant+"\x00"+u.dir))
	}
	return digest(parts...)
}

// takenNodeKey is the key of the node request stating that node's method is taken as a value: some unit has a
// creation row into the node (a method value or method expression of the interface method, spec 1 row 33). It is a
// key of its own so that a merged range part, which holds each request key once, keeps it beside the node's own
// request.
func takenNodeKey(node model.KeyHash) model.KeyHash {
	return digest([]byte("node taken as a value"), node[:])
}

// structuralNodeKey is the key of the node of an interface type literal's method (match key, signature key).
func structuralNodeKey(match string, sig model.KeyHash) model.KeyHash {
	return digest([]byte("structural node"), []byte(match), sig[:])
}

// dispatchNode records the dispatch node n in the unit's output (once) and returns the ref a call site's row points to:
// the dispatch unit of the interface's package (none for a structural node), with the interface type and method as
// its names, so a reader finds the node's portion from the row (store.NodeID).
func (l *linker) dispatchNode(n nodeRef) model.FullRef {
	if l.nodes == nil {
		l.nodes = map[model.KeyHash]bool{}
	}
	if !l.nodes[n.key] {
		l.nodes[n.key] = true
		if n.seal != "" {
			if l.seals == nil {
				l.seals = map[model.KeyHash]string{}
			}
			l.seals[n.key] = n.seal
		}
		t := &l.out.Nodes
		str := func(s string) model.StrIx {
			if s == "" {
				return model.NoStr
			}
			return l.in.Intern(s)
		}
		t.Kind, t.Key, t.Pkg, t.Type = append(t.Kind, n.kind), append(t.Key, n.key), append(t.Pkg, str(n.pkg)), append(t.Type, str(n.typ))
		t.Name, t.Match, t.Sig = append(t.Name, str(n.name)), append(t.Match, str(n.match)), append(t.Sig, n.sig)
		t.Cand, t.Compl, t.Reason = append(t.Cand, model.Span{}), append(t.Compl, n.compl), append(t.Reason, n.reason)
		t.Digest = append(t.Digest, model.KeyHash{})
		t.Basis, t.Arity = append(t.Basis, n.basis), append(t.Arity, n.arity)
	}
	r := model.FullRef{Unit: l.unitRow(unitID{kind: model.LinkUnitDispatch, path: n.pkg}), Key: n.key}
	l.names[[2]any{r.Unit, n.key}] = declName{recv: n.typ, name: n.name, overload: n.overload}
	l.publish(r, catalog.Callee{Pkg: n.pkg, Recv: n.typ, Name: n.name})
	return r
}

// outputNode reads row i of a link output's Nodes table.
func outputNode(o *model.LinkOutputTables, i int) nodeRef {
	t := &o.Nodes
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return o.Strings.At(x)
	}
	return nodeRef{kind: t.Kind[i], key: t.Key[i], pkg: str(t.Pkg[i]), typ: str(t.Type[i]), name: str(t.Name[i]),
		match: str(t.Match[i]), sig: t.Sig[i], compl: t.Compl[i], reason: t.Reason[i], basis: t.Basis[i], arity: t.Arity[i]}
}

// outputNodes indexes a link output's nodes by key.
func outputNodes(o *model.LinkOutputTables) map[model.KeyHash]nodeRef {
	out := make(map[model.KeyHash]nodeRef, len(o.Nodes.Key))
	for i := range o.Nodes.Key {
		out[o.Nodes.Key[i]] = outputNode(o, i)
	}
	return out
}

// literalMethod reports whether symbol s, resolving to ts, is called through an interface literal's structural node:
// a method naming no receiver and no declaration, or one whose receiver is the alias naming its literal (the language
// gives it a receiver and keeps the literal's match key, model.Syms.Match), which is no declaration to resolve.
func literalMethod(s sym, ts []target) bool {
	return len(ts) == 0 && s.recv == "" || s.recv != "" && s.match != ""
}

// structural links a call through an interface type literal (err.(interface{ Timeout bool })): one row, to the
// structural node of the method's match key (the language's, as declared methods carry it) and signature. Its
// candidates (every concrete repository method with that key and signature) are the node's, found once by its node range unit
// in RepoMethodIndex; nothing here scans the repository's types. The set is Open (OutsideCode): a library type with
// the method may be the dynamic value — unless the language states the method sealed (no code
// outside the repository can declare it), the rule that closes a declared interface: then it is Closed.
func (l *linker) structural(f *fn, i int, ref uint32, s sym, aux uint32) {
	if s.match == "" && l.unsurfaced && f.body.Ops.Kind[i] == model.OpCall {
		// a language that lists no method sets to match on: the call names the method only
		l.namedMethodCall(f, i, s.name, aux)
		return
	}
	sig := f.tab.Key(f.body.Ops.Type[ref])
	l.counts.Add(run.CountIfaceLiteral, "", 1)
	prov, compl, reason := open, model.CompletenessOpen, model.ReasonOutsideCode
	if s.flags&model.SymSealed != 0 {
		prov, compl, reason = exact, model.CompletenessClosedSet, model.ReasonInvalid
		l.counts.Add(run.CountIfaceClosed, "", 1)
	} else {
		l.counts.Add(run.CountIfaceOpen, reason.String(), 1)
	}
	match := s.match
	if match == "" {
		// The language gave no match key: nothing matches it, and nothing is closed by it.
		l.counts.Add(run.CountIfaceNoMethodRow, "", 1)
		match, prov, compl, reason = s.name, open, model.CompletenessOpen, model.ReasonMissingType
	}
	n := nodeRef{kind: model.DispatchStructural, key: structuralNodeKey(match, sig), name: s.name, match: match, sig: sig,
		compl: compl, reason: reason}
	if compl == model.CompletenessClosedSet {
		n.seal = s.seal
	}
	l.add(edge{kind: model.EdgeKInterface, src: self(f, uint32(i)), dst: l.dispatchNode(n), aux: aux, prov: prov, reason: reason})
}
