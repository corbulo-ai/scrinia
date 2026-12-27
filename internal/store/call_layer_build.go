package store

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// layerCall is one call-layer row seen from one end, while the layer is assembled.
type layerCall struct {
	node  uint32 // the other end
	kind  model.EdgeKind
	aux   uint32
	sites uint32
	compl model.Completeness
}

// layerExt is an external node: a declaration outside the repository, a dispatch node.
type layerExt struct {
	kind            model.LinkUnitKind
	pkg, recv, name string
	key             model.KeyHash
}

// layerKey is a repository callable's identity: its unit and key.
type layerKey struct {
	unit uint32
	key  model.KeyHash
}

// layerBuild is the call layer while it is assembled: repository callables numbered unit by unit, then the
// external declarations and dispatch nodes the portions name, in order of first sight.
type layerBuild struct {
	g         *Generation
	base      []uint32 // first node of each unit
	unit      []uint32 // per node: its unit, NoIndex for an external node
	row       []uint32 // per node: unit-wide callable index, or row of ext
	ext       []layerExt
	flags     []uint8
	compl     []model.Completeness
	reason    []model.Reason
	open      []uint32 // per node: a callable's calls with an open callee set
	fwd, rev  [][]layerCall
	byKey     map[model.KeyHash][]uint32 // repository callable key → its nodes (a key two units declare has two)
	byUnitKey map[layerKey]uint32
	extOf     map[layerExtID]uint32
	nodes     []uint32                                     // the dispatch nodes, in order of first sight
	unplaced  int                                          // test-runner entry rows naming a callable no node has
	linkNames map[*model.LinkTable]map[[2]uint32][2]string // per links table read for local calls, its external names by (unit row, key row)
}

// place records node id as unit u's callable of key. A key names one callable of a unit (link's scan fails a unit
// that has two), so a second node of one unit and key is a corrupt portion: one would be stored under the other.
func (w *layerBuild) place(u uint32, key model.KeyHash, id uint32) error {
	if prev, dup := w.byUnitKey[layerKey{u, key}]; dup {
		return fmt.Errorf("%w: unit %d has two callables of key %x: call-layer nodes %d and %d", ErrCorrupt, u, key[:4], prev, id)
	}
	w.byKey[key] = append(w.byKey[key], id)
	w.byUnitKey[layerKey{u, key}] = id
	return nil
}

// layerExtID is an external node's identity: its kind, package and key.
type layerExtID struct {
	kind model.LinkUnitKind
	pkg  string
	key  model.KeyHash
}

// BuildCallLayer assembles generation g's call layer from link's per-unit call portions (forward and reverse), the
// indirect calls derive across resolves inside their function joined to link's creation rows (localCalls), the
// dispatch nodes they name (their stored candidate sets, Generation.Node), and derive across's entry
// portions (the manifest's entry table: a callable the test runner is given to run is a test entry), and returns
// it as the record publication stores (model.CallLayer): the nodes in their generation-wide numbering, both
// directions' rows in node order (which entries reach a node is the reach run's, model.ReachRecord). It runs once
// per generation, at publication.
// unplaced is the number of test-runner entry rows naming a callable no node has (entryMarks), for the run's report.
func BuildCallLayer(ctx context.Context, g *Generation) (r *model.CallLayer, unplaced int, err error) {
	w, err := assembleCallLayer(ctx, g)
	if err != nil {
		return nil, 0, err
	}
	r = &model.CallLayer{}
	in := model.NewInterner(&r.Strings)
	r.Base.First = append(r.Base.First, w.base...)
	keys := make([]model.KeyHash, len(w.unit))
	for k, n := range w.byUnitKey {
		keys[n] = k.key
	}
	c := &r.Nodes
	for n := range w.unit {
		c.Unit, c.Row = append(c.Unit, w.unit[n]), append(c.Row, w.row[n])
		kind, pkg, recv, name, key := model.LinkUnitRepo, model.NoStr, model.NoStr, model.NoStr, keys[n]
		if w.unit[n] == model.NoIndex {
			e := w.ext[w.row[n]]
			kind, key = e.kind, e.key
			pkg, recv, name = in.Intern(e.pkg), in.Intern(e.recv), in.Intern(e.name)
		}
		c.Kind, c.Pkg, c.Recv, c.Name, c.Key = append(c.Kind, kind), append(c.Pkg, pkg), append(c.Recv, recv), append(c.Name, name), append(c.Key, key)
		c.Flags, c.Compl, c.Reason = append(c.Flags, w.flags[n]), append(c.Compl, w.compl[n]), append(c.Reason, w.reason[n])
		c.CalleeOpen = append(c.CalleeOpen, w.open[n])
	}
	for _, d := range []struct {
		rows [][]layerCall
		out  *model.CallLayerEdges
	}{{w.fwd, &r.Fwd}, {w.rev, &r.Rev}} {
		e := d.out
		e.Off = append(e.Off, 0)
		for n := range w.unit {
			for _, x := range d.rows[n] {
				e.To, e.Kind, e.Aux = append(e.To, x.node), append(e.Kind, x.kind), append(e.Aux, x.aux)
				e.Sites, e.Compl = append(e.Sites, x.sites), append(e.Compl, x.compl)
			}
			off, err := u32(len(e.To), "call layer rows")
			if err != nil {
				return nil, 0, err
			}
			e.Off = append(e.Off, off)
		}
	}
	nodes, err := u32(len(w.unit), "call layer nodes")
	if err != nil {
		return nil, 0, err
	}
	r.Head = model.CallLayerHead{Nodes: nodes, Edges: r.Fwd.Off[len(r.Fwd.Off)-1]}
	return r, w.unplaced, nil
}

// assembleCallLayer builds the call layer from every unit's forward and reverse portion, the dispatch nodes they
// name and the entry table: a node calls its candidates (Generation.Node) and is called by the forward rows
// reaching it.
func assembleCallLayer(ctx context.Context, g *Generation) (*layerBuild, error) {
	w := &layerBuild{g: g, byKey: map[model.KeyHash][]uint32{}, byUnitKey: map[layerKey]uint32{}, extOf: map[layerExtID]uint32{},
		linkNames: map[*model.LinkTable]map[[2]uint32][2]string{}}
	n, err := u32(g.UnitCount(), "units")
	if err != nil {
		return nil, err
	}
	fwd := make([]*model.CallPortion, n)
	for u := uint32(0); u < n; u++ {
		first, err := w.next()
		if err != nil {
			return nil, err
		}
		w.base = append(w.base, first)
		if g.LinkAbsent(u) != model.ReasonInvalid {
			// Its link unit failed: its callables are absent from the call layer (calls into it end at an
			// external node of the failed unit).
			continue
		}
		if r := g.CallAbsent(u); r != model.ReasonInvalid {
			// Its calls unit failed: its callables are nodes whose callers and callees are Absent with its reason,
			// found by key as any other unit's (a locally resolved function-value row may name one).
			count, err := u32(g.CallableCount(u), "unit callables")
			if err != nil {
				return nil, err
			}
			for i := uint32(0); i < count; i++ {
				c, err := g.Callable(ctx, u, i)
				if err != nil {
					return nil, err
				}
				id := first + i
				w.unit, w.row = append(w.unit, u), append(w.row, i)
				w.flags, w.compl, w.reason = append(w.flags, 0), append(w.compl, model.CompletenessOpen), append(w.reason, r)
				w.open = append(w.open, 0)
				if err := w.place(u, c.Key, id); err != nil {
					return nil, err
				}
			}
			continue
		}
		ps, err := g.CallPortions(ctx, u, false)
		if err != nil {
			return nil, err
		}
		p := ps[0]
		fwd[u] = p
		for i, key := range p.Nodes.Key {
			id, err := w.next()
			if err != nil {
				return nil, err
			}
			w.unit, w.row = append(w.unit, u), append(w.row, id-first)
			w.flags, w.compl, w.reason = append(w.flags, p.Nodes.Flags[i]), append(w.compl, p.Nodes.CallerCompl[i]), append(w.reason, p.Nodes.CallerReason[i])
			w.open = append(w.open, p.Nodes.CalleeOpen[i])
			if err := w.place(u, key, id); err != nil {
				return nil, err
			}
		}
	}
	units := map[[4]string]uint32{}
	resolve := func(lu *model.LinkUnits, s *model.Strings, r uint32, idx uint32) (uint32, bool) {
		k := [4]string{s.At(lu.Path[r]), s.At(lu.Config[r]), s.At(lu.Variant[r]), s.At(lu.Dir[r])}
		gu, ok := units[k]
		if !ok {
			if gu, ok = g.UnitOfDir(k[0], k[1], k[2], k[3]); !ok {
				return 0, false
			}
			units[k] = gu
		}
		return w.base[gu] + idx, true
	}
	endOf := func(p *model.CallPortion, e uint32) (uint32, error) {
		ed := &p.Edges
		if ed.Unit[e] != model.NoIndex {
			to, ok := resolve(&p.Units, &p.Strings, ed.Unit[e], ed.Index[e])
			if !ok {
				return 0, fmt.Errorf("%w: a call-layer end names an unpublished unit", ErrCorrupt)
			}
			return to, nil
		}
		x := ed.Index[e]
		ur := p.Ext.Unit[x]
		kind := p.Units.Kind[ur]
		pkg, recv, name := p.Strings.At(p.Units.Path[ur]), p.Strings.At(p.Ext.Recv[x]), p.Strings.At(p.Ext.Name[x])
		if kind == model.LinkUnitFailed && name == "" {
			// a declaration of a published unit whose link failed (an unresolved library unit): its call-layer
			// facts are absent, its declaration is not — named from the unit's file fragments
			if gu, ok := g.UnitOfDir(pkg, p.Strings.At(p.Units.Config[ur]), p.Strings.At(p.Units.Variant[ur]), p.Strings.At(p.Units.Dir[ur])); ok {
				f, d, found, err := g.Declaration(ctx, gu, p.Ext.Key[x])
				if err != nil {
					return 0, err
				}
				if found {
					recv, name = optString(f, f.Decls.Recv[d]), optString(f, f.Decls.Name[d])
				}
			}
		}
		return w.external(kind, pkg, recv, name, p.Ext.Key[x])
	}
	read := func(p *model.CallPortion, u uint32, into *[][]layerCall) error {
		if int(p.Head.First)+len(p.Nodes.Key) > len(fwd[u].Nodes.Key) {
			return fmt.Errorf("%w: a call-layer portion of unit %d holds callables past the unit's", ErrCorrupt, u)
		}
		from := w.base[u] + p.Head.First
		for i := range p.Nodes.Key {
			for e := p.Edges.Off[i]; e < p.Edges.Off[i+1]; e++ {
				to, err := endOf(p, e)
				if err != nil {
					return err
				}
				for len(*into) <= int(max(from, to)) {
					*into = append(*into, nil)
				}
				(*into)[from] = append((*into)[from], layerCall{node: to, kind: p.Edges.Kind[e], aux: p.Edges.Aux[e], sites: p.Edges.Sites[e], compl: p.Edges.Compl[e]})
			}
			from++
		}
		return nil
	}
	for u := uint32(0); u < n; u++ {
		if fwd[u] == nil {
			continue
		}
		if err := read(fwd[u], u, &w.fwd); err != nil {
			return nil, err
		}
		rps, err := g.CallPortions(ctx, u, true)
		if err != nil {
			return nil, err
		}
		for _, rp := range rps {
			if err := read(rp, u, &w.rev); err != nil {
				return nil, err
			}
		}
	}
	if err := w.localCalls(ctx); err != nil {
		return nil, err
	}
	if err := w.nodeRows(ctx); err != nil {
		return nil, err
	}
	for len(w.fwd) < len(w.unit) {
		w.fwd = append(w.fwd, nil)
	}
	for len(w.rev) < len(w.unit) {
		w.rev = append(w.rev, nil)
	}
	w.unplaced = w.entryMarks()
	return w, nil
}

// next is the number the next node takes.
func (w *layerBuild) next() (uint32, error) { return u32(len(w.unit), "call layer nodes") }

// external is the node of an external end, made at its first sight; a dispatch node is queued for
// nodeRows.
func (w *layerBuild) external(kind model.LinkUnitKind, pkg, recv, name string, key model.KeyHash) (uint32, error) {
	k := layerExtID{kind: kind, pkg: pkg, key: key}
	if id, ok := w.extOf[k]; ok {
		if w.ext[w.row[id]].name == "" && name != "" {
			w.ext[w.row[id]].recv, w.ext[w.row[id]].name = recv, name
		}
		return id, nil
	}
	id, err := w.next()
	if err != nil {
		return 0, err
	}
	row, err := u32(len(w.ext), "call layer external nodes")
	if err != nil {
		return 0, err
	}
	w.extOf[k] = id
	w.unit, w.row = append(w.unit, model.NoIndex), append(w.row, row)
	w.ext = append(w.ext, layerExt{kind: kind, pkg: pkg, recv: recv, name: name, key: key})
	w.flags, w.compl, w.reason = append(w.flags, 0), append(w.compl, model.CompletenessOpen), append(w.reason, model.ReasonOutsideCode)
	w.open = append(w.open, 0)
	switch kind {
	case model.LinkUnitDispatch:
		// A node: its completeness is its stored set's (nodeRows).
		w.flags[id] = model.CallableNode
		w.nodes = append(w.nodes, id)
	case model.LinkUnitFallback:
		return 0, corrupt("a call-layer end names fallback node %x: a fallback node is never a call-layer node", key[:4])
	case model.LinkUnitInvalid, model.LinkUnitRepo, model.LinkUnitLibrary, model.LinkUnitMissing, model.LinkUnitOpaque,
		model.LinkUnitFailed:
	}
	return id, nil
}
