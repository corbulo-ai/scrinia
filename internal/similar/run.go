package similar

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Callable is what the layer reads of one callable of the population, as the held graph gives it: its call-layer
// node, build unit, language and directory, the fragment declaring it and its declaration row, and its body.
type Callable struct {
	Node, Unit uint32
	Lang       model.LanguageID
	Dir        string
	Frag       *model.FileFragment
	Decl       model.DeclIx
	Body       *model.Body
}

// Member reports whether declaration d of fragment f is a member of the population (§1.4): a function, a method or a
// static method with a body. Closures, initialisers, constructors, accessors and interface methods are not.
func Member(f *model.FileFragment, d model.DeclIx) bool {
	ds := &f.Decls
	if int(d) >= len(ds.Kind) || ds.Kind[d] != model.DeclCallable || ds.Flags[d]&model.DeclHasBody == 0 {
		return false
	}
	k := model.CallableKind(ds.Sub[d])
	return k == model.CallableFunction || k == model.CallableMethod
}

// Facts are one build unit's facts: its member callables' signatures and expression shape candidates, in call-layer
// node order.
type Facts struct {
	sigs  []sig
	exprs []nodeExprs
}

// nodeExprs are one member callable's expression shape candidates.
type nodeExprs struct {
	node  uint32
	unit  uint32
	exprs []exprMember
}

// Collect computes the facts of one build unit's member callables (cs, in node order): each one's signature facts
// from its declaration rows (an alias in them read through res), and its body's expression shape candidates.
func Collect(ctx context.Context, cs []Callable, res Resolver) (*Facts, error) {
	out := &Facts{}
	frags := map[*model.FileFragment]*fragment{}
	for _, c := range cs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fr, ok := frags[c.Frag]
		if !ok {
			fr = newFragment(c.Frag)
			frags[c.Frag] = fr
		}
		if !Member(c.Frag, c.Decl) {
			return nil, fmt.Errorf("similar: callable %d's declaration %d is no member of the population", c.Node, c.Decl)
		}
		s := sig{node: c.Node, unit: c.Unit, lang: c.Lang, dir: c.Dir}
		if err := fr.signature(&s, c.Decl, res); err != nil {
			return nil, fmt.Errorf("similar: the signature of callable %d: %w", c.Node, err)
		}
		out.sigs = append(out.sigs, s)
		if e := exprMembers(c.Body, c.Lang); len(e) > 0 {
			out.exprs = append(out.exprs, nodeExprs{node: c.Node, unit: c.Unit, exprs: e})
		}
	}
	return out, nil
}

// Assemble is the generation's similarity record from every
// unit's facts, in unit order, over a call layer of nodes nodes: the population rule, the shape keys, the classes and
// their breaks (abs: the generation's absences). The record's bytes depend only on its inputs, never on how the units
// were computed. work is its steps: the members, candidates, breaks and record rows it made.
func Assemble(nodes int, units []*Facts, abs []Absence) (_ *model.SimilarityRecord, work int64, err error) {
	var sigs []sig
	var exprs []nodeExprs
	for _, u := range units {
		sigs = append(sigs, u.sigs...)
		exprs = append(exprs, u.exprs...)
	}
	r, work, err := assemble(nodes, sigs, exprs, abs)
	for _, ne := range exprs {
		work += int64(len(ne.exprs)) // each unit's expression candidates, read once more here
	}
	return r, work, err
}

// Size is the facts' count: its member callables and their expression candidates (the steps collecting them took).
func (f *Facts) Size() int64 {
	n := int64(len(f.sigs))
	for _, ne := range f.exprs {
		n += int64(len(ne.exprs))
	}
	return n
}
