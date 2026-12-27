package memgraph

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// BelowSiteLines states below record r's answers by name, made on gr (the load that made it), one line each
// (tab-separated), sorted: per call through a function value resolved across functions, "call", where it is
// (<callable>:<line>), closed or open, and the callables it runs (comma-separated); per callable with facts whose
// below is not known, "unknown", the callable and the reason; per channel's elements node the record decides, "chan",
// the node, why it is open (Invalid: closed), and the receives and sends through a copy (<callable>:<line>, each
// comma-separated). Two builds' records of one generation are compared on these lines.
func BelowSiteLines(ctx context.Context, gr *Graph, r *model.BelowRecord) ([]string, error) {
	name := func(c uint32) (string, error) {
		if gr.cl.Nodes.Unit[c] == model.NoIndex {
			return store.ExternalName(gr.cl, c), nil
		}
		_, _, n, err := gr.callableNames(ctx, c)
		return n, err
	}
	closed := map[uint32][]uint32{}
	for i, c := range r.ValueNode {
		sp := r.ValueCalls[i]
		closed[gr.fns[c].value(r.ValueOp[i])] = r.ValueCallee[sp.Off : sp.Off+sp.N]
	}
	var out []string
	for c, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		var t *lineTable
		for i, k := range f.b.Ops.Kind {
			v := f.value(uint32(i))
			if k != model.OpCall || gr.Flags[v]&FlagIndirect == 0 {
				continue
			}
			if t == nil {
				var err error
				if t, err = gr.lineTableOf(ctx, uint32(c)); err != nil {
					return nil, err
				}
			}
			n, err := name(uint32(c))
			if err != nil {
				return nil, err
			}
			line, _ := lineCol(t.starts, t.origin+f.b.Ops.Site[i].Start)
			state, names := "open", []string{}
			if ts, ok := closed[v]; ok {
				state = "closed"
				for _, x := range ts {
					tn, err := name(x)
					if err != nil {
						return nil, err
					}
					names = append(names, tn)
				}
			}
			out = append(out, fmt.Sprintf("call\t%s:%d\t%s\t%s", n, line, state, strings.Join(names, ",")))
		}
		if why := r.Unknown[c]; why != model.ReasonInvalid {
			n, err := name(uint32(c))
			if err != nil {
				return nil, err
			}
			out = append(out, fmt.Sprintf("unknown\t%s\t%s", n, why))
		}
	}
	at := func(c uint32, op model.OpIx) (string, error) {
		n, err := name(c)
		if err != nil {
			return "", err
		}
		t, err := gr.lineTableOf(ctx, c)
		if err != nil {
			return "", err
		}
		line, _ := lineCol(t.starts, t.origin+gr.fns[c].b.Ops.Site[op].Start)
		return fmt.Sprintf("%s:%d", n, line), nil
	}
	ops := func(fns, opx []uint32, sp model.Span) (string, error) {
		var names []string
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			a, err := at(fns[k], model.OpIx(opx[k]))
			if err != nil {
				return "", err
			}
			names = append(names, a)
		}
		slices.Sort(names)
		return strings.Join(names, ","), nil
	}
	for i := range r.ChanElems.Spans {
		recvs, err := ops(r.ChanRecvNode, r.ChanRecvOp, r.ChanRecvs[i])
		if err != nil {
			return nil, err
		}
		sends, err := ops(r.ChanSendNode, r.ChanSendOp, r.ChanSends[i])
		if err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("chan\t%s\t%s\trecvs=%s\tsends=%s", r.ChanElems.At(model.StrIx(i)), r.ChanOpen[i], recvs, sends))
	}
	slices.Sort(out)
	return out, nil
}

// SyncSiteLines states sync record r's closer decisions and held locks by name, made on gr (the load that made it), one
// line each (tab-separated), sorted: "send", where it is (<callable>:<line>), closed or open, and why its closer is not
// known (Invalid: no close of its channel exists); "held", an access holding locks and its locks; "entry", a function
// holding locks at entry and its locks (each lock: anchor/position/field key@where it is taken). Two builds' records of one generation are compared on these lines.
func SyncSiteLines(ctx context.Context, gr *Graph, r *model.SyncRecord) ([]string, error) {
	var out []string
	for i, c := range r.SendFn {
		_, _, n, err := gr.callableNames(ctx, c)
		if err != nil {
			return nil, err
		}
		t, err := gr.lineTableOf(ctx, c)
		if err != nil {
			return nil, err
		}
		line, _ := lineCol(t.starts, t.origin+gr.fns[c].b.Ops.Site[r.SendOp[i]].Start)
		state := "open"
		if r.Closed[i] == 1 {
			state = "closed"
		}
		out = append(out, fmt.Sprintf("send\t%s:%d\t%s\t%s", n, line, state, r.Why[i]))
	}
	at := func(c uint32, op model.OpIx) (string, error) {
		_, _, n, err := gr.callableNames(ctx, c)
		if err != nil {
			return "", err
		}
		t, err := gr.lineTableOf(ctx, c)
		if err != nil {
			return "", err
		}
		line, _ := lineCol(t.starts, t.origin+gr.fns[c].b.Ops.Site[op].Start)
		return fmt.Sprintf("%s:%d", n, line), nil
	}
	items := func(sp model.Span) (string, error) {
		var is []string
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			taken, err := at(r.ItemTakenFn[j], r.ItemTakenOp[j])
			if err != nil {
				return "", err
			}
			is = append(is, fmt.Sprintf("%s/%d/%x@%s", r.ItemAnchor[j], int32(r.ItemPos[j]), r.ItemKey[j][:4], taken))
		}
		slices.Sort(is)
		return strings.Join(is, ","), nil
	}
	for i, c := range r.HeldFn {
		where, err := at(c, r.HeldOp[i])
		if err != nil {
			return nil, err
		}
		is, err := items(r.HeldItems[i])
		if err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("held\t%s\t%s", where, is))
	}
	for i, c := range r.EntryFn {
		_, _, n, err := gr.callableNames(ctx, c)
		if err != nil {
			return nil, err
		}
		is, err := items(r.EntryItems[i])
		if err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("entry\t%s\t%s", n, is))
	}
	slices.Sort(out)
	return out, nil
}
