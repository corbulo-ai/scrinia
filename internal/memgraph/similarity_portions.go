package memgraph

import (
	"cmp"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/model"
	irun "github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/similar"
)

// The similarity run's per-unit portions: a build unit's facts (similar.Collect: its member callables'
// signatures and expression shape candidates) are a portion the caller stores under a key of the unit's stored
// inputs and its member callables, so an edit of one unit collects that unit again and every other unit's facts are
// reused. What a unit's facts read beyond its own inputs is the alias declarations its named types resolve to (in
// other units): the portion records each alias it asked and the answer's identity (the declaring unit's name and
// stored inputs, the target row, the reason), and a stored portion is reused only while every recorded answer is
// still the same (SimilarityPortionSettle.Settle's holds).

// SimilarityPortionSettle is how the similarity run reads and stores its portions: Peek reads build unit u's stored
// portion, if any, under the key of the unit's inputs and members (its member callables' keys); Settle settles it as
// a sub-unit under that key: reused while holds reports it holds, else mk's output (stored). ran reports whether mk
// ran.
type SimilarityPortionSettle struct {
	Peek   func(u uint32, members []byte) (out []byte, ok bool, err error)
	Settle func(u uint32, members []byte, holds func(out []byte) (bool, error), mk func() ([]byte, error)) (out []byte, ran bool, err error)
}

// UseSimilarityPortions has the similarity run reuse its per-unit portions through p (nil: every unit is collected,
// nothing is stored), until UseSimilarityPortions(nil).
func (gr *Graph) UseSimilarityPortions(p *SimilarityPortionSettle) { gr.simSettle = p }

// simPortion is a stored portion: the unit's facts (similar.EncodeFacts) and the aliases they read.
type simPortion struct {
	Facts   json.RawMessage `json:"facts"`
	Aliases []aliasDep      `json:"aliases,omitempty"`
}

// aliasDep is one alias identity a unit's facts asked and its answer's identity (aliasIdentity).
type aliasDep struct {
	Pkg    string `json:"pkg"`
	Recv   string `json:"recv,omitempty"`
	Name   string `json:"name"`
	Ord    uint32 `json:"ord,omitempty"`
	Answer string `json:"answer"`
}

// recordingResolver answers through the run's resolver and records the identities a unit asked.
type recordingResolver struct {
	base  *aliasResolver
	asked map[aliasKey]bool
}

func (r *recordingResolver) Alias(f *model.FileFragment, sym model.SymIx) (*model.FileFragment, model.TypeIx, bool, model.Reason, error) {
	if k, ok := aliasKeyOf(f, sym); ok {
		r.asked[k] = true
	}
	return r.base.Alias(f, sym)
}

// simPortions is the run's portions while it lasts.
type simPortions struct {
	gr      *Graph
	settle  *SimilarityPortionSettle
	byUnit  [][]uint32
	res     *aliasResolver
	members map[uint32][]byte // unit → its members' identity
	stored  map[uint32][]byte // unit → its stored portion that holds
	mu      sync.Mutex
	fresh   map[uint32][]byte // unit → the portion this run made
	work    int64             // the facts this run collected
}

// similarityPortions reads the stored portions that still hold (none without a settle).
func (gr *Graph) similarityPortions(byUnit [][]uint32, res *aliasResolver) (*simPortions, error) {
	ps := &simPortions{gr: gr, settle: gr.simSettle, byUnit: byUnit, res: res, members: map[uint32][]byte{}, stored: map[uint32][]byte{},
		fresh: map[uint32][]byte{}}
	if ps.settle == nil {
		return ps, nil
	}
	for u, cs := range byUnit {
		if len(cs) == 0 {
			continue
		}
		var m []byte
		for _, c := range cs {
			m = append(m, gr.cl.Nodes.Key[c][:]...)
		}
		ps.members[uint32(u)] = m
		out, ok, err := ps.settle.Peek(uint32(u), m)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if ok, err = ps.holds(out); err != nil {
			return nil, err
		} else if ok {
			ps.stored[uint32(u)] = out
		}
	}
	return ps, nil
}

// reused reports whether unit u's stored portion holds: its facts are not collected again.
func (ps *simPortions) reused(u uint32) bool {
	_, ok := ps.stored[u]
	return ok
}

// aliasIdentity is what an alias answer rests on: the declaring unit's name and stored inputs, the target row,
// whether it is an alias and why its target is not known.
func (ps *simPortions) aliasIdentity(a aliasAnswer) string {
	if a.unit == model.NoIndex {
		return fmt.Sprintf("none %v %d", a.ok, a.why)
	}
	in := irun.KeyOf(link.UnitInputs(ps.gr.g, a.unit)...)
	return fmt.Sprintf("%s %x %v %d %d", ps.gr.buildUnitName(a.unit), in[:], a.ok, a.row, a.why)
}

// holds reports whether every alias stored portion out asked still has the answer it recorded.
func (ps *simPortions) holds(out []byte) (bool, error) {
	var p simPortion
	if err := json.Unmarshal(out, &p); err != nil {
		return false, fmt.Errorf("memgraph: a similarity portion: %w", err)
	}
	for _, d := range p.Aliases {
		a, err := ps.res.answer(aliasKey{pkg: d.Pkg, recv: d.Recv, name: d.Name, ord: d.Ord})
		if err != nil {
			return false, err
		}
		if ps.aliasIdentity(a) != d.Answer {
			return false, nil
		}
	}
	return true, nil
}

// made keeps the portion of unit u's facts f, collected this run through rr.
func (ps *simPortions) made(u uint32, f *similar.Facts, rr *recordingResolver) error {
	ps.mu.Lock()
	ps.work += f.Size()
	ps.mu.Unlock()
	if ps.settle == nil {
		return nil
	}
	b, err := ps.encode(f, rr.asked)
	if err != nil {
		return err
	}
	ps.mu.Lock()
	ps.fresh[u] = b
	ps.mu.Unlock()
	return nil
}

// encode is the portion of a unit's facts f, asked naming the aliases they read.
func (ps *simPortions) encode(f *similar.Facts, asked map[aliasKey]bool) ([]byte, error) {
	gr := ps.gr
	fb, err := similar.EncodeFacts(f, func(n uint32) string { return hex.EncodeToString(gr.cl.Nodes.Key[n][:]) })
	if err != nil {
		return nil, err
	}
	p := simPortion{Facts: fb}
	for k := range asked {
		a, err := ps.res.answer(k)
		if err != nil {
			return nil, err
		}
		p.Aliases = append(p.Aliases, aliasDep{Pkg: k.pkg, Recv: k.recv, Name: k.name, Ord: k.ord, Answer: ps.aliasIdentity(a)})
	}
	slices.SortFunc(p.Aliases, func(a, b aliasDep) int {
		return cmp.Or(strings.Compare(a.Pkg, b.Pkg), strings.Compare(a.Recv, b.Recv), strings.Compare(a.Name, b.Name), cmp.Compare(a.Ord, b.Ord))
	})
	return json.Marshal(p)
}

// settleAll settles every unit's portion as a sub-unit (in unit order, one at a time) and decodes the reused ones into
// facts; it returns the steps of the facts this run collected.
func (ps *simPortions) settleAll(facts []*similar.Facts) (int64, error) {
	if ps.settle == nil {
		return ps.work, nil
	}
	gr := ps.gr
	for u, cs := range ps.byUnit {
		if len(cs) == 0 {
			continue
		}
		u32 := uint32(u)
		mk := func() ([]byte, error) {
			if b, ok := ps.fresh[u32]; ok {
				return b, nil
			}
			return nil, fmt.Errorf("memgraph: the similarity portion of %s was not collected", gr.buildUnitName(u32))
		}
		out, _, err := ps.settle.Settle(u32, ps.members[u32], ps.holds, mk)
		if err != nil {
			return 0, err
		}
		if facts[u] != nil {
			continue // collected this run
		}
		var p simPortion
		if err := json.Unmarshal(out, &p); err != nil {
			return 0, fmt.Errorf("memgraph: the similarity portion of %s: %w", gr.buildUnitName(u32), err)
		}
		nodeOf := map[string]uint32{}
		for _, c := range cs {
			nodeOf[hex.EncodeToString(gr.cl.Nodes.Key[c][:])] = c
		}
		f, err := similar.DecodeFacts(p.Facts, u32, func(name string) (uint32, bool) { n, ok := nodeOf[name]; return n, ok })
		if err != nil {
			return 0, fmt.Errorf("memgraph: the similarity portion of %s: %w", gr.buildUnitName(u32), err)
		}
		facts[u] = f
	}
	return ps.work, nil
}
