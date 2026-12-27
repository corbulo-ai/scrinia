package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamLexicalParent is a callable C → the callable P whose body creates it: a Closure value of P whose link creation
// row names C (a closure, a lambda, a modifier's continuation). One row per distinct (C, P); a callable no body
// creates has none.
const FamLexicalParent graphaccess.Family = 146

func init() {
	Families = append(Families, FamLexicalParent)
	familyNames[FamLexicalParent] = "lexical-parent"
	familyDecls[FamLexicalParent] = famDecl{Fanout: PerNode, Pairs: []pair{{KindCallable, KindCallable}}}
}

// lexicalParentRows are the FamLexicalParent rows, read off the stored creation link rows into each body.
func (gr *Graph) lexicalParentRows() []row {
	var out []row
	for c := range gr.fns {
		if !gr.Fn(uint32(c)) {
			continue
		}
		body := uint32(c)
		var parents []uint32
		gr.Rev.Edges(body, graphaccess.FamLink, func(k uint32) {
			cv := gr.Rev.To[k]
			if !callKinds[gr.Rev.Kind[k]] || callFlags(gr.Rev.Kind[k], gr.Rev.Aux[k])&model.AuxCreation == 0 || gr.Kinds[cv] != KindValue ||
				gr.Op[cv] != model.OpClosure {
				return
			}
			p := gr.Owner[cv]
			for _, q := range parents {
				if q == p {
					return
				}
			}
			parents = append(parents, p)
			out = append(out, row{from: body, to: p, fam: FamLexicalParent})
		})
	}
	return out
}

// rowsFrom visits the to-ends of rows from c, for rows not yet held in an adjacency.
func rowsFrom(rows []row) func(c uint32, visit func(p uint32)) {
	by := map[uint32][]uint32{}
	for _, r := range rows {
		by[r.from] = append(by[r.from], r.to)
	}
	return func(c uint32, visit func(p uint32)) {
		for _, p := range by[c] {
			visit(p)
		}
	}
}
