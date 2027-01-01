package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Properties of no declaration that a call goes through. JavaScript without types keeps functions in object literals
// ({ take(id) {…} }), those in others ({ store: makeStore() }), and calls them through both (c.store.take(id)): no declaration
// names a property, so no declaration has a place. A literal is one object, though, made at one place, and what the program
// hands on is followed: a property has a place per literal it is written into, and a read of it takes from the places of the
// literals its object can be. A literal made where a type is expected (make = (): Store => ({ take })) writes its members under that
// type's names. It is the same object, and a read that knows no type finds them in it by their names (literalProperty).
//
// Such a place and what is read from it is Open always: a property can be written by a name made at run time. An object that is
// not known to be a literal gives nothing (it is not known what it holds, and a property's name alone names no function), and a
// write into one reaches no place; what it stores escapes (propertyWrite).
//
// Only the properties some call can go through are followed: those that are read and to which a literal gives a value that may be a
// function (the call may come later: const m = o.match(); m?.(path)), and those the objects of these are read from.

// vfProps are the properties of no declaration the run follows.
type vfProps struct {
	places   map[calledKey]int32 // per followed property the var that is its field id (vfAnonBit), which holds nothing
	ids      map[uint32]bool     // their field ids
	literals map[uint32]bool     // the allocations told apart for them (value nodes)
}

// literalKey stands for the type of an object literal of no stated type.
var literalKey = model.KeyHash([]byte("(object literal)"))

// bareProperty is the property field read or write op i of f names, where no declaration and no type says whose it is.
func (vf *valueFlow) bareProperty(f *fnInfo, i uint32) (calledKey, bool) {
	gr, b := vf.gr, f.b
	s := model.SymIx(b.Ops.B[i])
	if s == model.NoSym || int(s) >= len(b.Syms.Kind) || b.Syms.Kind[s] != model.SymField {
		return calledKey{}, false
	}
	if b.Ops.Kind[i] == model.OpFieldWrite && b.Ops.Prov[i].Basis == model.BasisTyped {
		return calledKey{}, false // written as a member of the type the literal is given to
	}
	n := f.value(i)
	declared := false
	for _, a := range []*Adj{&gr.Fwd, &gr.Rev} {
		a.Edges(n, graphaccess.FamLink, func(k uint32) { declared = declared || gr.Kinds[a.To[k]] == KindDecl })
	}
	if declared {
		return calledKey{}, false
	}
	name, named := gr.memberName(n)
	lang, known := gr.languageOf(n)
	return calledKey{lang, name}, named && known && name != ""
}

// literalProperty is the property that field write op i of f gives an object literal, whatever declaration the write names: a field,
// or a method of the type the literal is given to. A method written as the literal's own is a getter or setter: no value of the property.
func (vf *valueFlow) literalProperty(f *fnInfo, i uint32) (calledKey, bool) {
	s := model.SymIx(f.b.Ops.B[i])
	if s == model.NoSym || int(s) >= len(f.b.Syms.Kind) {
		return calledKey{}, false
	}
	if k := f.b.Syms.Kind[s]; k != model.SymField && (k != model.SymMethod || f.b.Ops.Prov[i].Basis != model.BasisTyped) {
		return calledKey{}, false
	}
	if base, held := f.b.CallOperand(model.OpIx(i), 0); !held || f.b.Ops.Kind[base] != model.OpConstructObject {
		return calledKey{}, false
	}
	n := f.value(i)
	name, named := vf.gr.memberName(n)
	lang, known := vf.gr.languageOf(n)
	return calledKey{lang, name}, named && known && name != ""
}

// literalSite adds field write op i of f, storing what e can be, to the place that its literal has for the property, where the write
// names a declaration (objWriteSite has the place of that).
func (vf *valueFlow) literalSite(f *fnInfo, i uint32, e vfExpr) {
	if len(vf.props.places) == 0 {
		return
	}
	p, ok := vf.literalProperty(f, i)
	if !ok {
		return
	}
	x, followed := vf.props.places[p]
	if !followed {
		return
	}
	if _, bare := vf.bareProperty(f, i); !bare && vf.literalWrite(f, i) {
		vf.objSite(f, i, vfObjWrite, vfAnonBit|uint32(x), vf.varOfExpr(e), vf.operand(f, i, 0))
	}
}

// followedProps finds the properties to follow, before any constraint.
func (vf *valueFlow) followedProps() {
	type at struct {
		f *fnInfo
		i uint32
	}
	reads, writes := map[calledKey][]at{}, map[calledKey][]at{}
	gives := map[calledKey]bool{} // a literal gives it what may be a function
	var read []calledKey          // in the order met
	for _, f := range vf.gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		o := &f.b.Ops
		literal, told := model.NoOp, false // the literal last asked of: its members are written one after the other
		for i, k := range o.Kind {
			switch {
			case k == model.OpFieldRead:
				if p, ok := vf.bareProperty(f, uint32(i)); ok {
					if len(reads[p]) == 0 {
						read = append(read, p)
					}
					reads[p] = append(reads[p], at{f, uint32(i)})
				}
			case k == model.OpFieldWrite:
				p, ok := vf.literalProperty(f, uint32(i))
				if !ok {
					continue
				}
				if base := model.OpIx(o.A[i]); base != literal {
					literal, told = base, vf.literalWrite(f, uint32(i))
				}
				if !told {
					continue
				}
				writes[p] = append(writes[p], at{f, uint32(i)})
				if v, held := f.b.CallOperand(model.OpIx(i), 2); held && mayBeFunction(f.b, uint32(v)) {
					gives[p] = true
				}
			}
		}
	}
	pr := &vf.props
	follow := func(p calledKey) bool {
		if _, done := pr.places[p]; done || len(writes[p]) == 0 {
			return false
		}
		x := vf.anon()
		pr.places[p] = x
		id := vfAnonBit | uint32(x)
		pr.ids[id] = true
		vf.objf.perObj[id], vf.objf.names[id] = true, p.name
		fs := vf.objf.fields[literalKey]
		if fs == nil {
			fs = map[uint32]bool{}
			vf.objf.fields[literalKey], vf.objf.types[literalKey] = fs, true
		}
		fs[id] = true
		vf.bytes += 160
		for _, w := range writes[p] {
			base, _ := w.f.b.CallOperand(model.OpIx(w.i), 0)
			pr.literals[w.f.value(uint32(base))] = true
			vf.bytes += 8
		}
		return true
	}
	var todo []calledKey
	for _, p := range read {
		if gives[p] && follow(p) {
			todo = append(todo, p)
		}
	}
	for len(todo) > 0 {
		p := todo[0]
		todo = todo[1:]
		for _, r := range reads[p] {
			vf.basesOf(r.f, r.i, func(i uint32) {
				if q, ok := vf.bareProperty(r.f, i); ok && follow(q) {
					todo = append(todo, q)
				}
			})
		}
	}
}

// handedOn are the ops whose value another op made; noFunction the kinds of types a function never is of.
var (
	handedOn = map[model.OpKind]bool{model.OpUse: true, model.OpConvert: true, model.OpMerge: true, model.OpCall: true, model.OpAwait: true,
		model.OpFieldRead: true, model.OpGlobalRead: true}
	noFunction = map[model.TypeKind]bool{model.TypeBasic: true, model.TypeLiteral: true, model.TypeSlice: true, model.TypeArray: true,
		model.TypeMap: true, model.TypeChan: true, model.TypeTuple: true, model.TypeStruct: true}
)

// mayBeFunction reports whether value v of b may be a function: one is made there, or the value is another's and no type says that it
// is something else.
func mayBeFunction(b *model.Body, v uint32) bool {
	if k := b.Ops.Kind[v]; k == model.OpClosure || k == model.OpFuncRef {
		return true
	} else if !handedOn[k] {
		return false
	}
	t := b.Ops.Type[v]
	return int(t) >= len(b.Types.Kind) || !noFunction[b.Types.Kind[t]]
}

// basesOf visits the field reads of f that the object of field read op i can be, through the locals that hold it and the joins of
// their definitions.
func (vf *valueFlow) basesOf(f *fnInfo, i uint32, visit func(uint32)) {
	o := &f.b.Ops
	ops := uint32(len(o.Kind))
	seen := map[uint32]bool{}
	var stack []uint32 // the values the object can be: ops, and past them the joins of definitions (as valueExprMemo)
	push := func(op, slot uint32) {
		if v, held := f.b.CallOperand(model.OpIx(op), slot); held {
			stack = append(stack, uint32(v))
		}
	}
	from := func(v uint32, fam graphaccess.Family) {
		vf.gr.Rev.Edges(f.value(v), fam, func(k uint32) { stack = append(stack, vf.gr.Local(vf.gr.Rev.To[k])) })
	}
	push(i, 0)
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[v] {
			continue
		}
		seen[v] = true
		if v >= ops {
			from(v, graphaccess.FamMerge)
			continue
		}
		switch k := o.Kind[v]; {
		case k == model.OpFieldRead:
			visit(v)
		case k == model.OpConvert:
			push(v, 0)
		case k == model.OpDefine || k == model.OpAssign:
			push(v, 1)
		case k == model.OpUse:
			from(v, graphaccess.FamDefUse)
		case k == model.OpMerge:
			model.ValueOperands(f.b, int(v), func(x model.OpIx, _ uint32) { stack = append(stack, uint32(x)) })
		}
	}
}

// literal reports whether allocation n is a literal told apart for its properties. The allocations are those literalWrite found
// (followedProps): of no stated type, their cells written by their own ops.
func (vf *valueFlow) literal(n uint32) bool {
	if !vf.props.literals[n] {
		return false
	}
	vf.holderAt(n, literalKey)
	return true
}

// growProp carries read or write site s of a followed property over creation c of its object (known: a literal told apart).
func (vf *valueFlow) growProp(s *vfSite, c uint32, known bool) {
	switch {
	case !known:
		vf.propOpen(s)
	case s.contents == vfObjRead:
		vf.flow(vf.objPlace(c, s.part), s.peer)
	case s.contents == vfObjWrite:
		vf.flow(s.peer, vf.objPlace(c, s.part))
	}
}

// propOpen makes what site s of a followed property reads Open: its object is not known.
func (vf *valueFlow) propOpen(s *vfSite) {
	if s.contents == vfObjRead {
		vf.setOpen(s.peer, model.ReasonNoPointsTo)
	}
}
