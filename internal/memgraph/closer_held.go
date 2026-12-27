package memgraph

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The held closer run (SyncRun, stored at publication as model.SyncRecord): per channel send the held
// attribute closer — closed (a close of a channel it may send on is reachable), never_closed (none is: SendOnClosed
// is no value of its mayPanic attribute) or unknown (with closerOpen, why it is not known). A send the record names no
// row of is unknown: closerOpen the run's failure when it failed at publication, else NotBuilt (a generation
// published before the run, a load made before it is stored).

// Closer values.
const (
	closerClosed  = "closed"
	closerNever   = "never_closed"
	closerUnknown = "unknown"
)

func init() {
	registerAttrs(
		&heldAttr{Name: "closer", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if gr.Op[n] != model.OpChanSend {
				return
			}
			s := gr.closerOf(n)
			switch {
			case s.why != model.ReasonInvalid:
				visit(closerUnknown)
			case s.closed:
				visit(closerClosed)
			default:
				visit(closerNever)
			}
		}},
		&heldAttr{Name: "closerOpen", Carriers: kinds(KindValue), Vocab: enumVocab(model.ReasonValues()),
			Valid: func(v uint32) bool { return model.Reason(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Op[n] != model.OpChanSend {
					return
				}
				if why := gr.closerOf(n).why; why != model.ReasonInvalid {
					visit(uint32(why))
				}
			}},
	)
}

// closerSend is one send's closer: whether a close is reachable, else why its closer is not known (ReasonInvalid:
// no close of its channel exists).
type closerSend struct {
	closed bool
	why    model.Reason
}

// closerHeld is the generation's sync run (or, for a generation published before it, its closer run) as the load
// holds it.
type closerHeld struct {
	rec *model.SyncRecord // nil when the generation has none (or the run failed: absent)
	// legacy is the closer record of a generation published before the sync run (nil otherwise): its closer answers
	// are read from it; its events, held locks and objects are not computed (syncOpen)
	legacy *model.CloserRecord
	// absent is why the run failed at publication (detail: what failed); ReasonInvalid when it did not
	absent model.Reason
	detail string
	// lacks is, on a record the run made without an input record, that input's Absent reason (model.SyncHead.Lacks): an answer reading what the record builds carries it (runAbsences); ReasonInvalid when it lacks none
	lacks model.Reason
	sends map[uint32]closerSend
	// eventOpen are the event ops whose objects the record does not know, with why (sync_held.go)
	eventOpen map[uint32][]string
}

// loadCloser holds the generation's closer run, if it has one (none until publication stores it). A run that failed
// at publication is held as no run, its reason kept.
func (gr *Graph) loadCloser(ctx context.Context) error {
	rec, ok, err := gr.g.Sync(ctx, SyncCode())
	if err != nil {
		return err
	}
	if rec != nil && rec.Head.Absent != model.ReasonInvalid {
		gr.closer.absent, gr.closer.detail, rec = rec.Head.Absent, rec.Strings.At(0), nil
	}
	if rec != nil {
		gr.closer.lacks = rec.Head.Lacks
	}
	gr.closer.rec = rec
	if ok {
		return nil
	}
	// a generation published before the sync run: its closer record, read only
	old, _, err := gr.g.Closer(ctx, SyncCode())
	if err != nil {
		return err
	}
	if old != nil && old.Head.Absent != model.ReasonInvalid {
		gr.closer.absent, gr.closer.detail, old = old.Head.Absent, old.Strings.At(0), nil
	}
	gr.closer.legacy = old
	return nil
}

// holdCloser maps the held record's rows onto the sends' nodes. A row naming a callable the load does not hold (a
// per-scope load) is not held; one naming an op its callable does not have as a send fails the load (it was
// computed from other facts).
func (gr *Graph) holdCloser() error {
	gr.closer.sends = map[uint32]closerSend{}
	var fns []uint32
	var ops []model.OpIx
	var closed []uint8
	var why []model.Reason
	switch r, l := gr.closer.rec, gr.closer.legacy; {
	case r != nil:
		fns, ops, closed, why = r.SendFn, r.SendOp, r.Closed, r.Why
	case l != nil:
		fns, ops, closed, why = l.SendFn, l.SendOp, l.Closed, l.Why
	}
	for i := range fns {
		c, op := fns[i], ops[i]
		if int(c) >= len(gr.fns) {
			return fmt.Errorf("%w: the closer record names call-layer node %d of %d", store.ErrCorrupt, c, len(gr.fns))
		}
		f := gr.fns[c]
		if f == nil {
			continue
		}
		if int(op) >= len(f.b.Ops.Kind) || f.b.Ops.Kind[op] != model.OpChanSend {
			return fmt.Errorf("%w: the closer record names op %d of %s, which is no send", store.ErrCorrupt, op, gr.NodeID(c))
		}
		gr.closer.sends[f.value(uint32(op))] = closerSend{closed: closed[i] == 1, why: why[i]}
	}
	return nil
}

// closerOf is send n's held closer.
func (gr *Graph) closerOf(n uint32) closerSend {
	if s, ok := gr.closer.sends[n]; ok {
		return s
	}
	if gr.closer.absent != model.ReasonInvalid {
		return closerSend{why: gr.closer.absent}
	}
	return closerSend{why: model.ReasonNotBuilt}
}

// neverClosed reports whether the closer record says no close of send n's channel exists.
func (gr *Graph) neverClosed(n uint32) bool {
	s := gr.closerOf(n)
	return !s.closed && s.why == model.ReasonInvalid
}
