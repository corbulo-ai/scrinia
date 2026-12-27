package store

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The call layer's dispatch nodes and the names of its declaration ends (call_layer_build.go): a node's stored set,
// and a candidate or call end that is a declaration without a callable row, named by its unit's declaration.

// nodeRows gives the call layer's dispatch nodes (in order of first sight) their stored sets: each
// node carries its set's completeness, calls its candidates (Generation.Node) and is called by the forward rows
// reaching it.
func (w *layerBuild) nodeRows(ctx context.Context) error {
	for _, sn := range w.nodes { // the nodes the portions name; a candidate is a callable or a declaration, never a node
		e := w.ext[w.row[sn]]
		nd, ok, err := w.g.Node(ctx, NodeID{Kind: e.kind, Pkg: e.pkg, Typ: e.recv, Key: e.key})
		if err != nil {
			return err
		}
		switch {
		case ok:
			w.compl[sn], w.reason[sn] = nd.Compl, nd.Reason
		default:
			// No nodes unit stored a node the rows name: nothing is known of its candidates.
			w.compl[sn], w.reason[sn] = model.CompletenessOpen, model.ReasonInternalFailure
		}
		kind, row := model.EdgeKInterface, model.CompletenessExact // a row through a closed node reaches one of a closed set
		if w.compl[sn] == model.CompletenessOpen {
			row = model.CompletenessOpen
		}
		for _, c := range nd.Cands {
			to, found := w.byUnitKey[layerKey{c.Unit, c.Key}]
			if c.Unit == model.NoIndex || !found {
				pkg, recv, name := c.Pkg, c.Recv, c.Name
				if c.Unit != model.NoIndex {
					// a published unit's declaration without a callable row (a method declared without a body): named
					// by its unit and declaration, as a callable row is; a unit whose link facts are absent (an
					// unresolved library unit) names it from its file fragments (Generation.Declaration)
					if pkg, recv, name, err = w.declared(ctx, c.Unit, c.Key); err != nil {
						return err
					}
				}
				if to, err = w.external(c.Kind, pkg, recv, name, c.Key); err != nil {
					return err
				}
			}
			for len(w.fwd) <= int(max(sn, to)) {
				w.fwd = append(w.fwd, nil)
			}
			w.fwd[sn] = append(w.fwd[sn], layerCall{node: to, kind: kind, sites: 1, compl: row})
		}
	}
	// A node's callers are the repository callables whose forward rows reach it, in node order.
	from := uint32(0)
	for ; int(from) < len(w.fwd); from++ {
		if w.unit[from] == model.NoIndex {
			continue
		}
		for _, c := range w.fwd[from] {
			if w.unit[c.node] != model.NoIndex || w.flags[c.node]&model.CallableNode == 0 {
				continue
			}
			call := layerCall{node: from, kind: c.kind, aux: c.aux, sites: c.sites, compl: model.CompletenessExact}
			if w.compl[c.node] == model.CompletenessOpen {
				call.compl = model.CompletenessOpen
			}
			for len(w.rev) <= int(c.node) {
				w.rev = append(w.rev, nil)
			}
			w.rev[c.node] = append(w.rev[c.node], call)
		}
	}
	return nil
}

// optString is fragment f's string x, "" for NoStr.
func optString(f *model.FileFragment, x model.StrIx) string {
	if x == model.NoStr {
		return ""
	}
	return f.Strings.At(x)
}

// declared is the package, receiver and name of unit u's declaration key (a candidate without a callable row).
func (w *layerBuild) declared(ctx context.Context, u uint32, key model.KeyHash) (pkg, recv, name string, err error) {
	pkg, _, err = w.g.UnitName(u)
	if err != nil {
		return "", "", "", err
	}
	f, x, ok, err := w.g.Declaration(ctx, u, key)
	switch {
	case err != nil:
		return "", "", "", err
	case !ok:
		return "", "", "", fmt.Errorf("%w: a node candidate names no declaration of unit %s", ErrCorrupt, pkg)
	}
	if f.Decls.Recv[x] != model.NoStr {
		recv = f.Strings.At(f.Decls.Recv[x])
	}
	if f.Decls.Name[x] != model.NoStr {
		name = f.Strings.At(f.Decls.Name[x])
	}
	return pkg, recv, name, nil
}
