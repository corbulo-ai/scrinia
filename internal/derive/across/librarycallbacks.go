package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// functionTyped reports whether operand x's static type, seen through a conversion to an interface, is a function
// type or a named type whose underlying type is one: the library invokes the value itself.
func (a *fn) functionTyped(x model.Operand) bool {
	t := a.seenThrough(x)
	if a.kind(t) == model.TypeNamed {
		t = a.b.Types.Elem[t]
	}
	return a.kind(t) == model.TypeFunc
}

// holdsFunction reports whether operand x, which a rule says the library invokes, is a function value or holds one
// the invocation calls: of function type (functionTyped), a pointer to one, or a generic instance whose one type
// argument is one (Rust's &F, Box<F>, Rc<F> and Arc<F> are called as the F they point at). Which callables run is
// still the operand's origins'. A function or a closure named at the call is one whatever its language calls its type
// (Ruby's Proc and UnboundMethod are classes).
func (a *fn) holdsFunction(x model.Operand) bool {
	if a.functionTyped(x) || a.namesFunction(x) {
		return true
	}
	t := a.seenThrough(x)
	ty := &a.b.Types
	switch a.kind(t) {
	case model.TypePointer:
		t = ty.Elem[t]
	case model.TypeInstance:
		arg, ok := a.instanceArg(t)
		if !ok {
			return false
		}
		t = arg
	case model.TypeInvalid, model.TypeArray, model.TypeBasic, model.TypeChan, model.TypeFunc, model.TypeInterface,
		model.TypeIntersection, model.TypeLiteral, model.TypeMap, model.TypeMemberType, model.TypeMeta, model.TypeNamed,
		model.TypeParam, model.TypeSlice, model.TypeStruct, model.TypeTuple, model.TypeUnion, model.TypeUnresolved,
		model.TypeVariant:
		return false // holds no function the invocation calls (a function type itself is functionTyped's)
	}
	if a.kind(t) == model.TypeNamed {
		t = ty.Elem[t]
	}
	return a.kind(t) == model.TypeFunc
}

// namesFunction reports whether operand x is a function or a closure written there, seen through a conversion to an interface.
func (a *fn) namesFunction(x model.Operand) bool {
	o := &a.b.Ops
	for steps := 0; a.valid(x) && steps < len(o.Kind); steps++ {
		a.w.Add(1)
		if o.Kind[x] != model.OpConvert || model.ConvertKind(o.Sub[x]) != model.ConvertToInterface {
			return o.Kind[x] == model.OpFuncRef || o.Kind[x] == model.OpClosure
		}
		x = o.A[x]
	}
	return false
}

// mayHaveMethods reports whether operand x's static type (through a conversion to an interface and pointers) may
// have methods: a named type (but one the translator states has none, TypeNoMethods), an interface, or a type the
// body does not state. A basic type or an unnamed composite has none.
func (a *fn) mayHaveMethods(x model.Operand) bool {
	t := a.seenThrough(x)
	for steps := 0; a.kind(t) == model.TypePointer && steps < len(a.b.Types.Kind); steps++ {
		a.w.Add(1)
		t = a.b.Types.Elem[t]
	}
	switch a.kind(t) {
	case model.TypeNamed:
		return a.b.Types.Flags[t]&model.TypeNoMethods == 0 // a named type the translator states has no method has none
	case model.TypeInstance, model.TypeInterface, model.TypeParam, model.TypeUnresolved, model.TypeInvalid,
		model.TypeIntersection, model.TypeLiteral, model.TypeMemberType, model.TypeMeta, model.TypeVariant:
		return true // the newer kinds' method sets are not read by this step: they may have methods
	case model.TypeBasic, model.TypePointer, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan, model.TypeFunc,
		model.TypeStruct, model.TypeTuple, model.TypeUnion:
	}
	return false
}

// invocations visits what rule s says the library invokes at call op i, per operand: a stated callback (cb), or an
// input the rule only says is invoked (cb nil).
func (a *fn) invocations(i int, s *catalog.Summary, visit func(slot uint32, cb *catalog.Callback)) {
	catalog.Invocations(s, callPositions{a: a, i: i}, visit)
}

// receiverSlot is the operand slot of a call's receiver.
const receiverSlot = 1

// unstatedMethod reports whether rule s says the library invokes an operand of call op i that is no function
// value and names no method: which method runs is not stated, so the call is a gap (OpenDispatch), unless the
// operand's type has no methods or it is nil (a block that isn't given): nothing is invoked.
func (a *fn) unstatedMethod(i int, s *catalog.Summary) bool {
	found := false
	a.invocations(i, s, func(slot uint32, cb *catalog.Callback) {
		x := a.operand(i, slot)
		if (cb == nil || cb.Method == nil && cb.MemberOf() == "") && !a.nilConstant(x) && !a.holdsFunction(x) &&
			(slot == receiverSlot || a.mayHaveMethods(x)) { // a receiver has methods, also where no type is known of it
			found = true
		}
	})
	return found
}

// ParamTypes are the declared parameter types of the function value at operand slot slot (through a conversion
// to an interface and a named function type): per parameter its named type's identity (a generic instance by its
// generic), a zero Callee for a parameter of any other type; ok false when the operand's function type is not stated.
func (c callPositions) ParamTypes(slot uint32) ([]catalog.Callee, bool) {
	a := c.a
	t := a.seenThrough(a.operand(c.i, slot))
	if a.kind(t) == model.TypeNamed {
		t = a.b.Types.Elem[t]
	}
	if a.kind(t) != model.TypeFunc {
		return nil, false
	}
	ty := &a.b.Types
	var out []catalog.Callee
	sp := ty.Members[t]
	for m := sp.Off; m < sp.Off+sp.N; m++ {
		a.w.Add(1)
		if a.b.TypeMembers.Kind[m] != model.MemberParam {
			continue
		}
		var id catalog.Callee
		if p := a.b.TypeMembers.Type[m]; a.kind(p) == model.TypeNamed || a.kind(p) == model.TypeInstance {
			if s := ty.Sym[p]; s != model.NoSym && int(s) < len(a.b.Syms.Kind) {
				str := func(x model.StrIx) string {
					if x == model.NoStr {
						return ""
					}
					return a.b.Strings.At(x)
				}
				id = catalog.Callee{Pkg: str(a.b.Syms.Pkg[s]), Recv: str(a.b.Syms.Recv[s]), Name: catalogueName(str(a.b.Syms.Name[s]), str(a.b.Syms.Overload[s]))}
			}
		}
		out = append(out, id)
	}
	return out, true
}
