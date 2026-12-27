package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// InterfaceRequestKey is the node-request key of a library interface (package, name): the key of the node range part
// holding the nodes of all its methods. Link writes requests by it; a reader finds the part by it.
func InterfaceRequestKey(pkg, typ string) model.KeyHash {
	h := sha256.New()
	for _, p := range []string{"interface request", pkg, typ} {
		h.Write(binary.LittleEndian.AppendUint64(nil, uint64(len(p))))
		h.Write([]byte(p))
	}
	var k model.KeyHash
	copy(k[:], h.Sum(nil))
	return k
}

// NodeID names a dispatch node as a call row names it: its kind, its key, and for an interface method's node the
// interface's package and type (a repository interface's node is in the node portion of a unit of that package; a
// library interface's in the node range part of its request key; a structural or fallback node's in the node range
// part of its own key).
type NodeID struct {
	Kind     model.LinkUnitKind // LinkUnitDispatch or LinkUnitFallback
	Pkg, Typ string             // the interface (LinkUnitDispatch, an interface method's node); "" for a structural node
	Key      model.KeyHash
}

// Candidate is one candidate of a dispatch node: a repository callable (Unit is its generation unit) or, with Unit
// model.NoIndex, an external declaration (Pkg, Recv, Name), and whether only a pointer to its implementer satisfies.
type Candidate struct {
	Unit            uint32
	Key             model.KeyHash
	Ptr             uint8
	Impl            model.KeyHash      // the implementer's type key
	Kind            model.LinkUnitKind // an external candidate's unit kind (a library, a unit whose link failed)
	Pkg, Recv, Name string
}

// FallbackRead is one value set a fallback node selects from: the value-posting key its rule reads
// (Generation.ValueSet lists the set), and whether the set's values are methods posted by their declared name
// (model.FallbackReads.Methods).
type FallbackRead struct {
	Key     model.KeyHash
	Methods bool
}

// Node is a dispatch node as stored: its identity, its candidate set (stored once) and the set's completeness.
// A node whose nodes unit (or range part) failed reads Open with the failure's reason and no candidates. A fallback
// node has no candidate: Reads are the value sets its rule selects from.
type Node struct {
	Kind        model.DispatchKind
	Pkg, Type   string
	Name, Match string
	Compl       model.Completeness
	Reason      model.Reason
	Basis       model.FallbackBasis // a fallback node's basis
	Arity       uint32              // a fallback node of basis FallbackArity or FallbackNameArity: the call's argument count
	Cands       []Candidate
	Reads       []FallbackRead // a fallback node: the value sets its rule reads, in the rule's order
}

// Node returns dispatch node id, read from its node portion or node range part; ok is false when no nodes unit
// built a node of that key (a call site's node with nothing to join: the row's own completeness stands). The one way
// a reader expands a node.
func (g *Generation) Node(ctx context.Context, id NodeID) (n Node, ok bool, err error) {
	if id.Kind == model.LinkUnitDispatch && id.Pkg != "" {
		absent, repo := model.ReasonInvalid, false
		t := &g.Manifest.Units
		s := &g.Manifest.Strings
		first := sort.Search(len(t.ImportPath), func(i int) bool { return s.At(t.ImportPath[i]) >= id.Pkg })
		for u := first; u < len(t.ImportPath) && s.At(t.ImportPath[u]) == id.Pkg; u++ {
			repo = true
			if r := t.NodesAbsent[u]; r != model.ReasonInvalid {
				absent = r
				continue
			}
			if t.Nodes[u] == (Addr{}) {
				continue
			}
			n, ok, err := g.nodeIn(ctx, t.Nodes[u], id.Key)
			if err != nil || ok {
				return n, ok, err
			}
		}
		if repo {
			// A class method's virtual node is built in the node range of its own key, named by its
			// class's package like an interface method's.
			n, ok, err := g.rangeNode(ctx, id.Key, id.Key)
			if err != nil || ok {
				return n, ok, err
			}
			if absent != model.ReasonInvalid {
				return Node{Compl: model.CompletenessOpen, Reason: absent}, true, nil
			}
			return Node{}, false, nil
		}
	}
	rk := id.Key
	if id.Kind == model.LinkUnitDispatch && id.Pkg != "" {
		rk = InterfaceRequestKey(id.Pkg, id.Typ)
	}
	return g.rangeNode(ctx, rk, id.Key)
}

// rangeNode reads node key from the node range part holding request key rk.
func (g *Generation) rangeNode(ctx context.Context, rk, key model.KeyHash) (Node, bool, error) {
	r := &g.Manifest.NodeRanges
	i, found := r.part(rk)
	if !found {
		return Node{}, false, nil
	}
	if len(r.Absent) != len(r.Addr) {
		return Node{}, false, corrupt("node range table columns differ")
	}
	if a := r.Absent[i]; a != model.ReasonInvalid {
		return Node{Compl: model.CompletenessOpen, Reason: a}, true, nil
	}
	return g.nodeIn(ctx, r.Addr[i], key)
}

// nodeIn reads node key from the node portion at a.
func (g *Generation) nodeIn(ctx context.Context, a Addr, key model.KeyHash) (Node, bool, error) {
	p := &model.NodePortion{}
	if err := g.view(ctx, a, KindPortion, SecNodePortion, p); err != nil {
		return Node{}, false, err
	}
	if err := CheckNodePortion(p); err != nil {
		return Node{}, false, err
	}
	nd := &p.Nodes
	i := sort.Search(len(nd.Key), func(i int) bool { return bytes.Compare(nd.Key[i][:], key[:]) >= 0 })
	if i == len(nd.Key) || nd.Key[i] != key {
		return Node{}, false, nil
	}
	at := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return p.Strings.At(x)
	}
	n := Node{Kind: nd.Kind[i], Pkg: at(nd.Pkg[i]), Type: at(nd.Type[i]), Name: at(nd.Name[i]), Match: at(nd.Match[i]),
		Compl: nd.Compl[i], Reason: nd.Reason[i], Basis: nd.Basis[i], Arity: nd.Arity[i]}
	c := &p.Candidates
	lu := &p.Units
	for k := nd.Cand[i].Off; k < nd.Cand[i].Off+nd.Cand[i].N; k++ {
		r := c.Unit[k]
		cd := Candidate{Unit: model.NoIndex, Key: c.Key[k], Ptr: c.Ptr[k], Impl: c.Recv[k]}
		if lu.Kind[r] == model.LinkUnitRepo {
			if gu, found := g.UnitOfDir(at(lu.Path[r]), at(lu.Config[r]), at(lu.Variant[r]), at(lu.Dir[r])); found {
				cd.Unit = gu
			}
		}
		if cd.Unit == model.NoIndex {
			cd.Kind, cd.Pkg, cd.Recv, cd.Name = lu.Kind[r], at(lu.Path[r]), at(p.CandRecv[k]), at(p.CandName[k])
		}
		n.Cands = append(n.Cands, cd)
	}
	rd := &p.Reads
	for k := sort.Search(len(rd.Node), func(k int) bool { return int(rd.Node[k]) >= i }); k < len(rd.Node) && int(rd.Node[k]) == i; k++ {
		n.Reads = append(n.Reads, FallbackRead{Key: rd.Key[k], Methods: rd.Methods[k] != 0})
	}
	return n, true, nil
}

// CheckNodePortion checks a node portion's columns and spans: what holds of a node portion of any generation a
// reader reads.
func CheckNodePortion(p *model.NodePortion) error {
	n, nc := &p.Nodes, &p.Candidates
	k := len(n.Key)
	if len(n.Kind) != k || len(n.Pkg) != k || len(n.Type) != k || len(n.Name) != k || len(n.Match) != k || len(n.Sig) != k ||
		len(n.Cand) != k || len(n.Compl) != k || len(n.Reason) != k || len(n.Digest) != k || len(p.Called) != k ||
		len(n.Basis) != k || len(n.Arity) != k {
		return corrupt("node portion columns differ")
	}
	c := len(nc.Key)
	if len(nc.Unit) != c || len(nc.Ptr) != c || len(nc.Recv) != c || len(nc.Rule) != c || len(p.CandRecv) != c || len(p.CandName) != c {
		return corrupt("node portion candidate columns differ")
	}
	if len(p.Lookups.Key) != len(p.Lookups.Digest) {
		return corrupt("node portion lookup columns differ")
	}
	im := &p.Implementers
	if len(im.Decl) != len(im.Unit) || len(im.Reason) != len(im.Unit) || len(im.Impl) != len(im.Unit) {
		return corrupt("node portion contract columns differ")
	}
	ni := len(im.ImplType)
	if len(im.ImplUnit) != ni || len(im.ImplDecl) != ni || len(im.ImplPtr) != ni || len(im.ImplOpen) != ni {
		return corrupt("node portion implementer columns differ")
	}
	for i, sp := range im.Impl {
		if int(sp.Off+sp.N) > ni || int(im.Unit[i]) >= len(p.Units.Path) {
			return corrupt("contract %d spans past its implementers", i)
		}
	}
	for _, u := range im.ImplUnit {
		if int(u) >= len(p.Units.Path) {
			return corrupt("an implementer names unit row %d of %d", u, len(p.Units.Path))
		}
	}
	for i := 0; i < k; i++ {
		if int(n.Cand[i].Off+n.Cand[i].N) > c {
			return corrupt("node %d spans past its candidates", i)
		}
	}
	if len(p.SubSpan) != len(p.SubUnit) || len(p.SubNode) != len(p.SubKey) {
		return corrupt("node portion sub-portion columns differ")
	}
	for i, sp := range p.SubSpan {
		if int(sp.Off+sp.N) > len(p.SubKey) || int(p.SubUnit[i]) >= len(p.Units.Path) {
			return corrupt("sub-portion %d spans past its rows", i)
		}
	}
	for _, x := range p.SubNode {
		if int(x) >= k {
			return corrupt("a sub-portion row names node %d of %d", x, k)
		}
	}
	for _, u := range nc.Unit {
		if int(u) >= len(p.Units.Path) {
			return corrupt("a candidate names unit row %d of %d", u, len(p.Units.Path))
		}
	}
	rd := &p.Reads
	if len(rd.Key) != len(rd.Node) || len(rd.Methods) != len(rd.Node) {
		return corrupt("node portion fallback read columns differ")
	}
	for r, x := range rd.Node {
		switch {
		case int(x) >= k || r > 0 && rd.Node[r-1] > x:
			return corrupt("fallback read %d names node %d of %d, or is out of order", r, x, k)
		case n.Kind[x] != model.DispatchFallback:
			return corrupt("fallback read %d names node %d, which is no fallback node", r, x)
		}
	}
	return nil
}

// CheckWrittenNodePortion is CheckNodePortion with the rule of the portions this code writes: a fallback node stores
// the keys it reads and no candidate. A writer reads only portions of its own format, so it checks with this. A
// reader does not: a generation written at format 126 lists a fallback node's candidates in the node's own rows,
// and is read as it is.
func CheckWrittenNodePortion(p *model.NodePortion) error {
	if err := CheckNodePortion(p); err != nil {
		return err
	}
	n := &p.Nodes
	for i := range n.Kind {
		if n.Kind[i] == model.DispatchFallback && n.Cand[i].N != 0 {
			return corrupt("fallback node %d stores %d candidates: a fallback node stores the keys it reads, never a candidate", i, n.Cand[i].N)
		}
	}
	return nil
}

// CheckNodes views and checks every node portion of the generation (the units' and the node range parts') and
// returns how many it read; an absent one is skipped (its reason is in the manifest).
func (g *Generation) CheckNodes(ctx context.Context) (int, error) {
	return g.EachNodePortion(ctx, func(*model.NodePortion) error { return nil })
}

// EachNodePortion views and checks every node portion of the generation, calls f with each, and returns how many it
// read; an absent one is skipped.
func (g *Generation) EachNodePortion(ctx context.Context, f func(*model.NodePortion) error) (int, error) {
	n := 0
	for _, a := range append(append([]Addr(nil), g.Manifest.Units.Nodes...), g.Manifest.NodeRanges.Addr...) {
		if a == (Addr{}) {
			continue
		}
		p := &model.NodePortion{}
		if err := g.view(ctx, a, KindPortion, SecNodePortion, p); err != nil {
			return n, err
		}
		if err := CheckNodePortion(p); err != nil {
			return n, err
		}
		if err := f(p); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// CheckConsts views and checks every constant-posting range part of the generation and returns how many it read;
// an absent one is skipped (its reason is in the manifest).
func (g *Generation) CheckConsts(ctx context.Context) (int, error) {
	return g.EachConstPostings(ctx, func(*model.ConstPostings) error { return nil })
}

// EachConstPostings views and checks every constant-posting range part of the generation, in type-key order, calls
// f with each, and returns how many it read; an absent one is skipped.
func (g *Generation) EachConstPostings(ctx context.Context, f func(*model.ConstPostings) error) (int, error) {
	n := 0
	for _, a := range g.Manifest.Consts.Addr {
		if a == (Addr{}) {
			continue
		}
		p := &model.ConstPostings{}
		if err := g.view(ctx, a, KindPortion, SecConstPostings, p); err != nil {
			return n, err
		}
		rows := len(p.Type)
		if len(p.Kind) != rows || len(p.Unit) != rows || len(p.Const) != rows || len(p.Compl) != rows || len(p.Reason) != rows {
			return n, corrupt("constant posting columns differ")
		}
		for i, u := range p.Unit {
			if int(u) >= len(p.Units.Path) {
				return n, corrupt("constant posting %d names unit %d of %d", i, u, len(p.Units.Path))
			}
		}
		if err := f(p); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// FallbackName is how answers name a fallback node: "fallback arity <n>", "fallback name-arity <member> <n>" (<n>
// "any" for a call with a spread argument, model.ArityAny) or "fallback signature <key>".
func FallbackName(basis model.FallbackBasis, name string, arity uint32, key model.KeyHash) string {
	n := fmt.Sprint(arity)
	if arity == model.ArityAny {
		n = "any"
	}
	switch basis {
	case model.FallbackArity:
		return "fallback arity " + n
	case model.FallbackNameArity:
		return "fallback name-arity " + name + " " + n
	case model.FallbackInvalid, model.FallbackSignature:
	}
	return fmt.Sprintf("fallback signature %x", key[:4])
}
