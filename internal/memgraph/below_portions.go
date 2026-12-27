package memgraph

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The below run's per-unit portions (portions.go): what the run reads of each callable alone — the ops that make
// what runs below it not known, whether it synchronises, writes library memory or a shared variable, the keys its own
// writes write and the variable keys its accesses use. The run's global passes (the run summary, the closed calls
// through function values, the propagation, the condensation's key runs, the escapes and channel aliases) read the
// portions and run over the generation. A written declaration is named by its unit's name (import path,
// configuration, variant, directory) and key.

// belowPortion is one build unit's portion: its callables' own below facts, and the steps making it took.
type belowPortion struct {
	Callables []portionCallable `json:"callables,omitempty"`
	Work      int64             `json:"work"`
}

// portionCallable is one callable's own below facts.
type portionCallable struct {
	Key model.KeyHash `json:"key"` // the callable's key within its unit
	// WhyOps are its ops with no rule or opaque: what runs at each is not known for the op's value's reason (read
	// from the generation when the portion is merged: it may be a callee's)
	WhyOps   []uint32  `json:"why_ops,omitempty"`
	Store    bool      `json:"store,omitempty"`    // a store through no known pointer
	Recv     bool      `json:"recv,omitempty"`     // a channel receive: it synchronises
	Indirect []uint32  `json:"indirect,omitempty"` // its calls through a function value resolved across functions
	LibWrite bool      `json:"lib_write,omitempty"`
	Shared   bool      `json:"shared,omitempty"` // it writes a shared variable (writesShared)
	Writes   []declRef `json:"writes,omitempty"` // the declarations its own writer rows write (never a part write by a call)
	Reads    []varRef  `json:"reads,omitempty"`  // the variable keys of its partitions and objects (forwardBelow)
}

// declRef names a declaration node apart from the generation's numbering: a repository unit's by the unit's name
// (Unit; empty outside the repository), as DeclKey otherwise.
type declRef struct {
	Unit  string             `json:"unit,omitempty"`
	Ext   model.LinkUnitKind `json:"ext,omitempty"`
	Path  string             `json:"path,omitempty"`
	Key   model.KeyHash      `json:"key"`
	Sub   uint32             `json:"sub,omitempty"`
	Plane Kind               `json:"plane"`
}

// varRef is a memory variable's key.
type varRef struct {
	Kind model.PartitionKind `json:"kind"`
	Key  [16]byte            `json:"key"`
}

// belowOwn is the merged portions: per call-layer node its own facts.
type belowOwn struct {
	whyOps   map[uint32][]uint32 // callable → its ops with no rule or opaque
	store    map[uint32]bool
	recv     map[uint32]bool
	indirect map[uint32][]uint32
	libWrite map[uint32]bool
	shared   map[uint32]bool
	writes   map[uint32][]uint32 // callable → the declaration nodes it writes, ascending
	reads    [][]varKey          // per call-layer node its variable keys
	work     int64               // the steps of the portions made by this run
}

// belowPortionOf makes build unit u's portion from its callables' facts.
func (gr *Graph) belowPortionOf(callables []uint32) ([]byte, error) {
	var p belowPortion
	for _, c := range callables {
		f := gr.fns[c]
		pc := portionCallable{Key: gr.cl.Nodes.Key[c]}
		p.Work += int64(len(f.b.Ops.Kind))
		for i, k := range f.b.Ops.Kind {
			v := f.value(uint32(i))
			if a := uint32(f.b.Ops.A[i]); k == model.OpCopyMembers && (a >= uint32(len(f.b.Ops.Kind)) || f.b.Ops.Kind[a] != model.OpConstructObject) {
				pc.LibWrite = true // it writes members it does not name, of an object a caller may hold
			}
			switch {
			case gr.noRule(f, uint32(i)), k == model.OpOpaqueCall:
				pc.WhyOps = append(pc.WhyOps, uint32(i))
			case k == model.OpStore:
				pc.Store = true
			case k == model.OpChanRecv:
				pc.Recv = true
			case k == model.OpCall && gr.Flags[v]&FlagIndirect != 0:
				pc.Indirect = append(pc.Indirect, uint32(i))
			}
			gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
				p.Work++
				if !keyWriteKinds[gr.Fwd.Kind[e]] || gr.Fwd.Aux[e]&model.AuxPartCall != 0 {
					return
				}
				if d, ok := gr.Decl(gr.Fwd.To[e]); ok {
					r := declRef{Ext: d.Ext, Path: d.Path, Key: d.Key, Sub: d.Sub, Plane: d.Plane}
					if d.Unit != model.NoIndex {
						r.Unit = gr.buildUnitName(d.Unit)
					}
					pc.Writes = append(pc.Writes, r)
				}
			})
		}
		for _, end := range f.x.Library.End {
			pc.LibWrite = pc.LibWrite || end == model.EndMemory
		}
		pc.Shared = writesShared(f)
		x := f.x
		for q := range x.Partitions.Kind {
			pc.Reads = append(pc.Reads, varRef{x.Partitions.Kind[q], x.Partitions.Key[q]})
		}
		for m := range x.Objects.Kind {
			if x.Objects.KeyKind[m] != model.PartitionInvalid {
				pc.Reads = append(pc.Reads, varRef{x.Objects.KeyKind[m], x.Objects.Key[m]})
			}
		}
		p.Work += int64(len(pc.Reads))
		p.Callables = append(p.Callables, pc)
	}
	return json.Marshal(p)
}

// belowPortions settles every build unit's portion and merges them by the held nodes.
func (gr *Graph) belowPortions(ctx context.Context) (*belowOwn, error) {
	n := len(gr.cl.Nodes.Unit)
	unitOf := map[string]uint32{}
	for u := range gr.g.Manifest.Units.ImportPath {
		unitOf[gr.buildUnitName(uint32(u))] = uint32(u)
	}
	declAt := make(map[DeclKey]uint32, len(gr.decl))
	for i, d := range gr.decl {
		declAt[d] = gr.declBase + uint32(i)
	}
	own := &belowOwn{whyOps: map[uint32][]uint32{}, store: map[uint32]bool{}, recv: map[uint32]bool{}, indirect: map[uint32][]uint32{},
		libWrite: map[uint32]bool{}, shared: map[uint32]bool{}, writes: map[uint32][]uint32{}, reads: make([][]varKey, n)}
	keep := func(f *fnInfo) bool { return !f.absent && f.x != nil }
	err := gr.unitPortions(ctx, "below", keep, gr.belowPortionOf, func(u uint32, b []byte, ran bool, at func(model.KeyHash) (uint32, bool)) error {
		var p belowPortion
		if err := json.Unmarshal(b, &p); err != nil {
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
			own.whyOps[c], own.indirect[c] = pc.WhyOps, pc.Indirect
			own.store[c], own.recv[c], own.libWrite[c], own.shared[c] = pc.Store, pc.Recv, pc.LibWrite, pc.Shared
			for _, w := range pc.Writes {
				d := DeclKey{Unit: model.NoIndex, Ext: w.Ext, Path: w.Path, Key: w.Key, Sub: w.Sub, Plane: w.Plane}
				ok := true
				if w.Unit != "" {
					d.Unit, ok = unitOf[w.Unit]
				}
				k, held := declAt[d]
				if !ok || !held {
					return fmt.Errorf("it names declaration %x of %s the generation does not hold", w.Key[:], w.Unit)
				}
				own.writes[c] = append(own.writes[c], k)
			}
			sortU32(own.writes[c])
			own.writes[c] = dedupSorted(own.writes[c])
			for _, r := range pc.Reads {
				own.reads[c] = append(own.reads[c], varKey{r.Kind, r.Key})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return own, nil
}
