package memgraph

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	irun "github.com/corbulo-ai/scrinia/internal/run"
	"slices"
	"sort"
	"strconv"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Section node kinds beyond the query package's own (value, field, global, callable, external): the held graph's intermediate nodes.
const (
	NodeMemory     query.NodeKind = "memory"
	NodeSlot       query.NodeKind = "slot"
	NodeBlock      query.NodeKind = "block"
	NodeObject     query.NodeKind = "object"
	NodeSet        query.NodeKind = "set"
	NodeElements   query.NodeKind = "elements"
	NodeWiring     query.NodeKind = "wiring"
	NodeType       query.NodeKind = "type"
	NodeDecl       query.NodeKind = "declaration" // a declaration outside the repository or one no field or variable row names
	NodeLibPassed  query.NodeKind = "lib-passed"  // the cell a library call reads under an argument it passes on
	NodeFile       query.NodeKind = "file"        // a file of the manifest's file table
	NodeUnit       query.NodeKind = "unit"        // a build unit
	NodeModule     query.NodeKind = "module"      // a repository module or a dependency version
	NodeGeneration query.NodeKind = "generation"  // the generation itself
	NodeFallback   query.NodeKind = "fallback"    // an indirect call's fallback node: the rule of what could arrive when the callee's flow breaks
	NodeClass      query.NodeKind = "class"       // a value class: the ops of one callable computing one value in one activation
	NodePredicate  query.NodeKind = "pred"        // a row of a callable's typed branch predicate: a test, or the Not/And/Or of its children
	NodeCollection query.NodeKind = "collection"  // a collection of persisted data: a table, a view, a key space
	NodeStoreField query.NodeKind = "store-field" // a field of a collection: a column, a document field
)

// idPrefix is the id prefix of each local kind (a value's is "v").
var idPrefix = map[Kind]string{KindValue: "v", KindBlock: "b", KindMemory: "m", KindObject: "o", KindSet: "set", KindWiring: "w",
	KindWiringMerge: "wm", KindSlot: "s", KindLibPassed: "lp", KindClass: "vc", KindPred: "pr"}

var sectionKind = map[Kind]query.NodeKind{KindValue: query.NodeValue, KindBlock: NodeBlock, KindMemory: NodeMemory,
	KindObject: NodeObject, KindSet: NodeSet, KindWiring: NodeWiring, KindWiringMerge: NodeWiring, KindSlot: NodeSlot,
	KindElems: NodeElements, KindType: NodeType, KindLibPassed: NodeLibPassed, KindFile: NodeFile,
	KindUnit: NodeUnit, KindModule: NodeModule, KindGeneration: NodeGeneration, KindFallback: NodeFallback, KindClass: NodeClass,
	KindPred: NodePredicate, KindValueSet: NodeValueSet, KindCollection: NodeCollection, KindStoreField: NodeStoreField,
	KindGroup: query.NodeGroup}

// place is node n's Section node: its id, handle, kind, name and, for a value at an op, file, line and op, and its
// held attributes (heldShown). The generation node is placed once per held graph (genShown).
func (gr *Graph) place(ctx context.Context, n uint32) (query.Node, error) {
	if n == gr.genNode {
		return gr.genShown.get(func() (query.Node, error) { return gr.placeNode(ctx, n) })
	}
	return gr.shown.get(gr, n, func() (query.Node, error) { return gr.placeNode(ctx, n) })
}

// genShownOnce is the generation node's Section node, made by the first placing that succeeds, and its attributes
// sorted, both shared read-only by every answer that places it (capacity equal to length, so an append copies): the
// generation node's held attributes are fixed for the held graph's life. Placed afresh, every answer with an absence
// at the generation formatted and sorted all of them — the advisories with no place among them — so a detector
// asking per dereference (error-flow on a large project: 2,848 advisory facts) spent two thirds of its time there.
type genShownOnce struct {
	mu     sync.Mutex
	nd     *query.Node
	sorted []query.Attr
}

func (o *genShownOnce) get(build func() (query.Node, error)) (query.Node, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.nd == nil {
		nd, err := build()
		if err != nil {
			return nd, err // a failed placing (a cancelled read) is not kept
		}
		nd.Attrs = nd.Attrs[:len(nd.Attrs):len(nd.Attrs)]
		o.sorted = slices.Clone(nd.Attrs)
		sortAttrs(o.sorted)
		o.sorted = o.sorted[:len(o.sorted):len(o.sorted)]
		o.nd = &nd
	}
	return *o.nd, nil
}

// sortedOf is the generation node's attributes sorted when as are the ones it placed (the same array), and false
// for any other list.
func (o *genShownOnce) sortedOf(as []query.Attr) ([]query.Attr, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.nd == nil || len(as) == 0 || len(as) != len(o.nd.Attrs) || &as[0] != &o.nd.Attrs[0] {
		return nil, false
	}
	return o.sorted, true
}

// sortedAttrs is as sorted by name, then value: in place, except the generation node's shared list, whose sorted
// copy it is (genShownOnce).
func (gr *Graph) sortedAttrs(as []query.Attr) []query.Attr {
	if s, ok := gr.genShown.sortedOf(as); ok {
		return s
	}
	sortAttrs(as)
	return as
}

// placeNode is place without the generation node's memo.
func (gr *Graph) placeNode(ctx context.Context, n uint32) (query.Node, error) {
	nd, err := gr.placed(ctx, n)
	if err != nil {
		return nd, err
	}
	as, err := gr.heldShown(n, nd.Attrs)
	if err != nil {
		return nd, err
	}
	nd.Attrs = as
	return nd, nil
}

// placed is node n's Section node without its held attributes.
func (gr *Graph) placed(ctx context.Context, n uint32) (query.Node, error) {
	id := gr.NodeID(n)
	nd := query.Node{ID: id, Handle: gr.handle(n).String(), Kind: sectionKind[gr.Kinds[n]], Attrs: []query.Attr{}}
	switch k := gr.Kinds[n]; k {
	case KindCallable:
		if !gr.Fn(n) {
			nd.Kind, nd.Name = query.NodeExternal, store.ExternalName(gr.cl, n)
			return nd, nil
		}
		pkg, file, name, err := gr.callableNames(ctx, n)
		if err != nil {
			return nd, err
		}
		row, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[n], gr.cl.Nodes.Row[n])
		if err != nil {
			return nd, err
		}
		nd.Kind, nd.Name, nd.File, nd.Line = query.NodeCallable, pkg+"."+name, file, row.Line
		return nd, nil
	case KindFallback, KindValueSet:
		// neither belongs to a callable: a fallback node's name is its basis, a value set's what it holds
		nd.Name = gr.markerName(n)
		return nd, nil
	case KindDecl, KindElems, KindType:
		d, ok := gr.Decl(n)
		if !ok {
			return nd, fmt.Errorf("memgraph: node %d of kind %v is no held declaration", n, k)
		}
		nd.Name = d.Path + " " + hex.EncodeToString(d.Key[:4])
		if k == KindDecl {
			nd.Kind = NodeDecl
			switch id[0] {
			case 'f':
				nd.Kind = query.NodeField
			case 'g':
				nd.Kind = query.NodeGlobal
			case 'k':
				nd.Kind = query.NodeConstant
			case 'y':
				nd.Kind = query.NodeTypeDecl
			}
			if p, ok := gr.declPlaces[n]; ok {
				nd.File, nd.Line = p.file, p.line
			}
			if d.Unit != model.NoIndex {
				// a declaration of a unit whose link facts are absent has no stored name: it keeps its key
				if name, ok, err := gr.g.DeclName(ctx, d.Unit, d.Key); err != nil && !errors.Is(err, store.ErrAbsent) {
					return nd, err
				} else if ok {
					pkg, _, err := gr.g.UnitName(d.Unit)
					if err != nil {
						return nd, err
					}
					nd.Name = pkg + "." + name
				}
			} else if name, ok := gr.outsideTypes()[d.Key]; ok {
				nd.Name = name
			}
		}
		return nd, nil
	case KindClass:
		if i, ok := gr.layerClass(n); ok {
			nd.Name = gr.layerClassName(i) // its basis, key, count and completeness are held attributes
			return nd, nil
		}
	case KindFile, KindUnit, KindModule, KindGeneration:
		var err error
		nd.Name, nd.File, err = gr.structureName(n)
		return nd, err
	case KindCollection, KindStoreField:
		nd.Name = gr.persistName(n)
		return nd, nil
	case KindInvalid, KindGroup, kindCount:
		return nd, fmt.Errorf("memgraph: node %d has no kind", n)
	}
	c := gr.Owner[n]
	pkg, file, name, err := gr.callableNames(ctx, c)
	if err != nil {
		return nd, err
	}
	f := gr.fns[c]
	i := gr.Local(n)
	nd.Name = fmt.Sprintf("%s.%s %s#%d", pkg, name, gr.Kinds[n], i)
	switch gr.Kinds[n] {
	case KindValue:
		if i >= uint32(len(f.b.Ops.Kind)) {
			nd.Name = fmt.Sprintf("%s.%s merge %d", pkg, name, i-uint32(len(f.b.Ops.Kind)))
			nd.Attrs = append(nd.Attrs, query.Attr{Name: "merge", Value: strconv.Itoa(int(i) - len(f.b.Ops.Kind))})
			break
		}
		row, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c])
		if err != nil {
			return nd, err
		}
		line, err := gr.g.Line(ctx, row, f.b.Ops.Site[i])
		if err != nil {
			return nd, err
		}
		nd.File, nd.Line = file, line
		nd.Name = fmt.Sprintf("%s.%s:%d %s#%d", pkg, name, line, f.b.Ops.Kind[i], i)
		if nd.Attrs, err = gr.opAttrs(ctx, nd.Attrs, f, c, i); err != nil {
			return nd, err
		}
		if way, ok := gr.wayText(f, i); ok {
			nd.Attrs = append(nd.Attrs, query.Attr{Name: "way", Value: way})
		}
	case KindMemory:
		mk, ref, pk, _ := gr.MemNode(n)
		nd.Attrs = append(nd.Attrs, query.Attr{Name: "memory", Value: mk.String()}, query.Attr{Name: "variable", Value: pk.String()})
		if mk == model.MemDef && ref < uint32(len(f.b.Ops.Kind)) {
			nd.Attrs = append(nd.Attrs, query.Attr{Name: "def", Value: f.b.Ops.Kind[ref].String()})
		}
	case KindBlock:
		nd.Attrs = append(nd.Attrs, query.Attr{Name: "exit", Value: gr.Exit[n].String()})
		// a branch is decided at its condition value (its exit's argument): the place a guard names, whatever values
		// the control question follows from it (FamGuardSubject)
		if gr.Exit[n] == model.ExitBranch {
			sp := f.b.Blocks.Args[i]
			if sp.N == 0 || uint32(f.b.Operands[sp.Off]) >= uint32(len(f.b.Ops.Kind)) {
				return nd, fmt.Errorf("memgraph: branch block %s has no condition value", nd.Name)
			}
			nd.Attrs = append(nd.Attrs, query.Attr{Name: "condition", Value: gr.NodeID(f.value(uint32(f.b.Operands[sp.Off])))})
		}
	case KindWiring:
		w := &f.x.Wiring
		nd.Attrs = append(nd.Attrs, query.Attr{Name: "item", Value: w.Kind[i].String()}, query.Attr{Name: "method", Value: w.Method[i].String()},
			query.Attr{Name: "join", Value: w.Join[i].String()})
		// its route path is shown as held attribute entryPath (held_n6.go), the name a predicate reads it by
		if w.Entry[i] != model.EntryInvalid {
			nd.Attrs = append(nd.Attrs, query.Attr{Name: "entry", Value: w.Entry[i].String()})
		}
		if w.Default[i] == 1 {
			nd.Attrs = append(nd.Attrs, query.Attr{Name: "default", Value: "true"})
		}
		// a registration is placed at its call: where it is registered (a decorator's line, not the def it decorates)
		if op := w.Op[i]; uint32(op) < uint32(len(f.b.Ops.Kind)) {
			row, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c])
			if err != nil {
				return nd, err
			}
			if nd.Line, err = gr.g.Line(ctx, row, f.b.Ops.Site[op]); err != nil {
				return nd, err
			}
			nd.File = file
		}
	case KindPred:
		// a test is placed at the value it tests (its stored Subject), else the value it compares with (Other); a
		// compound test (a negation, a conjunction) tests none and is placed where its first operand test is
		pt := &f.d.Preds
		for r, hops := i, 0; hops <= len(pt.Kind) && r < uint32(len(pt.Kind)) && nd.File == ""; hops++ {
			for _, v := range []uint32{pt.Subject[r], pt.Other[r]} {
				if v == model.NoIndex || v >= uint32(len(f.b.Ops.Kind)) {
					continue
				}
				row, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c])
				if err != nil {
					return nd, err
				}
				if nd.Line, err = gr.g.Line(ctx, row, f.b.Ops.Site[v]); err != nil {
					return nd, err
				}
				nd.File = file
				break
			}
			sp := pt.Children[r]
			if sp.N == 0 {
				break
			}
			r = pt.Child[sp.Off]
		}
	case KindInvalid, KindCallable, KindClass, KindObject, KindSet, KindWiringMerge, KindSlot, KindDecl, KindElems, KindType, KindLibPassed,
		KindFile, KindUnit, KindModule, KindGeneration, KindFallback, KindValueSet, KindCollection, KindStoreField, KindGroup, kindCount:
	}
	if nd.File == "" {
		err := gr.placeOwned(ctx, &nd, c, f, file, n, i)
		return nd, err
	}
	return nd, nil
}

// placeOwned places node n of callable c (local index i of f, in file) that its kind placed nowhere: at the op it
// stands at (ownOp), else, for a result slot no return reaches or the entry state, at the callable's declaration
// (declaredAt). A node standing at neither (an origin set, a value class) has no place: a path shows no step for it.
func (gr *Graph) placeOwned(ctx context.Context, nd *query.Node, c uint32, f *fnInfo, file string, n, i uint32) error {
	row, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c])
	if err != nil {
		return err
	}
	op, ok := gr.ownOp(f, n, i)
	if !ok {
		if gr.declaredAt(n) {
			nd.File, nd.Line = file, row.Line
		}
		return nil
	}
	nd.File = file
	nd.Line, err = gr.g.Line(ctx, row, f.b.Ops.Site[op])
	return err
}

// declaredAt reports whether node n, at no op of its callable, is at the callable's declaration: a result slot no
// return reaches (ownOp), the memory state at its entry (where the callable starts), and a block no op stands for:
// it holds none, continues into no block that holds one and no block holding one continues into it (the block
// after a loop with no way out, the blocks of a body with no operation).
func (gr *Graph) declaredAt(n uint32) bool {
	switch gr.Kinds[n] {
	case KindSlot, KindBlock:
		return true
	case KindMemory:
		mk, _, _, _ := gr.MemNode(n)
		return mk == model.MemEntry
	}
	return false
}

// ownOp is the op node n (local index i of f) stands at: a library call's passed cell (KindLibPassed) at the call that
// reads and passes it; an object at the op making it; a memory definition at its op, a memory merge and a value merge
// at their join block's (its first op, else its exit's first argument, else — an empty join — the first block it
// continues into that has one, else the last op of a block continuing into it); a block where it ends (the normal
// exit join: where the last returning block ends) (its exit's
// first argument, else its last op, else as a join); a result slot at the value its first return gives.
// ok false for a node no op stands for.
func (gr *Graph) ownOp(f *fnInfo, n, i uint32) (uint32, bool) {
	b := f.b
	ops := uint32(len(b.Ops.Kind))
	at := func(op uint32) (uint32, bool) { return op, op < ops }
	block := func(blk uint32) (uint32, bool) {
		seen := map[uint32]bool{}
		for queue := []uint32{blk}; len(queue) > 0; queue = queue[1:] {
			x := queue[0]
			if seen[x] || x >= uint32(len(b.Blocks.Ops)) {
				continue // the normal exit join: no block of the body
			}
			seen[x] = true
			if sp := b.Blocks.Ops[x]; sp.N > 0 {
				return at(sp.Off)
			}
			if sp := b.Blocks.Args[x]; sp.N > 0 {
				return at(uint32(b.Operands[sp.Off]))
			}
			for sp, k := b.Blocks.Succs[x], uint32(0); k < sp.N; k++ {
				queue = append(queue, uint32(b.Succs.To[sp.Off+k]))
			}
		}
		// a join that only leaves the callable: at the last op of the nearest block continuing into it
		back := map[uint32]bool{}
		for queue := []uint32{blk}; len(queue) > 0; queue = queue[1:] {
			x := queue[0]
			if back[x] {
				continue
			}
			back[x] = true
			for y, sp := range b.Blocks.Succs {
				for k := uint32(0); k < sp.N; k++ {
					if uint32(b.Succs.To[sp.Off+k]) != x {
						continue
					}
					if ops := b.Blocks.Ops[y]; ops.N > 0 {
						return at(ops.Off + ops.N - 1)
					}
					queue = append(queue, uint32(y))
				}
			}
		}
		return 0, false
	}
	switch gr.Kinds[n] {
	case KindValue:
		if r := i - ops; i >= ops && f.d != nil && r < uint32(len(f.d.Merges.Block)) {
			return block(uint32(f.d.Merges.Block[r]))
		}
	case KindSlot:
		op, ok := uint32(0), false
		gr.Rev.Edges(n, FamReturn, func(k uint32) {
			if v := gr.Rev.To[k]; !ok && gr.Kinds[v] == KindValue && gr.Owner[v] == gr.Owner[n] {
				op, ok = at(gr.Local(v))
			}
		})
		return op, ok
	case KindLibPassed:
		if i < uint32(len(f.passed)) {
			return at(f.passed[i].call)
		}
	case KindObject:
		if f.x != nil && i < uint32(len(f.x.Objects.Op)) {
			return at(uint32(f.x.Objects.Op[i]))
		}
	case KindMemory:
		switch mk, ref, _, _ := gr.MemNode(n); mk {
		case model.MemDef:
			return at(ref)
		case model.MemMerge:
			if f.x != nil && ref < uint32(len(f.x.MemMerges.Block)) {
				return block(uint32(f.x.MemMerges.Block[ref]))
			}
		case model.MemInvalid, model.MemEntry:
		}
	case KindBlock:
		// where the block ends: its exit's first argument (a branch's condition, a returned or raised value), else its
		// last op, else (an empty join) where it continues
		if i < uint32(len(b.Blocks.Args)) {
			if sp := b.Blocks.Args[i]; sp.N > 0 {
				return at(uint32(b.Operands[sp.Off]))
			}
			if sp := b.Blocks.Ops[i]; sp.N > 0 {
				return at(sp.Off + sp.N - 1)
			}
			return block(i)
		}
		// the normal exit join: where the last block that returns ends
		for y := len(b.Blocks.Exit) - 1; y >= 0; y-- {
			if b.Blocks.Exit[y] != model.ExitReturn {
				continue
			}
			if sp := b.Blocks.Args[y]; sp.N > 0 {
				return at(uint32(b.Operands[sp.Off]))
			}
			if sp := b.Blocks.Ops[y]; sp.N > 0 {
				return at(sp.Off + sp.N - 1)
			}
			return block(uint32(y)) // an empty return (falling off the end): where control reaches it from
		}
	}
	return 0, false
}

// Section is result res as a query.Section.
func (gr *Graph) Section(ctx context.Context, res *Result) (*query.Section, error) {
	return gr.section(ctx, res, nil)
}

// membersSection is result res as a query.Section over only the nodes a group's members read (query.Written
// MembersOnly): its starts and the nodes where its breaks and frontier stand, with its path edges between them. Its
// query, breaks, frontier and completeness are Section's; its result holds only the ends it keeps.
func (gr *Graph) membersSection(ctx context.Context, res *Result) (*query.Section, error) {
	keep := make(map[uint32]bool, len(res.Starts)+len(res.Breaks)+len(res.Frontier))
	for _, n := range res.Starts {
		keep[n] = true
	}
	for _, b := range res.Breaks {
		keep[b.At] = true
	}
	for _, f := range res.Frontier {
		keep[f.At] = true
	}
	own := *res
	own.untagged = true
	return gr.section(ctx, &own, func(n uint32) bool { return keep[n] })
}

// groupsSection is result res as a query.Section for its groups alone (query.Written GroupsOnly): its starts, the nodes
// where its breaks and frontier stand, and members.
func (gr *Graph) groupsSection(ctx context.Context, res *Result, members map[uint32]bool) (*query.Section, error) {
	own := *res
	own.Edges, own.untagged = nil, true
	return gr.section(ctx, &own, func(n uint32) bool { return members[n] })
}

// section is Section over the nodes keep holds (nil: every node): a path node, an edge and an end are kept where
// their nodes are, a break's far key where it is.
func (gr *Graph) section(ctx context.Context, res *Result, keep func(uint32) bool) (*query.Section, error) {
	o := gr.obs
	if o == nil {
		s, err := gr.placeAnswer(ctx, res, keep, gr.place)
		if err == nil {
			err = gr.tagStarts(ctx, res, s)
		}
		return s, err
	}
	start := o.now()
	s, err := gr.placeAnswer(ctx, res, keep, gr.place)
	if err == nil {
		err = gr.tagStarts(ctx, res, s)
	}
	ev := irun.QueryPlaced{Query: res.Desc.Name, Generation: gr.g.Pointer.Manifest, Duration: o.now().Sub(start)}
	if s != nil {
		ev.Nodes = len(s.Nodes)
	}
	o.emit(ev, irun.QuerySinkOf(ctx)) // the time of the answer's building, beside its walk's (observed)
	return s, err
}

// nodeIDs are the IDs of nodes ns, in order (nil: none).
func (gr *Graph) nodeIDs(ns []uint32) []string {
	if len(ns) == 0 {
		return nil
	}
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = gr.NodeID(n)
	}
	return out
}

// sectionHead is res's Section with its query and counts and nothing placed yet.
func (gr *Graph) sectionHead(res *Result) *query.Section {
	d := res.Desc
	return &query.Section{Query: query.Query{Ask: d.Ask, Name: d.Name, Hash: d.Hash, Starts: []string{}, Generation: gr.g.Pointer.Manifest,
		Filters: filtersOf(d, res.TestCode), Sinks: gr.nodeIDs(d.Sinks)}, TestCodeLeftOut: res.TestCodeLeftOut,
		UndecidedLeftOut: res.UndecidedLeftOut, Nodes: []query.Node{}, Edges: []query.Edge{}, Result: []string{}, Breaks: []query.Break{}, Frontier: []query.Frontier{}}
}

// completeSection is result res read for its completeness alone (query.Written CompleteOnly): its query, its breaks
// with the nodes they stand at and its completeness, which are placeAnswer's; its starts, paths, results and frontier
// are not placed. A follow from every test of a repository stopped at its first break (gql's tests_known.go) queued
// every callee of every test, Sentry's 449,610 facts locally: placed as its frontier they were 9.8 s of building an
// answer whose completeness alone is read.
func (gr *Graph) completeSection(ctx context.Context, res *Result) (*query.Section, error) {
	s := gr.sectionHead(res)
	ch := chargeAnswer(ctx, s)
	nodes := map[string]*query.Node{}
	add := func(n uint32) error {
		id := gr.NodeID(n)
		if _, ok := nodes[id]; ok {
			return nil
		}
		nd, err := gr.place(ctx, n)
		if err != nil {
			return err
		}
		if err := ch.node(ctx, &nd); err != nil {
			return err
		}
		nodes[id] = &nd
		return nil
	}
	for _, b := range res.Breaks {
		if err := add(b.At); err != nil {
			return nil, err
		}
		if err := add(b.Far); err != nil {
			return nil, err
		}
		detail, err := gr.unruledText(ctx, b)
		if err != nil {
			return nil, err
		}
		b.Detail = detail
		s.Breaks = append(s.Breaks, gr.sectionBreak(b))
	}
	for _, n := range nodes {
		n.Attrs = gr.sortedAttrs(n.Attrs)
		s.Nodes = append(s.Nodes, *n)
	}
	query.Order(s)
	s.Complete = len(res.Breaks) == 0 && len(res.Frontier) == 0 && res.UndecidedLeftOut == 0
	if err := ch.flush(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// shownBreaks are the breaks the answer lists: every one, or of a question for its first breaks (Desc.FirstBreaks) those
// at the first place by its text; one of them where none has a place.
func (gr *Graph) shownBreaks(ctx context.Context, res *Result) ([]ResBreak, error) {
	if !res.Desc.FirstBreaks || len(res.Breaks) == 0 {
		return res.Breaks, nil
	}
	first, shown := "", res.Breaks[:1]
	for i, b := range res.Breaks {
		if i&1023 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		at, err := gr.placeText(ctx, b.At)
		switch {
		case err != nil:
			return nil, err
		case at == "" || first != "" && at > first:
			continue
		case at != first:
			first, shown = at, nil
		}
		shown = append(shown, b)
	}
	return shown, nil
}

// unruledText is break b's detail, with the writes that may have changed what its read reads since the function was
// called (ResBreak.Unruled).
func (gr *Graph) unruledText(ctx context.Context, b ResBreak) (string, error) {
	if b.Unruled.n == 0 {
		return b.Detail, nil
	}
	read, err := gr.placeText(ctx, b.Read)
	if err != nil {
		return "", err
	}
	first, err := gr.placeText(ctx, b.Unruled.first)
	if err != nil {
		return "", err
	}
	writes := "1 write that may change it is not followed: "
	if b.Unruled.n > 1 {
		writes = strconv.Itoa(b.Unruled.n) + " writes that may change it are not followed, the first at "
	}
	return "what is read at " + read + " is followed as it was when the function was called; " + writes + first, nil
}

// placeText is the file and line node n stands at, "" for none, read once for the graph's life.
func (gr *Graph) placeText(ctx context.Context, n uint32) (string, error) {
	if at, ok := gr.placeTexts.Load(n); ok {
		return at.(string), nil
	}
	nd, err := gr.placed(ctx, n)
	if err != nil {
		return "", err
	}
	at := ""
	if nd.File != "" {
		at = nd.File + ":" + strconv.FormatUint(uint64(nd.Line), 10)
	}
	if _, held := gr.placeTexts.LoadOrStore(n, at); !held {
		gr.lifeGrew(capacity.SizeOf[string]() + int64(len(at)) + capacity.MapBytes(1, capacity.SlotOf[uint32, any]()))
	}
	return at, nil
}

// pathNodes and pathEdges are the nodes and edges of the paths the answer lists: a results-only answer leaves them out
// (Desc.ResultsOnly).
func (res *Result) pathNodes() []uint32 {
	if res.Desc.ResultsOnly {
		return nil
	}
	return res.Nodes
}

func (res *Result) pathEdges() []ResEdge {
	if res.Desc.ResultsOnly {
		return nil
	}
	return res.Edges
}

// placeAnswer is section's answer, built: every node placed (place) and every edge, break and frontier written.
func (gr *Graph) placeAnswer(ctx context.Context, res *Result, keep func(uint32) bool, place func(context.Context, uint32) (query.Node, error)) (*query.Section, error) {
	kept := func(n uint32) bool { return keep == nil || keep(n) }
	d := res.Desc
	s := gr.sectionHead(res)
	ch := chargeAnswer(ctx, s)
	nodes := map[string]*query.Node{}
	add := func(n uint32) (string, error) {
		id := gr.NodeID(n)
		if _, ok := nodes[id]; !ok {
			if len(nodes)&1023 == 0 { // an answer is as large as its question reached: an ended context stops its writing
				if err := ctx.Err(); err != nil {
					return "", err
				}
			}
			nd, err := place(ctx, n)
			if err != nil {
				return "", err
			}
			if err := ch.node(ctx, &nd); err != nil {
				return "", err
			}
			nodes[id] = &nd
		}
		return id, nil
	}
	for _, n := range res.Starts {
		id, err := add(n)
		if err != nil {
			return nil, err
		}
		if d.Ask == query.AskFind || d.Ask == query.AskAt {
			s.Result = append(s.Result, id) // a find's matches are its answer, as at's ops are
		} else {
			s.Query.Starts = append(s.Query.Starts, id)
		}
	}
	sort.Strings(s.Query.Starts)
	for _, n := range res.pathNodes() {
		if !kept(n) {
			continue
		}
		if _, err := add(n); err != nil {
			return nil, err
		}
	}
	edge := func(e ResEdge) (query.Edge, error) {
		from, err := add(e.From)
		if err != nil {
			return query.Edge{}, err
		}
		to, err := add(e.To)
		if err != nil {
			return query.Edge{}, err
		}
		ev := query.Exact
		if e.Candidate {
			ev = query.Candidate
		}
		qe := query.Edge{From: from, To: to, Kind: e.Via, Against: e.Against, Made: e.Made, Creation: e.Creation, Evidence: ev}
		if e.Fam != 0 {
			qe.Family = FamilyName(e.Fam)
		}
		if e.Kind != model.EdgeInvalid {
			qe.EdgeKind = e.Kind.String()
		}
		qe.Slot, qe.HasSlot = e.Slot, e.HasSlot
		qe.Part, qe.HasPart, qe.Template, qe.Form = e.Part, e.HasPart, e.Template, e.Form
		qe.Exposure = gr.operandExposure(e)
		return qe, nil
	}
	for _, e := range res.pathEdges() {
		if !kept(e.From) || !kept(e.To) {
			continue
		}
		qe, err := edge(e)
		if err != nil {
			return nil, err
		}
		if err := ch.edge(ctx, &qe); err != nil {
			return nil, err
		}
		s.Edges = append(s.Edges, qe)
	}
	for n, names := range res.Ends {
		if !kept(n) {
			continue
		}
		id, err := add(n)
		if err != nil {
			return nil, err
		}
		s.Result = append(s.Result, id)
		for _, name := range names {
			nodes[id].Attrs = append(nodes[id].Attrs, query.Attr{Name: "end", Value: name})
		}
		nodes[id].Attrs = append(nodes[id].Attrs, res.EndAttrs[n]...)
		gr.observePlace(d.Name, n, nodes[id])
	}
	breaks, err := gr.shownBreaks(ctx, res)
	if err != nil {
		return nil, err
	}
	s.BreaksLeftOut = len(res.Breaks) - len(breaks)
	own := len(s.Breaks) // the run's own breaks are the len(breaks) from here on
	for _, b := range breaks {
		at, err := add(b.At)
		if err != nil {
			return nil, err
		}
		gr.observePlace(d.Name, b.At, nodes[at])
		// an answer run on an earlier answer holds only that answer's nodes: a far key outside it is
		// named by its id, as a candidate is by its handle, and is no node of the Section
		if (res.on == nil || res.on.mask.node(b.Far)) && kept(b.Far) {
			if _, err := add(b.Far); err != nil {
				return nil, err
			}
		}
		detail, err := gr.unruledText(ctx, b)
		if err != nil {
			return nil, err
		}
		b.Detail = detail
		s.Breaks = append(s.Breaks, gr.sectionBreak(b))
	}
	for _, f := range res.Frontier {
		at, err := add(f.At)
		if err != nil {
			return nil, err
		}
		gr.observePlace(d.Name, f.At, nodes[at])
		h, err := gr.handleOf(d, f, res.TestCode, res.on)
		if err != nil {
			return nil, err
		}
		s.Frontier = append(s.Frontier, query.Frontier{At: at, Handle: h, Exact: true})
	}
	if res.on != nil {
		if err := gr.carryEarlier(s, res.on.earlier, add); err != nil {
			return nil, err
		}
	}
	inComplete, err := gr.carryIn(s, d, add)
	if err != nil {
		return nil, err
	}
	s.Query.In = d.In
	for n := range res.ByName {
		if nd, ok := nodes[gr.NodeID(n)]; ok {
			nd.Basis = query.BasisName
		}
	}
	for _, n := range nodes {
		n.Attrs = gr.sortedAttrs(n.Attrs)
		s.Nodes = append(s.Nodes, *n)
	}
	var made []query.Edge
	var met []query.Break
	keeps := res.routes != nil && d.Claim == "" // a claim reads its run's record itself (paths.go witnessWay)
	if keeps {
		made, met = slices.Clone(s.Edges), slices.Clone(s.Breaks[own:own+len(breaks)])
	}
	query.Order(s)
	if keeps {
		s.Routes = gr.routesOf(res, s, made, met)
		if err := ch.routes(ctx, s.Routes); err != nil {
			return nil, err
		}
	}
	s.Complete = len(s.Breaks) == 0 && len(s.Frontier) == 0 && s.UndecidedLeftOut == 0 && (res.on == nil || res.on.earlier.Complete) &&
		inComplete
	if err := ch.flush(ctx); err != nil {
		return nil, err
	}
	return s, nil
}
