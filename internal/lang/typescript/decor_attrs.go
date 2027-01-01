package typescript

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// secDecorCalls is a decorCallRecord: the decorator applications of one body translate sub-unit, kept with its
// output so the file's fragment (built after the bodies) names their call ops.
const secDecorCalls = secBodyStats + 1

// decorCall is one decorator application a body makes: the module's decorator (an index of mod.decor), the
// callable whose body applies it, and the call op that names it (lower_decorator.go applied).
type decorCall struct {
	decor, scope int
	call         model.OpIx
}

// decorCallRecord is decorCalls in the store layout.
type decorCallRecord struct {
	Decor, Scope, Call []uint32
}

func decorCallRecordOf(calls []decorCall) *decorCallRecord {
	r := &decorCallRecord{}
	for _, c := range calls {
		r.Decor, r.Scope, r.Call = append(r.Decor, uint32(c.decor)), append(r.Scope, uint32(c.scope)), append(r.Call, uint32(c.call))
	}
	return r
}

// decorCallsOf reads the decorator applications of a body sub-unit's output.
func decorCallsOf(out []byte) ([]decorCall, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(secDecorCalls)
	if !ok {
		return nil, fmt.Errorf("%w: a body output without its decorator applications", store.ErrCorrupt)
	}
	var r decorCallRecord
	if err := b.View(i, secDecorCalls, &r); err != nil {
		return nil, err
	}
	if len(r.Decor) != len(r.Scope) || len(r.Decor) != len(r.Call) {
		return nil, fmt.Errorf("%w: decorator application columns differ", store.ErrCorrupt)
	}
	out2 := make([]decorCall, len(r.Decor))
	for k := range r.Decor {
		out2[k] = decorCall{decor: int(r.Decor[k]), scope: int(r.Scope[k]), call: model.OpIx(r.Call[k])}
	}
	return out2, nil
}

// exportNames writes the file's AttributeExport rows: per ES export entry of the module that names a declaration of
// the file — a local binding's declaration (export function f, export { f as g }, export default f) or an anonymous
// default's — a row on that declaration keyed by the export name, and on the closure a const binding holds for good
// (export const GET = async () => …: the callable the export runs); a default of any other expression is the
// binding default the module declares for it. What the file imports and exports again (import { f } from "m"; export { f }, export
// default f) has the row on its import, whose target is what is exported; export { f } from "m" is an import declaration of its own
// (ImportReExport) and has none. A type-only entry has none, nor have CommonJS exports.
func (w *fragWriter) exportNames() {
	m, s := w.m, w.m.s
	type row struct {
		decl int
		name string
	}
	seen := map[row]bool{} // an overloaded function's signatures are entries of one binding: one row
	for _, e := range m.es {
		if e.typeOnly || e.fact >= 0 && e.local < 0 {
			continue
		}
		d := -1
		switch {
		case e.local >= 0:
			if x, ok := m.of[e.local]; ok {
				d = x
			}
		case e.declNode != noNode:
			d = m.declAt(e.declNode)
		}
		if d >= 0 && m.decls[d].kind == model.DeclImport && e.at != 0 {
			w.fb.AddAttribute(model.DeclIx(d), model.AttributeExport, w.fb.String(e.name), model.NoStr, s.site(e.at))
			continue
		}
		if d < 0 || m.decls[d].node == noNode {
			continue
		}
		targets := []int{d}
		if c := m.heldClosure(d); c >= 0 {
			targets = append(targets, c)
		}
		for _, t := range targets {
			if seen[row{t, e.name}] {
				continue
			}
			seen[row{t, e.name}] = true
			w.fb.AddAttribute(model.DeclIx(t), model.AttributeExport, w.fb.String(e.name), model.NoStr, s.site(m.decls[d].node))
		}
	}
}

// decorators writes the file's AttributeDecorator rows: one per decorator of the
// module, on its target declaration, keyed by its expression as written, naming the declaration its callee
// resolves to and the call op of the body that applies it (calls); a decorator no body applies (a TC39
// parameter decorator, a type error) names no call.
func (w *fragWriter) decorators(calls []decorCall) {
	m, s := w.m, w.m.s
	by := map[int]decorCall{}
	for _, c := range calls {
		by[c.decor] = c
	}
	for k, dc := range m.decor {
		if k >= len(m.decor) || dc.target < 0 {
			continue
		}
		at := dc.expr
		if p := s.parent[at]; p != noNode && s.k(p) == "decorator" {
			at = p
		}
		ref := model.AttributeRef{Scope: model.NoDecl, Call: model.NoOp, Ref: model.NoSym}
		if sym, ok := w.decoratorSym(dc.expr); ok {
			ref.Ref = w.fb.Sym(sym)
		}
		if c, ok := by[k]; ok {
			ref.Scope, ref.Call = model.DeclIx(c.scope), c.call
		}
		w.fb.AddAttributeRef(model.DeclIx(dc.target), model.AttributeDecorator, w.fb.String(s.text(dc.expr)), model.NoStr, s.site(at), ref)
	}
}
