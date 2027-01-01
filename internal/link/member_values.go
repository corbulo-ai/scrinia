package link

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Functions that are an object's members. In a language whose interfaces any object has the shape of (TypeScript), an
// interface is implemented by an object literal as it is by a class: const s: Store = { take() {…} }, or the object a factory
// declared to return a Store makes. The literal is no type of the method sets, so no join finds it. What its bodies state is the
// function written to the interface's method (a field write whose member is a method), and that function is a candidate of the
// method's dispatch node.

// memberValue is a function written to a method of an interface.
type memberValue struct {
	of sym    // the method, on the interface declaring it
	to target // the function
}

// memberValueKey is the posting key of the functions written to method name of interface type (pkg, typ).
func memberValueKey(pkg, typ, name string) model.KeyHash {
	return digest([]byte("member value"), []byte(pkg), []byte(typ), []byte(name))
}

// memberWrite records what field write i of body f, whose member s is a method, writes to it.
func (l *linker) memberWrite(f *fn, i int, s sym) {
	t, ok := l.lk.typ(s.pkg, s.recv)
	if !ok || l.lk.r.Types.Flags[t]&model.SurfaceInterface == 0 || l.libraryPackage(s.pkg) {
		return
	}
	for _, to := range l.functionsOf(f, f.body.Ops.C[i]) {
		if to.repo {
			l.memberValues = append(l.memberValues, memberValue{of: s, to: to})
		}
	}
}

// functionsOf are the functions value v of body f is: the closure or the function made there, or, for a local, what each of its
// definitions gives it. A value of any other origin (a parameter, a call's result) names none: the node stays open for it.
func (l *linker) functionsOf(f *fn, v model.Operand) []target {
	o := &f.body.Ops
	if uint32(v) >= uint32(len(o.Kind)) {
		return nil
	}
	if o.Kind[v] == model.OpClosure {
		return l.closureTargets(f, int(v))
	}
	if o.Kind[v] == model.OpFuncRef {
		return l.lk.resolve(nil, f.tab.sym(model.SymIx(o.A[v])))
	}
	if o.Kind[v] != model.OpUse {
		return nil
	}
	var out []target
	for d, k := range o.Kind {
		if (k != model.OpDefine && k != model.OpAssign) || o.A[d] != o.A[v] || uint32(o.B[d]) >= uint32(len(o.Kind)) {
			continue
		}
		if w := o.B[d]; o.Kind[w] == model.OpClosure || o.Kind[w] == model.OpFuncRef {
			out = append(out, l.functionsOf(f, w)...)
		}
	}
	return out
}
