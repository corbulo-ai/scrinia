package memgraph

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// keyFunc is a key's values at one node of the earlier answer: none (the node has no value: the group of no key),
// or undecided where the value is not known (the stored row is absent).
type keyFunc func(nd *query.Node) ([]groupKey, *undecided, error)

// keyAt is a key's values at one node of the held graph, as keyFunc.
type keyAt func(n uint32) ([]groupKey, *undecided, error)

// groupKeyOf is the key a spec's by names, or why it names none the held graph has.
func (gr *Graph) groupKeyOf(ctx context.Context, by string) (keyFunc, error) {
	if by == query.GroupKind {
		return func(nd *query.Node) ([]groupKey, *undecided, error) {
			return []groupKey{{id: "k:" + string(nd.Kind), text: string(nd.Kind)}}, nil, nil
		}, nil
	}
	if h, err := keyAttrOf(by); err == nil && h != nil && h.Carriers&kinds(KindGroup) != 0 {
		// a group of an earlier group answer: its own attribute, as the answer states it
		return func(nd *query.Node) ([]groupKey, *undecided, error) {
			var out []groupKey
			for _, a := range nd.Attrs {
				if nd.Kind == query.NodeGroup && a.Name == h.Name {
					out = append(out, attrKey(a.Value, h.Num != nil))
				}
			}
			return out, nil, nil
		}, nil
	}
	at, err := gr.keyAtOf(ctx, by, true)
	if err != nil {
		return nil, err
	}
	return gr.heldKey(at), nil
}

// attrKey is an attribute value as a key.
func attrKey(v string, numeric bool) groupKey {
	k := groupKey{id: "a:" + v, text: v}
	if numeric {
		n, err := strconv.ParseUint(v, 10, 64)
		k.num, k.isNum = n, err == nil
	}
	return k
}

// heldKey is a key read from the held graph at a node of the held graph; a group node of an earlier group answer
// has no value of it (the group of no key).
func (gr *Graph) heldKey(f keyAt) keyFunc {
	return func(nd *query.Node) ([]groupKey, *undecided, error) {
		if nd.Kind == query.NodeGroup {
			return nil, nil, nil
		}
		n, err := gr.NodeOf(nd.ID)
		if err != nil {
			return nil, nil, query.Refuse(query.UnknownSubject, fmt.Errorf("the earlier answer: %w", err))
		}
		return f(n)
	}
}

// local reports whether node n belongs to one callable (a value, a block, a memory node…), whose node is Owner.
func (gr *Graph) local(n uint32) bool {
	return slices.Contains(localKinds[:], gr.Kinds[n]) && gr.Owner[n] != model.NoIndex
}

// fileKey: a file node itself, the file a repository callable is declared in, a local node's callable's file.
func (gr *Graph) fileKey(n uint32, visit func(uint32)) {
	switch {
	case gr.Kinds[n] == KindFile:
		visit(n)
	case gr.Kinds[n] == KindCallable && gr.Fn(n):
		visit(gr.fns[n].fileNode)
	case gr.local(n):
		gr.fileKey(gr.Owner[n], visit)
	}
}

// unitKey: a unit node itself, a file row's unit, a repository callable's unit, a local node's callable's unit.
func (gr *Graph) unitKey(n uint32, visit func(uint32)) {
	switch {
	case gr.Kinds[n] == KindUnit:
		visit(n)
	case gr.Kinds[n] == KindFile:
		if u := gr.g.Manifest.Files.Unit[n-gr.fileBase]; u != model.NoIndex {
			visit(gr.unitBase + u)
		}
	case gr.Kinds[n] == KindCallable:
		if u := gr.cl.Nodes.Unit[n]; u != model.NoIndex {
			visit(gr.unitBase + u)
		}
	case gr.local(n):
		gr.unitKey(gr.Owner[n], visit)
	}
}

// ownerKey: the callable a local node belongs to.
func (gr *Graph) ownerKey(n uint32, visit func(uint32)) {
	if gr.local(n) {
		visit(gr.Owner[n])
	}
}

// calleeOpen is why call value n's callees are not all its stored callable rows (nil: they are): its callee set
// is open (an open dispatch), resolved per question and stored nowhere (an indirect call, unless
// the reach record states its callee set closed: holdClosedCallees), one
// candidate of a dispatch node (which one runs is no one callee), or not stored at all (a call or opaque call with
// a gap and no callee row). The callee key and attribute read it: the callees stored hold, and no other is decided.
func (gr *Graph) calleeOpen(n uint32) *undecided {
	if gr.Kinds[n] != KindValue {
		return nil
	}
	if gr.Op[n] == model.OpOpaqueCall {
		// a call on a type from a dependency that is not indexed: the name it states is its callee as far as a
		// name decides (opaqueCallee); with no name stated, it is open for its own reason, never a dispatch
		if _, named := gr.opaqueCallee(n); named {
			return nil
		}
		why := gr.Why[n]
		if why == model.ReasonInvalid {
			why = model.ReasonNotBuilt
		}
		return &undecided{kind: "no_rule", reason: why, detail: "callee: an opaque call that names no callee"}
	}
	switch fl := gr.Flags[n]; {
	case fl&FlagOpenDispatch != 0:
		return &undecided{kind: "open_dispatch", reason: model.ReasonOpenDispatch, detail: "callee: the call's candidate set is open"}
	case fl&FlagIndirect != 0 && len(gr.closedCallees[n]) > 0:
		return nil // the reach record states its callee set closed: its callees are the stored creations' callables
	case fl&FlagIndirect != 0:
		return &undecided{kind: "open_dispatch", reason: model.ReasonOpenDispatch,
			detail: "callee: an indirect call, whose callees a question resolves and the index stores none of"}
	}
	stored, dispatch := false, false
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		if callKinds[gr.Fwd.Kind[e]] {
			stored = stored || gr.callTarget(gr.Fwd.To[e])
			dispatch = dispatch || !gr.callTarget(gr.Fwd.To[e])
		}
	})
	// a call through a function value made in its own function: its local function-value rows' callables, open
	// where some value its callee can be is not decided there (localValueCompl)
	valueOpen := false
	gr.valueCallees(n, func(_ uint32, _ model.FuncRefForm, c model.Completeness) {
		stored = true
		valueOpen = valueOpen || c == model.CompletenessOpen
	})
	switch {
	case valueOpen:
		return &undecided{kind: "open_dispatch", reason: model.ReasonOpenDispatch,
			detail: "callee: a call through a function value some of whose values its function does not decide"}
	case dispatch:
		return &undecided{kind: "open_dispatch", reason: model.ReasonOpenDispatch,
			detail: "callee: a dispatch, which runs one of its candidates, not one callee"}
	case !stored && gr.Flags[n]&FlagGap != 0 && (gr.Op[n] == model.OpCall || gr.Op[n] == model.OpOpaqueCall):
		return &undecided{kind: "not_modelled", reason: model.ReasonNotBuilt, detail: "callee: no callee of this call is stored"}
	}
	return nil
}

// calleeKey: each call-layer node a call value's call link rows reach (the callee attribute's rows).
func (gr *Graph) calleeKey(n uint32, visit func(uint32)) {
	if gr.Kinds[n] != KindValue {
		return
	}
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		if x := gr.Fwd.To[e]; callKinds[gr.Fwd.Kind[e]] && gr.callTarget(x) {
			visit(x)
		}
	})
	gr.valueCallees(n, func(t uint32, _ model.FuncRefForm, _ model.Completeness) { visit(t) })
	for _, t := range gr.closedCallees[n] {
		visit(t)
	}
}

// publishedCallees visits the names libraries publish call n's callees under, where a callee's own key is another
// (Graph.published); a generation that holds none costs one test.
func publishedCallees(gr *Graph, n uint32, visit func(string)) {
	if len(gr.published) == 0 {
		return
	}
	gr.calleeKey(n, func(c uint32) {
		if k, ok := gr.published[c]; ok {
			visit(k)
		}
	})
}

// overload is a callable's declared name and the key that tells it from others of its name, with its parameters' types.
type overload struct{ name, key string }

// overloadedCallees visits, for each of call n's callees that shares its name with others, the names it goes by with its overload key in the
// place of its name: what a catalogue rule of it is keyed by (pkg.Type.sign(uint256,bytes32)).
func overloadedCallees(gr *Graph, n uint32, visit func(string)) {
	if len(gr.overloads) == 0 {
		return
	}
	gr.calleeKey(n, func(c uint32) {
		o, ok := gr.overloads[c]
		if !ok {
			return
		}
		for _, names := range []map[uint32]string{gr.keys, gr.published} {
			if k, ok := names[c]; ok && strings.HasSuffix(k, o.name) {
				visit(strings.TrimSuffix(k, o.name) + o.key)
			}
		}
	})
}

// calleesOtherNames visits the names a predicate finds call n by beside its callees' own.
func calleesOtherNames(gr *Graph, n uint32, visit func(string)) {
	publishedCallees(gr, n, visit)
	overloadedCallees(gr, n, visit)
}
