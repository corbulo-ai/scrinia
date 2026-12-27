package memgraph

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The sync run's per-unit portions (portions.go): what the run reads of each callable alone — its sends (the
// send rows) and the ops whose channels the closer decisions read (chanCandidates of closerChanOps: its sends and
// closes). The channels (the value-flow record), the event objects and the held-lock fixed point are read over the
// generation when the portions are merged.

// syncPortion is one build unit's portion: its callables' own sync facts (the callables with none omitted), and the
// steps making it took.
type syncPortion struct {
	Callables []syncCallable `json:"callables,omitempty"`
	Work      int64          `json:"work"`
}

// syncCallable is one callable's own sync facts.
type syncCallable struct {
	Key   model.KeyHash `json:"key"` // the callable's key within its unit
	Sends []uint32      `json:"sends,omitempty"`
	Chans []uint32      `json:"chans,omitempty"`
}

// syncOwn is the merged portions: per callable node its own facts.
type syncOwn struct {
	sends map[uint32][]uint32
	chans map[uint32][]uint32
	work  int64 // the steps of the portions made by this run
}

// syncPortionOf makes the portion of a build unit's callables.
func (gr *Graph) syncPortionOf(callables []uint32) ([]byte, error) {
	var p syncPortion
	for _, c := range callables {
		f := gr.fns[c]
		p.Work += 1 + int64(len(f.b.Ops.Kind)) // the callable and its ops
		sc := syncCallable{Key: gr.cl.Nodes.Key[c], Chans: chanCandidates(f, closerChanOps)}
		for i, k := range f.b.Ops.Kind {
			if k == model.OpChanSend {
				sc.Sends = append(sc.Sends, uint32(i))
			}
		}
		if len(sc.Sends) == 0 && len(sc.Chans) == 0 {
			continue
		}
		p.Callables = append(p.Callables, sc)
	}
	return json.Marshal(p)
}

// syncPortions settles every build unit's portion and merges them by the held nodes.
func (gr *Graph) syncPortions(ctx context.Context) (*syncOwn, error) {
	own := &syncOwn{sends: map[uint32][]uint32{}, chans: map[uint32][]uint32{}}
	keep := func(f *fnInfo) bool { return !f.absent }
	err := gr.unitPortions(ctx, "sync", keep, gr.syncPortionOf, func(_ uint32, b []byte, ran bool, at func(model.KeyHash) (uint32, bool)) error {
		var p syncPortion
		if err := json.Unmarshal(b, &p); err != nil {
			return err
		}
		if ran {
			own.work += p.Work
		}
		for _, sc := range p.Callables {
			c, ok := at(sc.Key)
			if !ok {
				return fmt.Errorf("it names callable %x the generation does not hold", sc.Key[:])
			}
			own.sends[c], own.chans[c] = sc.Sends, sc.Chans
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return own, nil
}
