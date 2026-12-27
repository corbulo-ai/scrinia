package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Fields of anonymous struct types: link stores no declaration for a
// field of an anonymous struct (link/unit.go: its owner has no name), so no field read or write of one names a place.
// Derive across follows such a field inside one function (the read to the literal's write); across functions — a
// test table's element read through a closure's capture, `t.Run(name, func(t){ f(tc.newTxn) })` — the read was not
// placed. The run gives each such field one place, keyed by its struct type and name, playing the declaration's part:
// it holds what every write of the field stores and every read takes from it.
//
// Open by construction, as a declared field whose accessors are not all stored rows: a place is Open (and what it
// holds escapes) once a value whose type mentions its struct type may reach code outside the repository or come from
// it — an operand of a call running code outside the repository, a parameter outside code may pass, a result
// returned to outside callers, a value converted to an interface or asserted from one — or once a field's address is
// taken (written through a pointer the run does not follow). Named types are not looked into (their fields are
// declarations, followed by their own rows).

// vfAnonField is a field of an anonymous struct type: the type's key and the field's name.
type vfAnonField struct {
	t    model.KeyHash
	name string
}

// vfAnonFields are the run's anonymous struct fields' places.
type vfAnonFields struct {
	places map[vfAnonField]int32
	byType map[model.KeyHash][]int32
	open   map[model.KeyHash]model.Reason // struct types a value of which reaches code outside the repository
	keys   map[*fnInfo]*model.TypeKeys
}

// anonField is the anonymous struct field field op i of f (a read, a write or an address) names, and whether it
// names one: a field symbol with no owner (link's anonymous struct field) on a base of an anonymous struct type (or a
// pointer to one).
func (vf *valueFlow) anonField(f *fnInfo, i uint32) (vfAnonField, bool) {
	b := f.b
	s := model.SymIx(b.Ops.B[i])
	if s == model.NoSym || int(s) >= len(b.Syms.Kind) || b.Syms.Kind[s] != model.SymField || b.Syms.Recv[s] != model.NoStr {
		return vfAnonField{}, false
	}
	v, held := b.CallOperand(model.OpIx(i), 0)
	if !held || int(v) >= len(b.Ops.Type) {
		return vfAnonField{}, false
	}
	t := b.Ops.Type[v]
	ty := &b.Types
	if int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
		t = ty.Elem[t]
	}
	if int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeStruct {
		return vfAnonField{}, false
	}
	return vfAnonField{t: vf.anonKeys(f).Key(t), name: b.Strings.At(b.Syms.Name[s])}, true
}

// anonKeys is f's type keys, made once.
func (vf *valueFlow) anonKeys(f *fnInfo) *model.TypeKeys {
	a := &vf.anonf
	if k, ok := a.keys[f]; ok {
		return k
	}
	k := model.NewTypeKeys(&f.b.Syms, &f.b.Types, &f.b.TypeMembers, &f.b.Strings, &f.b.Lits)
	a.keys[f] = k
	vf.bytes += 256
	return k
}

// anonPlace is the var of the anonymous struct field field op i of f names; -1 when it names none.
func (vf *valueFlow) anonPlace(f *fnInfo, i uint32) int32 {
	k, ok := vf.anonField(f, i)
	if !ok {
		return -1
	}
	a := &vf.anonf
	if x, ok := a.places[k]; ok {
		return x
	}
	x := vf.anon()
	a.places[k] = x
	a.byType[k.t] = append(a.byType[k.t], x)
	vf.bytes += int64(48 + len(k.name))
	if why, ok := a.open[k.t]; ok {
		vf.anonOpen(x, why)
	}
	return x
}

// anonOpen makes place x what code outside the repository may write (Open for why) and read (it escapes, for why).
func (vf *valueFlow) anonOpen(x int32, why model.Reason) {
	vf.flow(x, vf.escTo(why))
	vf.setOpen(x, why)
	vf.anonWildOpen(x, why) // every object's place of it (valueflow_objfields.go)
}

// anonExpose opens the places of every anonymous struct type value type t of f mentions (itself, or what it points
// at, holds or passes, never inside a named type).
func (vf *valueFlow) anonExpose(f *fnInfo, t model.TypeIx, why model.Reason) {
	vf.anonMentions(f, t, func(k model.KeyHash) {
		a := &vf.anonf
		if was, done := a.open[k]; done && !reasonBefore(why, was) {
			return // opened already, for a reason stated before (reasonBefore: the least, whatever the order)
		}
		a.open[k] = why
		vf.bytes += 48
		for _, x := range a.byType[k] {
			vf.anonOpen(x, why)
		}
	})
}

// anonMentions visits the anonymous struct types type t of f is or holds. An anonymous type is a finite tree: a
// recursive type goes through a named one, which it does not enter.
func (vf *valueFlow) anonMentions(f *fnInfo, t model.TypeIx, visit func(model.KeyHash)) {
	ty := &f.b.Types
	if int(t) >= len(ty.Kind) {
		return
	}
	switch ty.Kind[t] {
	case model.TypeStruct:
		visit(vf.anonKeys(f).Key(t))
		vf.anonMembers(f, t, visit)
	case model.TypePointer, model.TypeSlice, model.TypeArray, model.TypeChan:
		vf.anonMentions(f, ty.Elem[t], visit)
	case model.TypeMap:
		vf.anonMentions(f, ty.Elem[t], visit)
		vf.anonMentions(f, ty.Key[t], visit)
	case model.TypeFunc, model.TypeTuple, model.TypeUnion, model.TypeIntersection:
		vf.anonMembers(f, t, visit)
	case model.TypeInvalid, model.TypeBasic, model.TypeNamed, model.TypeInterface, model.TypeParam, model.TypeInstance,
		model.TypeUnresolved, model.TypeLiteral, model.TypeMeta, model.TypeMemberType, model.TypeVariant:
	}
}

func (vf *valueFlow) anonMembers(f *fnInfo, t model.TypeIx, visit func(model.KeyHash)) {
	sp := f.b.Types.Members[t]
	for m := sp.Off; m < sp.Off+sp.N && int(m) < len(f.b.TypeMembers.Type); m++ {
		vf.anonMentions(f, f.b.TypeMembers.Type[m], visit)
	}
}

// anonBoundary opens the anonymous struct fields a value crossing op i of f may expose: a conversion to an interface
// (the value may go anywhere, outside code included), an assertion from one (the value may come from outside code).
func (vf *valueFlow) anonBoundary(f *fnInfo, i uint32) {
	o := &f.b.Ops
	ty := &f.b.Types
	if o.Kind[i] == model.OpTypeAssert {
		vf.anonExpose(f, o.Type[i], model.ReasonOutsideCode)
		return
	}
	if t := o.Type[i]; int(t) < len(ty.Kind) && ty.Kind[t] != model.TypeInterface && ty.Kind[t] != model.TypeNamed &&
		ty.Kind[t] != model.TypeInstance && ty.Kind[t] != model.TypeParam {
		return // a conversion to a concrete type keeps the value where the run follows it
	}
	if v, held := f.b.CallOperand(model.OpIx(i), 0); held && int(v) < len(o.Type) {
		vf.anonExpose(f, o.Type[v], model.ReasonOutsideCode)
	}
}

// anonOutside opens the anonymous struct fields of the operands of call op i of f, which runs code outside the
// repository (why).
func (vf *valueFlow) anonOutside(f *fnInfo, i uint32, why model.Reason) {
	o := &f.b.Ops
	model.ValueOperands(f.b, int(i), func(v model.OpIx, _ uint32) {
		if int(v) < len(o.Type) {
			vf.anonExpose(f, o.Type[v], why)
		}
	})
}

// anonParams opens the anonymous struct fields of callable f's parameters, which outside code may pass (why).
func (vf *valueFlow) anonParams(f *fnInfo, why model.Reason) {
	o := &f.b.Ops
	one := func(op uint32) {
		if int(op) < len(o.Type) {
			vf.anonExpose(f, o.Type[op], why)
		}
	}
	if f.recv != model.NoIndex {
		one(f.recv)
	}
	for _, op := range f.params {
		one(op)
	}
}

// anonReturns opens the anonymous struct fields of what callable f returns to callers outside the repository (why).
func (vf *valueFlow) anonReturns(f *fnInfo, why model.Reason) {
	b := f.b
	for blk, e := range b.Blocks.Exit {
		if e != model.ExitReturn {
			continue
		}
		sp := b.Blocks.Args[blk]
		for k := sp.Off; k < sp.Off+sp.N && int(k) < len(b.Operands); k++ {
			if v := b.Operands[k]; int(v) < len(b.Ops.Type) {
				vf.anonExpose(f, b.Ops.Type[v], why)
			}
		}
	}
}
