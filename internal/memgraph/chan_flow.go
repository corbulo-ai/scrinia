package memgraph

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The below run's channel alias decision and the sync run's closer decisions read each channel op's channel from the
// generation's value-flow record (model.ValueFlowRecord), the one relation every reader
// of value resolution reads: per send, receive, range over and close of a channel the makes it may be (its roots),
// closed or Open with the reason; per make, whether code outside the repository may hold it (ChanEsc*). A channel
// outside code holds reached it as a value the run followed, so the makes it may be are those the record says
// escape: a call into code without facts is no op the readers follow themselves.

// flowChanUses are the channel ops of the held generation the value-flow record rec states (made on this load's
// generation), of a kind in ops, among candidates (chanCandidates' ops of each callable), each with its channel's origin; and per make outside code may hold, an origin of
// that make alone (outside). An op the record has no row for (its callable's facts not followed) is open (NotBuilt).
func (gr *Graph) flowChanUses(rec *model.ValueFlowRecord, reader string, ops map[model.OpKind]bool,
	candidates func(c uint32, f *fnInfo) []uint32) (uses []chanUse, outside []*chanOrigin, err error) {
	if rec == nil || rec.Head.Absent != model.ReasonInvalid {
		return nil, nil, flowAbsent(rec, reader)
	}
	node := func(fn uint32, op model.OpIx) (uint32, error) {
		if int(fn) >= len(gr.fns) || gr.fns[fn] == nil || uint32(op) >= gr.fns[fn].n[0] {
			return 0, fmt.Errorf("memgraph: the value-flow record names op %d of callable %d, which this load does not hold", op, fn)
		}
		return gr.fns[fn].value(uint32(op)), nil
	}
	row := map[uint32]int{}
	for i, k := range rec.SiteKind {
		if k != model.ValueSiteChannel {
			continue
		}
		s, err := node(rec.SiteFn[i], rec.SiteOp[i])
		if err != nil {
			return nil, nil, err
		}
		row[s] = i
	}
	for c := range gr.fns {
		f := gr.fns[c]
		if f == nil || f.absent {
			continue
		}
		for _, i := range candidates(uint32(c), f) {
			k := f.b.Ops.Kind[i]
			if !ops[k] {
				continue
			}
			if _, ok := model.ChanOperand(&f.b.Ops, int(i)); !ok {
				continue // an element of an iteration over no channel
			}
			o := &chanOrigin{roots: map[uint32]bool{}}
			x, ok := row[f.value(i)]
			if !ok {
				o.openWith(model.ReasonNotBuilt) // no value-flow row: the op's channel was not followed
				uses = append(uses, chanUse{node: f.value(i), kind: k, o: o})
				continue
			}
			if set := rec.SiteSet[x]; set != model.NoIndex {
				sp := rec.Sets[set]
				for j := sp.Off; j < sp.Off+sp.N; j++ {
					m, err := node(rec.MemberFn[j], rec.MemberOp[j])
					if err != nil {
						return nil, nil, err
					}
					o.roots[m] = true
				}
			}
			if why := rec.SiteWhy[x]; why != model.ReasonInvalid {
				o.openWith(why)
			}
			o.perDecl = rec.SitePerDecl[x] == 1
			uses = append(uses, chanUse{node: f.value(i), kind: k, o: o})
		}
	}
	for i, fn := range rec.ChanEscFn {
		m, err := node(fn, rec.ChanEscOp[i])
		if err != nil {
			return nil, nil, err
		}
		o := &chanOrigin{roots: map[uint32]bool{m: true}, esc: rec.ChanEscWhy[i]}
		outside = append(outside, o)
	}
	return uses, outside, nil
}
