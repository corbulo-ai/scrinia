package store

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// LayerRow is one row of a stored call layer seen from one end.
type LayerRow struct {
	Node  uint32 // the other end
	Kind  model.EdgeKind
	Aux   uint32
	Sites uint32
	Compl model.Completeness
}

// LayerNode is the node of unit's callable at unit-wide index row (CallableRow.Index) in call layer cl; ok is false
// when the unit's callables are absent from it.
func LayerNode(cl *model.CallLayer, unit, row uint32) (uint32, bool) {
	if int(unit) >= len(cl.Base.First) {
		return 0, false
	}
	n := cl.Base.First[unit] + row
	if int(n) >= len(cl.Nodes.Unit) || cl.Nodes.Unit[n] != unit {
		return 0, false
	}
	return n, true
}

// LayerRows are node n's rows of one direction of cl.
func LayerRows(e *model.CallLayerEdges, n uint32) []LayerRow {
	out := make([]LayerRow, 0, e.Off[n+1]-e.Off[n])
	for i := e.Off[n]; i < e.Off[n+1]; i++ {
		out = append(out, LayerRow{Node: e.To[i], Kind: e.Kind[i], Aux: e.Aux[i], Sites: e.Sites[i], Compl: e.Compl[i]})
	}
	return out
}

// LayerCallersThrough are node n's callers in cl with every call through a dispatch node (a function-value
// an interface method, an interface type literal's method, a class method's virtual node) replaced by the calls of that node (each
// Open unless the node's set is closed).
func LayerCallersThrough(cl *model.CallLayer, n uint32) []LayerRow {
	var out []LayerRow
	for _, c := range LayerRows(&cl.Rev, n) {
		if cl.Nodes.Flags[c.Node]&model.CallableNode == 0 {
			out = append(out, c)
			continue
		}
		for _, s := range LayerRows(&cl.Rev, c.Node) {
			if cl.Nodes.Compl[c.Node] == model.CompletenessOpen {
				s.Compl = model.CompletenessOpen // a candidate of an open set
			}
			out = append(out, s)
		}
	}
	return out
}

// LayerName is node n's readable name in generation g's call layer cl: "import/path.Callable", or an external
// node's (ExternalName).
func LayerName(ctx context.Context, g *Generation, cl *model.CallLayer, n uint32) (string, error) {
	c := &cl.Nodes
	if u := c.Unit[n]; u != model.NoIndex {
		row, err := g.Callable(ctx, u, c.Row[n])
		if err != nil {
			return "", err
		}
		path, _, err := g.UnitName(u)
		if err != nil {
			return "", err
		}
		return path + "." + row.Name, nil
	}
	return ExternalName(cl, n), nil
}

// ExternalName is external node n's readable name in call layer cl: "pkg.Recv.Name" for a declaration (its key's
// first bytes when it has no name), a dispatch node's "node pkg.Type.Method" (an interface method's) or
// "node structural Method". The stored name is the declared one, as for every external node, so a reader keys a
// call through a dispatch node by package, receiver and name like any other callee.
func ExternalName(cl *model.CallLayer, n uint32) string {
	c := &cl.Nodes
	str := func(i model.StrIx) string {
		if i == model.NoStr {
			return ""
		}
		return cl.Strings.At(i)
	}
	pkg, recv, name := str(c.Pkg[n]), str(c.Recv[n]), str(c.Name[n])
	switch {
	case c.Kind[n] == model.LinkUnitDispatch && pkg == "":
		return "node structural " + name
	case c.Kind[n] == model.LinkUnitDispatch:
		return "node " + pkg + "." + recv + "." + name
	}
	out := pkg
	if recv != "" {
		out += "." + recv
	}
	if name != "" {
		return out + "." + name
	}
	return out + fmt.Sprintf(".%x", c.Key[n][:4])
}
