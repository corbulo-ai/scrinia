package memgraph

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// ChanCover is how a value-flow record's channel answer covers a below record's channel alias decision (below's
// chan-origins, belowrun_chan.go): per elements node, the sends and receives through a copy the below record names
// are ops that may use one of the node's channels. The value-flow record covers such an op when its channel set
// shares a make with those of the ops link names at the node, or either is Open. An op it does not cover (both
// closed, no make shared) is a miss: a soundness bug of the value-flow answer.
type ChanCover struct {
	Elems, BelowClosed, FlowClosed int      // elements nodes the below record decides; closed by below; closed by the flow
	Aliases                        int      // sends and receives through a copy the below record names
	Shared, OpOpen, NodeOpen       int      // covered by a make shared, by the op's set Open, by the node's ops' sets Open
	Misses                         []string // the ops not covered: "<callable>:<line> op <op> at elements of <callable>:<line>"
	Extra                          int      // closed ops sharing a make with a node below closed, not named by link or below
}

// ValueFlowChanCover states r's channel answer against below record b's channel alias decision, on gr (the load that
// made r).
func (gr *Graph) ValueFlowChanCover(ctx context.Context, r *model.ValueFlowRecord, b *model.BelowRecord) (ChanCover, error) {
	var cv ChanCover
	type op = [2]uint32
	site := map[op]int{}
	byMake := map[op][]int{}
	members := func(i int) []op {
		s := r.SiteSet[i]
		if s == model.NoIndex {
			return nil
		}
		sp := r.Sets[s]
		out := make([]op, 0, sp.N)
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			out = append(out, op{r.MemberFn[j], uint32(r.MemberOp[j])})
		}
		return out
	}
	for i, k := range r.SiteKind {
		if k != model.ValueSiteChannel {
			continue
		}
		site[op{r.SiteFn[i], uint32(r.SiteOp[i])}] = i
		if r.SiteWhy[i] == model.ReasonInvalid {
			for _, m := range members(i) {
				byMake[m] = append(byMake[m], i)
			}
		}
	}
	name := func(o op) (string, error) {
		if int(o[0]) >= len(gr.fns) || gr.fns[o[0]] == nil {
			return fmt.Sprintf("callable %d op %d", o[0], o[1]), nil
		}
		_, _, n, err := gr.callableNames(ctx, o[0])
		if err != nil {
			return "", err
		}
		t, err := gr.lineTableOf(ctx, o[0])
		if err != nil {
			return "", err
		}
		line, _ := lineCol(t.starts, t.origin+gr.fns[o[0]].b.Ops.Site[o[1]].Start)
		return fmt.Sprintf("%s:%d op %d", n, line, o[1]), nil
	}
	if b == nil || b.Head.Absent != model.ReasonInvalid {
		return cv, nil
	}
	for i := range b.ChanElems.Spans {
		e, err := gr.NodeOf(b.ChanElems.At(model.StrIx(i)))
		if err != nil || gr.Kinds[e] != KindElems {
			continue
		}
		cv.Elems++
		if b.ChanOpen[i] == model.ReasonInvalid {
			cv.BelowClosed++
		}
		var named []op
		gr.Fwd.Edges(e, graphaccess.FamLink, func(x uint32) {
			if gr.Fwd.Kind[x] == model.EdgeVChanRecv {
				named = append(named, op{gr.Owner[gr.Fwd.To[x]], gr.Local(gr.Fwd.To[x])})
			}
		})
		gr.Rev.Edges(e, graphaccess.FamLink, func(x uint32) {
			if gr.Rev.Kind[x] == model.EdgeVChanSend {
				named = append(named, op{gr.Owner[gr.Rev.To[x]], gr.Local(gr.Rev.To[x])})
			}
		})
		makes := map[op]bool{}
		open := false
		for _, o := range named {
			j, ok := site[o]
			if !ok || r.SiteWhy[j] != model.ReasonInvalid {
				open = true
				continue
			}
			for _, m := range members(j) {
				makes[m] = true
			}
		}
		if !open {
			cv.FlowClosed++
		}
		listed := map[op]bool{}
		for _, o := range named {
			listed[o] = true
		}
		check := func(o op) error {
			listed[o] = true
			cv.Aliases++
			j, ok := site[o]
			switch {
			case ok && r.SiteWhy[j] != model.ReasonInvalid:
				cv.OpOpen++
			case open:
				cv.NodeOpen++
			case ok && slices.ContainsFunc(members(j), func(m op) bool { return makes[m] }):
				cv.Shared++
			default:
				at, err := name(o)
				if err != nil {
					return err
				}
				var of string
				if len(named) > 0 {
					if of, err = name(named[0]); err != nil {
						return err
					}
				}
				// the makes each side can be, so a reader can tell a flow the run lacks from below's wider roots
				var own, theirs []string
				if ok {
					for _, m := range members(j) {
						n, err := name(m)
						if err != nil {
							return err
						}
						own = append(own, n)
					}
				}
				for _, m := range slices.SortedFunc(maps.Keys(makes), func(a, b op) int {
					if a[0] != b[0] {
						return int(a[0]) - int(b[0])
					}
					return int(a[1]) - int(b[1])
				}) {
					n, err := name(m)
					if err != nil {
						return err
					}
					theirs = append(theirs, n)
				}
				cv.Misses = append(cv.Misses, fmt.Sprintf("%s at the elements of %s: the op's makes %v, the node's %v", at, of, own, theirs))
			}
			return nil
		}
		for _, sp := range []struct {
			s         model.Span
			fns, opsx []uint32
		}{{b.ChanRecvs[i], b.ChanRecvNode, b.ChanRecvOp}, {b.ChanSends[i], b.ChanSendNode, b.ChanSendOp}} {
			for k := sp.s.Off; k < sp.s.Off+sp.s.N; k++ {
				if err := check(op{sp.fns[k], sp.opsx[k]}); err != nil {
					return cv, err
				}
			}
		}
		if b.ChanOpen[i] != model.ReasonInvalid || open {
			continue
		}
		extra := map[op]bool{}
		for m := range makes {
			for _, j := range byMake[m] {
				if o := (op{r.SiteFn[j], uint32(r.SiteOp[j])}); !listed[o] {
					extra[o] = true
				}
			}
		}
		cv.Extra += len(extra)
	}
	return cv, nil
}

// String states c in one line, then its misses one per line.
func (c ChanCover) String() string {
	s := fmt.Sprintf("channel aliases of the stored below record: elements nodes %d (closed by below %d, by the flow %d), "+
		"aliases %d: covered by a shared make %d, by the op Open %d, by the node Open %d; missed %d; closed ops sharing a "+
		"make with a node below closed and naming neither %d", c.Elems, c.BelowClosed, c.FlowClosed, c.Aliases, c.Shared,
		c.OpOpen, c.NodeOpen, len(c.Misses), c.Extra)
	for _, m := range c.Misses {
		s += "\n  miss: " + m
	}
	return s
}
