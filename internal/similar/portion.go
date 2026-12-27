package similar

import (
	"encoding/json"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A unit's facts as a portion the run stores apart from the generation: every callable named by a name the
// caller gives it (its key within its unit), never by a call-layer node or a unit number, which another generation
// may give another callable or unit. EncodeFacts and DecodeFacts are each other's inverse up to that renaming.

type portionFacts struct {
	Sigs  []portionSig   `json:"sigs,omitempty"`
	Exprs []portionExprs `json:"exprs,omitempty"`
}

type portionSig struct {
	Callable string           `json:"callable"`
	Lang     model.LanguageID `json:"lang"`
	Exported bool             `json:"exported,omitempty"`
	Method   bool             `json:"method,omitempty"`
	Name     string           `json:"name"`
	Recv     string           `json:"recv,omitempty"`
	Dir      string           `json:"dir"`
	Params   [][]portionTok   `json:"params,omitempty"`
	Results  []string         `json:"results,omitempty"`
	Untyped  bool             `json:"untyped,omitempty"`
	Why      model.Reason     `json:"why,omitempty"`
	Factory  bool             `json:"factory,omitempty"`
	Names    []string         `json:"names,omitempty"`
}

type portionTok struct {
	S    string `json:"s"`
	Name bool   `json:"name,omitempty"`
}

type portionExprs struct {
	Callable string        `json:"callable"`
	Exprs    []portionExpr `json:"exprs"`
}

type portionExpr struct {
	Basis model.ClassBasis `json:"basis"`
	Lang  model.LanguageID `json:"lang"`
	Key   string           `json:"key,omitempty"`
	Op    uint32           `json:"op"`
	Why   model.Reason     `json:"why,omitempty"`
}

// EncodeFacts is f as a portion, each callable node named by name.
func EncodeFacts(f *Facts, name func(node uint32) string) ([]byte, error) {
	var p portionFacts
	for _, s := range f.sigs {
		ps := portionSig{Callable: name(s.node), Lang: s.lang, Exported: s.exported, Method: s.method, Name: s.name, Recv: s.recv,
			Dir: s.dir, Results: s.results, Untyped: s.untyped, Why: s.why, Factory: s.factory, Names: s.names}
		for _, sl := range s.params {
			ts := make([]portionTok, len(sl))
			for i, t := range sl {
				ts[i] = portionTok{S: t.s, Name: t.name}
			}
			ps.Params = append(ps.Params, ts)
		}
		p.Sigs = append(p.Sigs, ps)
	}
	for _, ne := range f.exprs {
		pe := portionExprs{Callable: name(ne.node)}
		for _, e := range ne.exprs {
			pe.Exprs = append(pe.Exprs, portionExpr{Basis: e.basis, Lang: e.lang, Key: e.key, Op: e.op, Why: e.why})
		}
		p.Exprs = append(p.Exprs, pe)
	}
	return json.Marshal(p)
}

// DecodeFacts is the facts portion b holds for build unit unit, each callable named back to its node by nodeOf.
func DecodeFacts(b []byte, unit uint32, nodeOf func(name string) (uint32, bool)) (*Facts, error) {
	var p portionFacts
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("similar: a facts portion: %w", err)
	}
	node := func(name string) (uint32, error) {
		n, ok := nodeOf(name)
		if !ok {
			return 0, fmt.Errorf("similar: a facts portion names callable %q the generation does not hold", name)
		}
		return n, nil
	}
	f := &Facts{}
	for _, ps := range p.Sigs {
		n, err := node(ps.Callable)
		if err != nil {
			return nil, err
		}
		s := sig{node: n, unit: unit, lang: ps.Lang, exported: ps.Exported, method: ps.Method, name: ps.Name, recv: ps.Recv, dir: ps.Dir,
			results: ps.Results, untyped: ps.Untyped, why: ps.Why, factory: ps.Factory, names: ps.Names}
		for _, ts := range ps.Params {
			sl := make(slot, len(ts))
			for i, t := range ts {
				sl[i] = token{s: t.S, name: t.Name}
			}
			s.params = append(s.params, sl)
		}
		f.sigs = append(f.sigs, s)
	}
	for _, pe := range p.Exprs {
		n, err := node(pe.Callable)
		if err != nil {
			return nil, err
		}
		ne := nodeExprs{node: n, unit: unit}
		for _, e := range pe.Exprs {
			ne.exprs = append(ne.exprs, exprMember{basis: e.Basis, lang: e.Lang, key: e.Key, op: e.Op, why: e.Why})
		}
		f.exprs = append(f.exprs, ne)
	}
	return f, nil
}
