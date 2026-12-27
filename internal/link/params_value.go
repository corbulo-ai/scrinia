package link

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The class of an untyped parameter, taken from its callers (workstream A). In a language whose parameters
// declare no type (JavaScript, Python), a method called on a parameter is open by name (model.FallbackNameArity):
// every method of that name may run. When every caller of the function is known (its call-layer caller set is
// closed, every caller a direct call) and each passes, at that parameter's position, a value its code makes of one
// class (a construction), the parameter's value is an instance of exactly one of those classes: a method call on it
// runs the method each class's lookup finds by that name, and a library class's rule applies to it. A caller that
// passes its own parameter passes that parameter's classes (a fixpoint over call sites, ParamStep); a caller that is
// unknown, or passes any other value, leaves the parameter open. The narrowed call's rows (AuxNarrowed) are link's,
// written by the link unit of the call's unit on the classes the step found: one implementation of dispatch, the
// same rows a typed call to those methods has.

// classRef is a class a value is exactly an instance of (its code makes it by the class's constructor): a
// repository class by its type's package and name (link's RepoTypes row), or a library class (repo false) by the
// package and name a typed call of its method names (Syms.Pkg, Syms.Recv).
type classRef struct {
	Pkg, Name string
	Repo      bool
}

// memberCallSite is the member name and the receiver of call op i of body f when it calls a member of a value of no
// established class by name: a call through a member read by name (JavaScript: an indirect call whose callee is a
// FieldRead naming no declaring type, its receiver the read's base) or an opaque call whose record names the member
// (Python's v.close(): a method symbol of no package and no receiver, its receiver operand B). ok is false for any
// other call.
func memberCallSite(f *fn, i int) (name string, recv uint32, ok bool) {
	o, b := &f.body.Ops, f.body
	if o.B[i] == model.NoOperand || uint32(o.B[i]) >= uint32(len(o.Kind)) {
		return "", 0, false
	}
	recv = uint32(o.B[i])
	switch {
	case o.Kind[i] == model.OpCall && o.IndirectCall(i):
		c := uint32(o.A[i])
		n, ok := untypedMember(f, o.A[i])
		if !ok || f.frag.Header.Semantics&model.UnitArityCalls == 0 || uint32(o.A[c]) != recv {
			return "", 0, false
		}
		return n, recv, true
	case o.Kind[i] == model.OpOpaqueCall:
		r := uint32(o.A[i])
		if r >= uint32(len(b.Opaques.Sym)) || b.Opaques.Sym[r] == model.NoSym {
			return "", 0, false
		}
		s := f.tab.sym(b.Opaques.Sym[r])
		if s.kind != model.SymMethod || s.pkg != "" || s.recv != "" || s.name == "" {
			return "", 0, false
		}
		return s.name, recv, true
	}
	return "", 0, false
}

// className is a class a value of a body is an instance of, as the body names it: the type's package, owner and name
// (Called: the value is a call of a function of the class's own name, a library class called). Whether it is a
// repository class is decided over the generation's modules (resolve): a unit's own facts do not hold it.
type className struct {
	Pkg, Recv, Name string
	Called          bool `json:",omitempty"`
}

// resolve is the class t is, with repo reporting whether a package is the repository's: a repository class by its
// package and its name as RepoTypes keys it (a local owner prefixed); a library class by its package and name. false
// (the value is open) for a library type nested in another (no typed call names its methods so) and for a repository
// class called (only a library class called makes its instance exactly).
func (t className) resolve(repo func(string) bool) (classRef, bool) {
	if repo(t.Pkg) {
		if t.Called {
			return classRef{}, false
		}
		return classRef{Pkg: t.Pkg, Name: joinOwner(t.Recv, t.Name), Repo: true}, true
	}
	if t.Recv != "" {
		return classRef{}, false
	}
	return classRef{Pkg: t.Pkg, Name: t.Name}, true
}

// valueForm is what one value can be: instances of classes, or the value of one of the function's parameters (by
// position), or open (anything else: a value no construction makes, a read from memory, a call's result).
type valueForm struct {
	classes []className
	params  []uint32
	open    bool
}

// union is the form of a value that is either a or b.
func (a valueForm) union(b valueForm) valueForm {
	return valueForm{classes: append(append([]className(nil), a.classes...), b.classes...),
		params: append(append([]uint32(nil), a.params...), b.params...), open: a.open || b.open}
}

// bodyForms finds the forms of a body's values: per local the ops naming it (a parameter's entry, a definition, an
// assignment, its address, a capture of the enclosing callable's variable) and whether a closure captures it, read
// once from the body so each value's form reads only its own locals' definitions.
type bodyForms struct {
	f        *fn
	defs     map[model.LocalIx][]int
	captured map[model.LocalIx]bool
}

// newBodyForms indexes body f's locals: the schema's OperandLocal slots; no other op writes a local.
func newBodyForms(f *fn) *bodyForms {
	o, b := &f.body.Ops, f.body
	bf := &bodyForms{f: f, defs: map[model.LocalIx][]int{}, captured: map[model.LocalIx]bool{}}
	for k, kind := range o.Kind {
		if kind == model.OpParam || kind == model.OpDefine || kind == model.OpAssign || kind == model.OpAddrLocal || kind == model.OpCaptureIn {
			l := model.LocalIx(o.A[k])
			bf.defs[l] = append(bf.defs[l], k)
		}
		if kind == model.OpClosure {
			sp := o.Extra[k]
			for _, x := range b.Operands[sp.Off : sp.Off+sp.N] {
				bf.captured[model.LocalIx(x)] = true
			}
		}
	}
	return bf
}

// of is the form of value v: through the local definitions it reads (every definition of a local, unless its address
// is taken or a closure captures it), down to constructions, the function's parameters, or open.
func (bf *bodyForms) of(v uint32) valueForm { return bf.value(v, map[model.LocalIx]bool{}) }

// value is the form of value v; seen guards the locals already followed.
func (bf *bodyForms) value(v uint32, seen map[model.LocalIx]bool) valueForm {
	f := bf.f
	o := &f.body.Ops
	if v >= uint32(len(o.Kind)) {
		return valueForm{open: true}
	}
	// every other op's value is open: no other op states the class of what it yields exactly
	k := o.Kind[v]
	if k == model.OpConstructObject {
		if c, ok := classNameOf(f, o.Type[v]); ok {
			return valueForm{classes: []className{c}}
		}
	}
	if k == model.OpCall {
		// a library class called: its instance, exactly (Python's queue.Queue(1): the callee is the class, and the
		// call's value is typed as an instance of it)
		c := uint32(o.A[v])
		if c < uint32(len(o.Kind)) && o.Kind[c] == model.OpFuncRef && model.FuncRefForm(o.Sub[c]) == model.FuncRefFunction {
			s := f.tab.sym(model.SymIx(o.A[c]))
			if cls, ok := classNameOf(f, o.Type[v]); ok && cls.Recv == "" && s.pkg == cls.Pkg && s.recv == "" && s.name == cls.Name {
				cls.Called = true
				return valueForm{classes: []className{cls}}
			}
		}
	}
	if k == model.OpParam && model.ParamKind(o.Sub[v]) == model.ParamPositional {
		return valueForm{params: []uint32{uint32(o.B[v])}}
	}
	if k == model.OpUse {
		return bf.local(model.LocalIx(o.A[v]), seen)
	}
	return valueForm{open: true}
}

// local is the union of the forms of every definition of local l; open when a definition is no plain store of a
// value, the local's address is taken, or a closure captures it (it may write it).
func (bf *bodyForms) local(l model.LocalIx, seen map[model.LocalIx]bool) valueForm {
	if seen[l] {
		return valueForm{} // a cycle of definitions adds nothing of its own
	}
	seen[l] = true
	if bf.captured[l] {
		return valueForm{open: true}
	}
	o := &bf.f.body.Ops
	var out valueForm
	defs := 0
	for _, k := range bf.defs[l] {
		kind := o.Kind[k]
		if kind == model.OpCaptureIn || kind == model.OpAddrLocal {
			return valueForm{open: true} // the enclosing callable's variable (its writes are not this body's), or its address
		}
		defs++
		if kind == model.OpParam {
			out = out.union(bf.value(uint32(k), seen))
		} else { // a definition or an assignment
			out = out.union(bf.value(uint32(o.B[k]), seen))
		}
	}
	if defs == 0 {
		return valueForm{open: true}
	}
	return out
}

// classNameOf is the class type t of body f names (through pointers): its package, owner and name.
func classNameOf(f *fn, t model.TypeIx) (className, bool) {
	ty := &f.body.Types
	for t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
		t = ty.Elem[t]
	}
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed {
		return className{}, false
	}
	s := f.tab.sym(ty.Sym[t])
	if s.name == "" || s.pkg == "" {
		return className{}, false
	}
	return className{Pkg: s.pkg, Recv: s.recv, Name: s.name}, true
}

// paramPos is the position of the parameter value v of body f reads at its entry, when v is a positional
// parameter's value (OpParam) or a read of a local whose every definition is that parameter.
func (bf *bodyForms) paramPos(v uint32) (uint32, bool) {
	vf := bf.of(v)
	if vf.open || len(vf.classes) > 0 || len(vf.params) != 1 {
		return 0, false
	}
	return vf.params[0], true
}
