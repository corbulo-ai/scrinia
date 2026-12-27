package memgraph

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The network run's per-unit portions (portions.go): what the run reads of each callable alone — its client
// calls (clientCalls), its calls naming a topic or a pattern (topicCalls), its call-site state calls (siteCalls) and
// its keyed wiring rows (a provision or an injection). The requests, routes, payloads and topic matches they start are
// asked over the generation when the portions are merged.

// networkPortion is one build unit's portion: its callables' own network facts (the callables with none omitted), and
// the steps making it took.
type networkPortion struct {
	Callables []networkCallable `json:"callables,omitempty"`
	Work      int64             `json:"work"`
}

// networkCallable is one callable's own network facts.
type networkCallable struct {
	Key    model.KeyHash      `json:"key"` // the callable's key within its unit
	Client []model.OpIx       `json:"client,omitempty"`
	Topic  []portionTopicCall `json:"topic,omitempty"`
	Site   []model.OpIx       `json:"site,omitempty"`
	// Keyed are its keyed wiring rows; KeyedCols whether its wiring has the keyed columns (a generation stored before
	// them has no keyed item the payloads read)
	Keyed     []uint32 `json:"keyed,omitempty"`
	KeyedCols bool     `json:"keyed_cols,omitempty"`
}

// portionTopicCall is a topicCallRows as a portion holds it.
type portionTopicCall struct {
	Op      model.OpIx        `json:"op"`
	Slots   [][2]uint32       `json:"slots,omitempty"` // slot, field
	Publish bool              `json:"publish,omitempty"`
	Form    topicForm         `json:"form,omitempty"`
	ByPath  bool              `json:"by_path,omitempty"`
	Named   model.EffectRole  `json:"named,omitempty"`
	FW      model.FrameworkID `json:"fw,omitempty"`
	FWSet   bool              `json:"fw_set,omitempty"`
}

// networkOwn is the merged portions: per callable node its own facts.
type networkOwn struct {
	client    map[uint32][]model.OpIx
	topic     map[uint32][]topicCallRows
	site      map[uint32][]model.OpIx
	keyed     map[uint32][]uint32
	keyedCols map[uint32]bool
	clients   int   // the client calls in all
	topics    int   // the topic calls, call-site state calls and keyed rows in all
	work      int64 // the steps of the portions made by this run
}

// networkPortionOf makes the portion of a build unit's callables.
func (gr *Graph) networkPortionOf(callables []uint32) ([]byte, error) {
	var p networkPortion
	for _, c := range callables {
		f := gr.fns[c]
		p.Work += 1 + int64(len(f.x.Effects.Call)+len(f.x.Library.Call)+len(f.x.Wiring.Kind)) // the callable and the rows read
		nc := networkCallable{Key: gr.cl.Nodes.Key[c], Client: clientCalls(f), Site: siteCalls(f), KeyedCols: len(f.x.Wiring.KeyOp) == len(f.x.Wiring.Op)}
		for _, tc := range topicCalls(f) {
			pt := portionTopicCall{Op: tc.op, Publish: tc.publish, Form: tc.form, ByPath: tc.byPath, Named: tc.named, FW: tc.fw, FWSet: tc.fwSet}
			for _, s := range tc.slots {
				pt.Slots = append(pt.Slots, [2]uint32{s.slot, uint32(s.field)})
			}
			nc.Topic = append(nc.Topic, pt)
		}
		for r, k := range f.x.Wiring.Kind {
			if k == model.ItemProvide || k == model.ItemInject {
				nc.Keyed = append(nc.Keyed, uint32(r))
			}
		}
		if len(nc.Client) == 0 && len(nc.Topic) == 0 && len(nc.Site) == 0 && len(nc.Keyed) == 0 {
			continue
		}
		p.Callables = append(p.Callables, nc)
	}
	return json.Marshal(p)
}

// networkOwnOf is the merged network portions of the held generation, settled once per UsePortions.
func (gr *Graph) networkOwnOf(ctx context.Context) (*networkOwn, error) {
	if gr.netOwn != nil {
		return gr.netOwn, nil
	}
	own := &networkOwn{client: map[uint32][]model.OpIx{}, topic: map[uint32][]topicCallRows{}, site: map[uint32][]model.OpIx{},
		keyed: map[uint32][]uint32{}, keyedCols: map[uint32]bool{}}
	keep := func(f *fnInfo) bool { return !f.absent && f.x != nil }
	err := gr.unitPortions(ctx, "network", keep, gr.networkPortionOf, func(_ uint32, b []byte, ran bool, at func(model.KeyHash) (uint32, bool)) error {
		var p networkPortion
		if err := json.Unmarshal(b, &p); err != nil {
			return err
		}
		if ran {
			own.work += p.Work
		}
		for _, nc := range p.Callables {
			c, ok := at(nc.Key)
			if !ok {
				return fmt.Errorf("it names callable %x the generation does not hold", nc.Key[:])
			}
			own.client[c], own.site[c], own.keyed[c], own.keyedCols[c] = nc.Client, nc.Site, nc.Keyed, nc.KeyedCols
			for _, pt := range nc.Topic {
				tc := topicCallRows{op: pt.Op, publish: pt.Publish, form: pt.Form, byPath: pt.ByPath, named: pt.Named, fw: pt.FW, fwSet: pt.FWSet}
				for _, s := range pt.Slots {
					tc.slots = append(tc.slots, topicSlot{slot: s[0], field: model.StrIx(s[1])})
				}
				own.topic[c] = append(own.topic[c], tc)
			}
			own.clients += len(nc.Client)
			own.topics += len(nc.Topic) + len(nc.Site) + len(nc.Keyed)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	gr.netOwn = own
	return own, nil
}

// NetworkCalls are the held generation's client calls (clientCalls of every callable it holds facts of: the calls
// NetworkRun reads; with none its record is the empty record, whatever the generation routes) and its topic calls,
// call-site state calls and keyed wiring rows (what PubSubPayloads reads), from the network portions; and the steps of
// the portions made by this run.
func (gr *Graph) NetworkCalls(ctx context.Context) (clients, topics int, work int64, err error) {
	own, err := gr.networkOwnOf(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	return own.clients, own.topics, own.work, nil
}
