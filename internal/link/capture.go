package link

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// captures links a closure's captures to the parent's creation op, exact: the closure's capture at position p is the
// storage of the parent's variable the creation op captures at p (spec 4 row 28). A nested closure's row starts at the
// middle closure's creation op, whose captured local is the middle closure's own capture. What the closure writes
// to it is the closure's own ops on its capture local; no row stands for them.
func (l *linker) captures(f *fn) {
	// the creation op is the parent's Closure op naming this callable's symbol. A closure's is its name and ordinal
	// both (an ordinal alone is not one closure's: an object literal's accessor half carries its member's ordinal,
	// a function literal its group ordinal, and the two may be equal in one parent); its symbol's receiver is the
	// language's name of its group, which its declaration does not carry. A member's (a method, accessor or
	// constructor made with held variables) is its receiver too, the receiver its declaration carries: two classes
	// of one function each declare a constructor, or a method of one name, and the language numbers the members of
	// classes printing one receiver. A member's symbol is a method and a closure's is not: a closure and a member
	// of one name and ordinal are two callables.
	d := &f.frag.Decls
	k := creationKey{ord: d.Ord[f.decl], method: f.kind != model.CallableClosure}
	if n := d.Name[f.decl]; n != model.NoStr {
		k.name = f.frag.Strings.At(n)
	}
	if n := d.Recv[f.decl]; n != model.NoStr && k.method {
		k.recv = f.frag.Strings.At(n)
	}
	// the parent is the nearest enclosing callable: a method of a class declared in a function is a child of the
	// class's declaration, an accessor half of its member's, and the function evaluating them makes it
	var p *fn
	nested := false // f is declared inside another declaration (a member of a class or of an object literal)
	for x := d.Parent[f.decl]; x != model.NoDecl && p == nil; x = d.Parent[x] {
		nested = true
		p = l.fns[[2]uint32{f.file, uint32(x)}]
	}
	creation := uint32(model.NoOp)
	switch {
	case p != nil:
		if op, ok := l.creationOps(p)[k]; ok {
			creation = op
		}
	case nested:
		// a member of an object literal (TypeScript's `{ get children() {…} }`): the literal is no declaration, so no
		// enclosing callable is its declaration's ancestor; the parent is the callable of the file whose body
		// evaluates the literal, the one Closure op naming this callable (two would leave the parent unknown: no row).
		// Only the file's bodies hold it (fileCreations): a whole-program unit (Python) has every method of a
		// module-level class here, and searching the unit's every body for each was quadratic in the program, as
		// searching the file's every body for each of its members is in the file.
		found := 0
		for _, c := range l.fileCreations(f.file)[k] {
			if c.fn != f {
				p, creation, found = c.fn, c.op, found+1
			}
		}
		if found != 1 {
			creation = uint32(model.NoOp)
		}
	}
	o := &f.body.Ops
	if creation == uint32(model.NoOp) {
		// Which body makes the closure is not decided: each capture is Open, never bound to a guessed parent's
		// variable. The row has no creation op to leave, so it stands at the capture op itself (source and
		// target): memgraph/links.go builds no capture rows from an Open row, and memgraph/callrows.go captureOp
		// reads capture rows from a creation op only, so neither binds the capture to a parent.
		for i, k := range o.Kind {
			if k == model.OpCaptureIn {
				l.add(edge{kind: model.EdgeVCaptureIn, src: self(f, uint32(i)), dst: self(f, uint32(i)), aux: uint32(o.B[i]),
					prov: open, reason: model.ReasonClosureParentNotDecided})
			}
		}
		return
	}
	for i, k := range o.Kind {
		if k == model.OpCaptureIn {
			l.add(edge{kind: model.EdgeVCaptureIn, src: self(p, creation), dst: self(f, uint32(i)), aux: uint32(o.B[i]), prov: exact})
		}
	}
}

// creationKey is what names a callable's creation op (captures): its ordinal and name, whether it is a member, and a
// member's receiver ("" for a closure).
type creationKey struct {
	ord    uint32
	name   string
	method bool
	recv   string
}

// creation is a creation op of a body.
type creation struct {
	fn *fn
	op uint32
}

// creationOps is body p's first Closure op of each creationKey, its ops read once per unit (counted).
func (l *linker) creationOps(p *fn) map[creationKey]uint32 {
	if m, ok := l.creations[p]; ok {
		return m
	}
	m := map[creationKey]uint32{}
	po := &p.body.Ops
	l.lookupRows("creation ops", len(po.Kind))
	for i, k := range po.Kind {
		if k != model.OpClosure {
			continue
		}
		s := p.tab.sym(model.SymIx(po.A[i]))
		key := creationKey{ord: s.ord, name: s.name, method: s.kind == model.SymMethod}
		if key.method {
			key.recv = s.recv
		}
		if _, ok := m[key]; !ok {
			m[key] = uint32(i)
		}
	}
	if l.creations == nil {
		l.creations = map[*fn]map[creationKey]uint32{}
	}
	l.creations[p] = m
	return m
}

// fileCreations are, per creationKey, the bodies of file holding a Closure op of it (in declaration order) with
// their first such op: each body of the file read once per unit.
func (l *linker) fileCreations(file uint32) map[creationKey][]creation {
	if m, ok := l.fileCreated[file]; ok {
		return m
	}
	m := map[creationKey][]creation{}
	for _, c := range l.fileFns[file] {
		l.counts.Add(run.CountCaptureBodiesSearched, "", 1)
		for k, op := range l.creationOps(c) {
			m[k] = append(m[k], creation{fn: c, op: op})
		}
	}
	if l.fileCreated == nil {
		l.fileCreated = map[uint32]map[creationKey][]creation{}
	}
	l.fileCreated[file] = m
	return m
}
