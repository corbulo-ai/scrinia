package memgraph

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/corbulo-ai/scrinia/internal/capacity"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The persisted-data run's per-unit portions (portions.go): what the run reads of each callable alone — the calls
// its effect rows make store calls, its other calls (whose callee's store rules are read when the portions are merged:
// a dispatch node's interface and the library types converted to it are the generation's), and whether it has a call
// running a chain-built statement or a key-value store's call.

// persistPortion is one build unit's portion: its callables' own persisted-data facts (the callables with none
// omitted), and the steps making it took.
type persistPortion struct {
	Callables []persistCallable `json:"callables,omitempty"`
	Work      int64             `json:"work"`
}

// persistCallable is one callable's own persisted-data facts.
type persistCallable struct {
	Key      model.KeyHash      `json:"key"`             // the callable's key within its unit
	Calls    []portionStoreCall `json:"calls,omitempty"` // the store calls its effect rows make, in op order
	Others   []model.OpIx       `json:"others,omitempty"`
	Chains   bool               `json:"chains,omitempty"`    // a call runs a statement built by a chain (EffectBuildRun)
	KeyValue bool               `json:"key_value,omitempty"` // a call of a key-value store (EffectStore, deriving no key space)
	// Documents: a call of a document store (EffectDocuments)
	Documents bool `json:"documents,omitempty"`
}

// portionStoreCall is a storeCall as a portion holds it.
type portionStoreCall struct {
	Op     model.OpIx  `json:"op"`
	Query  uint32      `json:"query"`
	Params [][2]uint32 `json:"params,omitempty"` // slot, element
	Tx     uint32      `json:"tx"`
	Table  uint32      `json:"table"`
	Fields uint32      `json:"fields"`
	Rows   uint32      `json:"rows"`
}

// persistOwn is the merged portions: per callable node its own facts.
type persistOwn struct {
	calls  map[uint32][]storeCall
	others map[uint32][]model.OpIx
	chains map[uint32]bool
	kv     map[uint32]bool
	docs   map[uint32]bool
	work   int64 // the steps of the portions made by this run
}

// persistPortionOf makes the portion of a build unit's callables.
func (gr *Graph) persistPortionOf(callables []uint32) ([]byte, error) {
	var p persistPortion
	for _, c := range callables {
		f := gr.fns[c]
		p.Work += int64(len(f.b.Ops.Kind) + len(f.x.Effects.Call))
		calls, others := effectStoreCalls(f)
		pc := persistCallable{Key: gr.cl.Nodes.Key[c], Others: others}
		for _, sc := range calls {
			ps := portionStoreCall{Op: sc.op, Query: sc.query, Tx: sc.txOperand, Table: sc.table, Fields: sc.fields, Rows: sc.rows}
			for _, pa := range sc.params {
				ps.Params = append(ps.Params, [2]uint32{pa.slot, pa.elem})
			}
			pc.Calls = append(pc.Calls, ps)
		}
		for _, rs := range chainRoles(f) {
			if _, ok := roleAt(rs, model.EffectBuildRun); ok {
				pc.Chains = true
			}
			_, st := roleAt(rs, model.EffectStore)
			_, derive := roleAt(rs, model.EffectTable)
			pc.KeyValue = pc.KeyValue || st && !derive
		}
		does, _ := documentCalls(f)
		pc.Documents = len(does) > 0
		if len(pc.Calls) == 0 && len(pc.Others) == 0 && !pc.Chains && !pc.KeyValue && !pc.Documents {
			continue
		}
		p.Callables = append(p.Callables, pc)
	}
	return json.Marshal(p)
}

// persistPortions settles every build unit's portion and merges them by the held nodes, what it merged charged to
// held as each portion is read (the decoded portion's tables, which the merged ones keep, and their entries).
func (gr *Graph) persistPortions(ctx context.Context, held *runCharge) (*persistOwn, error) {
	own := &persistOwn{calls: map[uint32][]storeCall{}, others: map[uint32][]model.OpIx{}, chains: map[uint32]bool{}, kv: map[uint32]bool{}, docs: map[uint32]bool{}}
	keep := func(f *fnInfo) bool { return !f.absent }
	err := gr.unitPortions(ctx, "persist", keep, gr.persistPortionOf, func(_ uint32, b []byte, ran bool, at func(model.KeyHash) (uint32, bool)) error {
		var p persistPortion
		if err := json.Unmarshal(b, &p); err != nil {
			return err
		}
		if err := held.set(held.charged + heapBytes(p) + int64(4*len(p.Callables))*capacity.SlotOf[uint32, []storeCall]()); err != nil {
			return err
		}
		if ran {
			own.work += p.Work
		}
		for _, pc := range p.Callables {
			c, ok := at(pc.Key)
			if !ok {
				return fmt.Errorf("it names callable %x the generation does not hold", pc.Key[:])
			}
			for _, ps := range pc.Calls {
				sc := storeCall{op: ps.Op, query: ps.Query, txOperand: ps.Tx, table: ps.Table, fields: ps.Fields, rows: ps.Rows}
				for _, pa := range ps.Params {
					sc.params = append(sc.params, paramRef{slot: pa[0], elem: pa[1]})
				}
				own.calls[c] = append(own.calls[c], sc)
			}
			own.others[c], own.chains[c], own.kv[c], own.docs[c] = pc.Others, pc.Chains, pc.KeyValue, pc.Documents
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return own, nil
}
