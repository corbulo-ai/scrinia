package store

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Hop is one links row touching a callable, as -explain and the hop fixtures print it.
type Hop struct {
	Out    bool // the callable is the source
	Kind   model.EdgeKind
	Src    string
	Dst    string
	Aux    uint32
	Compl  model.Completeness
	Reason model.Reason
}

// LinkPrinter prints a published callable's link facts — its call-layer rows (the stored call layer) and its links
// rows — as -explain shows them after its body.
type LinkPrinter struct {
	g         *Generation
	cl        *model.CallLayer
	nodeNames map[model.KeyHash]string // dispatch node key → its name
}

// NewLinkPrinter maps generation g's stored call layer for printing; a generation without one is an error naming
// it (the layer is written when the generation is published).
func NewLinkPrinter(ctx context.Context, g *Generation) (*LinkPrinter, error) {
	cl, ok, err := g.CallLayer(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: generation %d (manifest %s) has no stored call layer (%s): it is written when the generation is published", ErrNotFound, g.Pointer.Generation, g.Pointer.Manifest, GenCallLayerName)
	}
	p := &LinkPrinter{g: g, cl: cl, nodeNames: map[model.KeyHash]string{}}
	for i, k := range cl.Nodes.Kind {
		if cl.Nodes.Unit[i] == model.NoIndex && k == model.LinkUnitDispatch {
			n, err := u32(i, "call layer nodes")
			if err != nil {
				return nil, err
			}
			p.nodeNames[cl.Nodes.Key[i]] = ExternalName(cl, n)
		}
	}
	return p, nil
}

// Hops returns the links rows whose source (outgoing) or target (incoming) is a declaration of unit u with key.
func (p *LinkPrinter) Hops(ctx context.Context, u uint32, key model.KeyHash) ([]Hop, error) {
	tabs, err := p.g.Links(ctx, u)
	if err != nil {
		return nil, err
	}
	var hops []Hop
	seen := map[Hop]bool{}
	for _, t := range tabs {
		e := &t.Edges
		for _, out := range []bool{true, false} {
			for i := range e.Kind {
				end := e.Dst[i]
				if out {
					end = e.Src[i]
				}
				if end.Unit != 0 || !bytes.Equal(t.Keys[end.Key][:], key[:]) {
					continue
				}
				src, err := p.refName(ctx, t, e.Src[i])
				if err != nil {
					return nil, err
				}
				dst, err := p.refName(ctx, t, e.Dst[i])
				if err != nil {
					return nil, err
				}
				h := Hop{Out: out, Kind: e.Kind[i], Src: src, Dst: dst, Aux: e.Aux[i], Compl: e.Prov[i].Compl, Reason: e.Reason[i]}
				if !seen[h] {
					seen[h] = true
					hops = append(hops, h)
				}
			}
		}
	}
	return hops, nil
}

// refName prints a link ref: the declaration's unit path and name (resolved through its unit directory, or the
// external name the blob carries), then the sub-index.
func (p *LinkPrinter) refName(ctx context.Context, t *model.LinkTable, r model.LinkRef) (string, error) {
	key := t.Keys[r.Key]
	s := &t.Strings
	u := r.Unit
	base := s.At(t.Units.Path[u])
	switch t.Units.Kind[u] {
	case model.LinkUnitOpaque:
		return "opaque", nil
	case model.LinkUnitFallback:
		nd, ok, err := p.g.Node(ctx, NodeID{Kind: model.LinkUnitFallback, Key: key})
		switch {
		case err != nil:
			return "", err
		case !ok:
			return "", fmt.Errorf("%w: fallback node %x of a link ref", ErrNotFound, key[:4])
		}
		return FallbackName(nd.Basis, nd.Name, nd.Arity, key), nil
	case model.LinkUnitDispatch:
		if name, ok := p.nodeNames[key]; ok {
			return name, nil
		}
		return "", fmt.Errorf("%w: dispatch node %x of a link ref", ErrNotFound, key[:4])
	case model.LinkUnitRepo:
		sub := fmt.Sprint(r.Sub)
		if r.Sub == model.SubReceiver {
			sub = "recv"
		}
		gu, ok := p.g.UnitOfDir(base, s.At(t.Units.Config[u]), s.At(t.Units.Variant[u]), s.At(t.Units.Dir[u]))
		if !ok {
			return "", fmt.Errorf("%w: unit %s of a link ref", ErrNotFound, base)
		}
		name, ok, err := p.g.DeclName(ctx, gu, key)
		if err != nil || !ok {
			return fmt.Sprintf("%s.%x/%s", base, key[:4], sub), err
		}
		return fmt.Sprintf("%s.%s/%s", base, name, sub), nil
	case model.LinkUnitInvalid, model.LinkUnitFailed, model.LinkUnitLibrary, model.LinkUnitMissing: // named below
	}
	n := &t.Names
	for i := range n.Key {
		if n.Unit[i] == u && n.Key[i] == r.Key {
			name := base
			if recv := s.At(n.Recv[i]); recv != "" {
				name += "." + recv
			}
			return fmt.Sprintf("%s.%s/%d", name, s.At(n.Name[i]), r.Sub), nil
		}
	}
	return fmt.Sprintf("%s:%x/%d", base, key[:4], r.Sub), nil
}

// PrintLinks writes a callable's caller set, callers (through signatures), callees and hops, as -explain shows
// them after its body.
func (p *LinkPrinter) PrintLinks(ctx context.Context, out io.Writer, c CallableRow) error {
	var b strings.Builder
	n, ok := LayerNode(p.cl, c.Unit, c.Index)
	if !ok {
		return fmt.Errorf("%w: %s is not a call-layer node", ErrNotFound, c.Name)
	}
	cs, r := p.cl.Nodes.Compl[n], p.cl.Nodes.Reason[n]
	fmt.Fprintf(&b, "-- links · caller set %v", cs)
	if r.Valid() {
		fmt.Fprintf(&b, " %v", r)
	}
	b.WriteString("\n")
	for _, side := range []struct {
		label string
		calls []LayerRow
	}{{"caller", LayerCallersThrough(p.cl, n)}, {"callee", LayerRows(&p.cl.Fwd, n)}} {
		var rows []string
		for _, k := range side.calls {
			name, err := LayerName(ctx, p.g, p.cl, k.Node)
			if err != nil {
				return err
			}
			row := fmt.Sprintf("%-8s %s %v %v sites %d", side.label, name, k.Kind, k.Compl, k.Sites)
			if k.Aux&model.AuxCreation != 0 {
				row += " creation"
			}
			rows = append(rows, row)
		}
		sort.Strings(rows)
		for _, row := range rows {
			b.WriteString(row + "\n")
		}
	}
	hops, err := p.Hops(ctx, c.Unit, c.Key)
	if err != nil {
		return err
	}
	var rows []string
	for _, h := range hops {
		dir := "in "
		if h.Out {
			dir = "out"
		}
		s := fmt.Sprintf("hop %s %v %s → %s %v", dir, h.Kind, h.Src, h.Dst, h.Compl)
		if h.Reason.Valid() {
			s += " " + h.Reason.String()
		}
		if h.Kind.Family() == model.FamilyCall {
			for _, a := range []struct {
				bit  uint32
				name string
			}{{model.AuxCreation, "creation"}, {model.AuxDefer, "defer"}, {model.AuxSpawn, "spawn"}, {model.AuxIterate, "iterate"}} {
				if h.Aux&a.bit != 0 {
					s += " " + a.name
				}
			}
		}
		if h.Kind == model.EdgeVFieldWrite || h.Kind == model.EdgeVFieldRead || h.Kind == model.EdgeVGlobalWrite {
			for _, a := range []struct {
				bit  uint32
				name string
			}{{model.AuxAddress, "address"}, {model.AuxPart, "part"}, {model.AuxPartCall, "call"}} {
				if h.Aux&a.bit != 0 {
					s += " " + a.name
				}
			}
		}
		if h.Kind == model.EdgeVReceiverParam && h.Aux&model.AuxBound != 0 {
			s += " bound"
		}
		if h.Kind == model.EdgeVArgParam && h.Aux&model.AuxYield != 0 {
			s += " yield"
		}
		rows = append(rows, s)
	}
	sort.Strings(rows)
	for _, row := range rows {
		b.WriteString(row + "\n")
	}
	_, err = io.WriteString(out, b.String())
	return err
}
