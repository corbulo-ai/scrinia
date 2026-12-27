package store

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// GenCallLayerName is the record name of the generation's call layer (model.CallLayer, section SecGenCallLayer of a
// KindGenCallLayer blob), stored under its manifest address: named by the version of the code that builds it.
var GenCallLayerName = codeName("call-layer", callLayerCode)

// checkCallLayer reports a record whose columns disagree.
func checkCallLayer(r *model.CallLayer, s Stored) error {
	n := int(r.Head.Nodes)
	c := &r.Nodes
	if s.differ(n, col{"Nodes.Unit", len(c.Unit)}, col{"Nodes.Row", len(c.Row)}, col{"Nodes.Kind", len(c.Kind)},
		col{"Nodes.Pkg", len(c.Pkg)}, col{"Nodes.Recv", len(c.Recv)}, col{"Nodes.Name", len(c.Name)}, col{"Nodes.Key", len(c.Key)},
		col{"Nodes.Flags", len(c.Flags)}, col{"Nodes.Compl", len(c.Compl)}, col{"Nodes.Reason", len(c.Reason)},
		col{"Nodes.CalleeOpen", len(c.CalleeOpen)}) {
		return corrupt("call layer node columns differ")
	}
	for _, d := range []struct {
		name string
		e    *model.CallLayerEdges
	}{{"Fwd", &r.Fwd}, {"Rev", &r.Rev}} {
		e, f := d.e, func(field string) string { return d.name + "." + field }
		m := len(e.To)
		if s.rows(f("Off"), len(e.Off), n+1) || s(f("To")) && s.differ(m, col{f("Kind"), len(e.Kind)}, col{f("Aux"), len(e.Aux)},
			col{f("Sites"), len(e.Sites)}, col{f("Compl"), len(e.Compl)}) ||
			s.all(f("Off"), f("To")) && int(e.Off[n]) != m || s("Fwd.To") && int(r.Head.Edges) != len(r.Fwd.To) {
			return corrupt("call layer edge columns differ")
		}
		if s(f("Off")) {
			for i := 0; i < n; i++ {
				if e.Off[i] > e.Off[i+1] {
					return corrupt("call layer row %d is out of order", i)
				}
			}
		}
		for _, t := range e.To {
			if int(t) >= n {
				return corrupt("call layer edge names node %d past the %d nodes", t, n)
			}
		}
	}
	return nil
}

// EncodeGenCallLayer encodes the call layer as its blob.
func EncodeGenCallLayer(r *model.CallLayer) ([]byte, error) {
	if err := checkCallLayer(r, everyField); err != nil {
		return nil, err
	}
	b := NewBuilder(KindGenCallLayer, NewStamps(0))
	if err := b.Add(SecGenCallLayer, 0, 0, r); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// CallLayer reads the generation's stored call layer; ok is false when the generation stores none. A stored call
// layer this reader cannot read is ErrNeedsReindex, never a missing one.
func (g *Generation) CallLayer(ctx context.Context) (r *model.CallLayer, ok bool, err error) {
	r, st, ok, err := readRecordStored[model.CallLayer](ctx, g, GenCallLayerName, KindGenCallLayer, SecGenCallLayer, "call-layer")
	if err != nil || !ok {
		return nil, false, err
	}
	// what names a node (its unit, its row there, its key) has no zero that means "none": a call layer stored
	// without one of them (by the layout that wrote its blob) is not a call layer this reader reads
	for _, field := range []string{"Nodes.Unit", "Nodes.Row", "Nodes.Key"} {
		if !st(field) {
			return nil, false, fmt.Errorf("%w: the generation's call layer stores no %s", ErrNeedsReindex, field)
		}
	}
	return r, true, nil
}

// PutCallLayer stores r as the generation's call layer; it returns the record's bytes.
func (g *Generation) PutCallLayer(ctx context.Context, r *model.CallLayer) (int, error) {
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return 0, err
	}
	data, err := EncodeGenCallLayer(r)
	if err != nil {
		return 0, err
	}
	return len(data), g.src.PutRecord(ctx, g.Pointer.Project, ma, GenCallLayerName, data)
}
