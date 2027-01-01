package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"slices"
)

// Call result typing (LANG2 note §1.2): a call yields its resolved callee's declared
// result, its generics instantiated by the call's explicit type arguments, else by direct inference (an argument's
// type at a position where the parameter's type is the type parameter, in an array, a promise or another instance of
// one type, or a callback's parameters and result). Overloads are chosen by the number and the primitive types of the
// arguments the call passes (overload); where several remain the result is not established. A type parameter nothing
// instantiates leaves the result not established.

// callResult is the type a call of c with args yields; typeArgs are the call's explicit type arguments.
func (f *fn) callResult(c callee, args []model.ValIx, typeArgs []model.TypeIx) model.TypeIx {
	sig, params, bounds, left := f.signature(c, args, typeArgs)
	if len(left) > 0 {
		f.sharedContext(left, args, typeArgs)
		return f.sharedResult(left, args, typeArgs)
	}
	if sig == model.NoType {
		return f.unknown()
	}
	if params == nil {
		params = f.typeParamsIn(sig)
	}
	sub := tsubst{}
	pts := paramTypes(f, sig)
	for i, p := range pts {
		if _, cb := f.closures[argAt(args, i)]; i < len(args) && !cb {
			f.unify(p, f.vt[args[i]], sub)
		}
	}
	for i, p := range pts {
		d, cb := f.closures[argAt(args, i)]
		if !cb {
			continue
		}
		// a callback typed in the context its parameter gives (its result instantiates what it names)
		ctx := paramTypes(f, f.callSignature(f.functionTerm(f.subst(p, sub)), f.arity(d)))
		f.g.ctx[d] = f.exportAll(ctx) // its destructured parameters read it
		f.unify(p, f.staticFunc(f.m.decls[d].node, ctx, &sctx{bodies: true}), sub)
	}
	fixUninferred(params, sub, bounds)
	f.contextualize(paramTypes(f, f.subst(sig, sub)), args)
	return f.subst(f.resultType(sig), sub)
}

// fixUninferred instantiates each of params nothing instantiated in sub: by its bound (tloc's bounds), else not
// established.
func fixUninferred(params []string, sub, bounds tsubst) {
	for _, n := range params {
		if _, ok := sub[n]; ok {
			continue
		}
		if b, ok := bounds[n]; ok {
			sub[n] = b
			continue
		}
		sub[n] = model.NoType // a parameter of the callee nothing instantiated: not established
	}
}

// argAt is argument i (NoOp past the last).
func argAt(args []model.ValIx, i int) model.ValIx {
	if i < len(args) {
		return args[i]
	}
	return model.NoOp
}

// contextualize gives each closure passed as an argument the parameter types of the function type its parameter
// expects (contextual typing: arr.map(x => x.id) types x by Array's map): its body, translated after this one in
// the function group, declares them for its unannotated parameters.
func (f *fn) contextualize(params []model.TypeIx, args []model.ValIx) {
	for i, a := range args {
		d, ok := f.closures[a]
		if !ok || i >= len(params) {
			continue
		}
		sig := f.callSignature(f.functionTerm(params[i]), f.arity(d))
		if sig == model.NoType {
			continue
		}
		f.g.ctx[d] = f.exportAll(paramTypes(f, sig))
	}
}

// exportAll is ts as ptypes.
func (f *fn) exportAll(ts []model.TypeIx) []*ptype {
	out := make([]*ptype, len(ts))
	for i, t := range ts {
		out[i] = f.export(t)
	}
	return out
}

// functionTerm is the term of t a function value fits: t itself, or the one callable term of a union (a callback
// that may be undefined).
func (f *fn) functionTerm(t model.TypeIx) model.TypeIx {
	sp, ok := f.tb.specs[t]
	if !ok || sp.Kind != model.TypeUnion {
		return t
	}
	for _, m := range sp.Members {
		if ms, ok := f.tb.specs[m.Type]; ok && ms.Kind != model.TypeBasic {
			return m.Type
		}
	}
	return t
}

// arity is the number of parameters closure d declares, as its syntax writes them (a closure's parameters are no
// declarations of the module: the body declares them as locals). A this parameter is none.
func (f *fn) arity(d int) int {
	n := f.m.decls[d].node
	if n == noNode {
		return 0
	}
	if f.s.child(n, "parameter") != noNode {
		return 1 // x => …
	}
	k := 0
	for _, p := range f.s.children(f.s.child(n, "parameters")) {
		if f.s.k(p) == "required_parameter" && f.s.text(f.s.child(p, "pattern")) == "this" {
			continue
		}
		k++
	}
	return k
}

// contextParam is the type the code around this closure gives its parameter pos (context; not established when it gives
// none).
func (f *fn) contextParam(pos uint32) model.TypeIx {
	ps, ok := f.context(f.decl)
	if !ok || int(pos) >= len(ps) {
		return f.unknown()
	}
	return ps[pos]
}

// signature is the signature a call of c with args runs: the overload of its declarations the arguments select
// (overload), instantiated by the explicit type arguments; else the call signature of the callee value's type the
// arguments select the same way (callOverloads: a function type's, an interface's, a type literal's, an
// intersection's). params are the type parameters the
// signature's declaration names (inference fills those the type arguments do not). Where the arguments leave several
// overloads, any of which may be the one run, the signature is NoType and left are those overloads.
func (f *fn) signature(c callee, args []model.ValIx, typeArgs []model.TypeIx) (sig model.TypeIx, params []string, bounds tsubst, left []overloadSig) {
	if left := f.overload(c, args); len(left) == 1 {
		l := left[0]
		return f.subst(l.t, l.l.bind(typeArgs)), l.l.typeParams(), f.bounds(l.l), nil
	} else if len(left) > 1 {
		return model.NoType, nil, nil, left
	}
	if c.decl >= 0 {
		// a callable of the file: its own type parameters, those the call's type arguments name bound in order
		tps := f.ownTypeParams(c.decl)
		if len(tps) == 0 {
			return model.NoType, nil, nil, nil
		}
		sub := tsubst{}
		for i, n := range tps {
			if i < len(typeArgs) {
				sub[n] = typeArgs[i]
			}
		}
		return f.subst(f.w.declType(c.decl), sub), tps, nil, nil
	}
	if c.v == model.NoOp {
		return model.NoType, nil, nil, nil
	}
	switch left := f.selectOverload(f.callOverloads(f.vt[c.v]), len(args), f.argTypes(args)); len(left) {
	case 0:
		return model.NoType, nil, nil, nil
	case 1:
		return left[0].t, nil, nil, nil
	default:
		return model.NoType, nil, nil, left
	}
}

// argTypes is the type of each of args, as selectOverload reads them.
func (f *fn) argTypes(args []model.ValIx) func(int) model.TypeIx {
	return func(i int) model.TypeIx { return f.vt[args[i]] }
}

// overloadSig is an overload of a callee: its declaration and its type as the callee is read. A call signature of
// the callee value's type (callOverloads) has no declaration of its own (l.fr nil): no type parameters of its
// declaration, no explicit type arguments bound by it.
type overloadSig struct {
	l tloc
	t model.TypeIx
}

// declared reports an overload declared by a declaration of the callee.
func (o overloadSig) declared() bool { return o.l.fr != nil }

// sig is o's signature with the call's explicit type arguments typeArgs bound to its declaration's type parameters.
func (o overloadSig) sig(f *fn, typeArgs []model.TypeIx) model.TypeIx {
	if !o.declared() {
		return o.t
	}
	return f.subst(o.t, o.l.bind(typeArgs))
}

// typeParams are the type parameters o's result is instantiated over: its declaration's, else those sig mentions.
func (o overloadSig) typeParams(f *fn, sig model.TypeIx) []string {
	if !o.declared() {
		return f.typeParamsIn(sig)
	}
	return o.l.typeParams()
}

// bounds are the constraints of o's declaration's type parameters (bounds); none without a declaration.
func (o overloadSig) bounds(f *fn) tsubst {
	if !o.declared() {
		return nil
	}
	return f.bounds(o.l)
}

// declOverloads are the overloads c's declarations fds state (sigs: their types as the callee is read, by position),
// in declaration order: the overload signatures where there are any (an overloaded function's implementation
// signature is none a call may select), else every callable declaration.
func (f *fn) declOverloads(fds []tloc, sigs []model.TypeIx) []overloadSig {
	signatures := false
	for _, d := range fds {
		signatures = signatures || d.kind() == model.DeclCallable && d.flags()&model.DeclTypeOnly != 0
	}
	var out []overloadSig
	for i, d := range fds {
		if d.kind() != model.DeclCallable || signatures && d.flags()&model.DeclTypeOnly == 0 {
			continue
		}
		dt := f.ftype(d.fr, d.typ(), nil)
		if i < len(sigs) {
			dt = sigs[i]
		}
		out = append(out, overloadSig{l: d, t: dt})
	}
	return out
}

// overload is the overload of c's declarations (c.fds, in declaration order) a call with args runs: one, or, where
// the call does not establish which, every one it may run (none: no overload admits the call). TypeScript's overload
// resolution takes the first signature whose parameters admit the arguments; an overloaded function's implementation
// signature is none a call may select. A signature the argument count or a primitive argument type rules out (fits)
// is no candidate (selectOverload). The first candidate is the one run when it surely admits the arguments or is the
// only one.
func (f *fn) overload(c callee, args []model.ValIx) []overloadSig {
	return f.selectOverload(f.declOverloads(c.fds, c.sigs), len(args), f.argTypes(args))
}

// selectOverload is the overloads among cands (in order) a call of nargs arguments of types argType(i) may run: those
// the argument count and the arguments' primitive types admit (fits), up to the first that surely admits them (the
// one TypeScript runs); the first alone when it surely admits them or is the only one.
func (f *fn) selectOverload(cands []overloadSig, nargs int, argType func(int) model.TypeIx) []overloadSig {
	if len(cands) == 1 && !cands[0].declared() {
		return cands // the callee's type is one function type: its signature, as written
	}
	var left []overloadSig
	for _, o := range cands {
		if !admits(f, o.t, nargs) {
			continue
		}
		fit := f.fits(o, nargs, argType)
		if fit == fitNo {
			continue
		}
		left = append(left, o)
		if len(left) == 1 && fit == fitSure {
			break
		}
	}
	return left
}

// sharedContext types the callbacks among args where the call's overloads left (several) give them a context: each
// parameter of a callback is typed by its parameter's function type where every overload agrees on that position, and
// not established where they differ (filter's two overloads both pass a predicate the array's element, its index and
// the array; reduce's overloads with an initial value both pass the element second, but the accumulator first as the
// element in one and as the initial value's type in the other). A callback whose parameter no overload's signature
// gives as a function has no context.
func (f *fn) sharedContext(left []overloadSig, args []model.ValIx, typeArgs []model.TypeIx) {
	for i, a := range args {
		d, cb := f.closures[a]
		if !cb {
			continue
		}
		var ctx []model.TypeIx
		for k, o := range left {
			ps := paramTypes(f, f.instantiated(o, args, typeArgs))
			if i >= len(ps) {
				ctx = nil
				break
			}
			this := paramTypes(f, f.callSignature(f.functionTerm(ps[i]), f.arity(d)))
			if this == nil {
				ctx = nil
				break
			}
			if k == 0 {
				ctx = slices.Clone(this)
				continue
			}
			for j := range ctx {
				if j >= len(this) {
					ctx[j] = f.unknown()
				} else {
					ctx[j] = f.meet(ctx[j], this[j])
				}
			}
		}
		if ctx != nil {
			f.g.ctx[d] = f.exportAll(ctx) // its destructured parameters read it
		}
	}
}

// instantiated is overload o's signature with its type parameters given by the arguments other than callbacks, else by their bounds.
func (f *fn) instantiated(o overloadSig, args []model.ValIx, typeArgs []model.TypeIx) model.TypeIx {
	sig := o.sig(f, typeArgs)
	sub := tsubst{}
	for i, p := range paramTypes(f, sig) {
		if _, cb := f.closures[argAt(args, i)]; i < len(args) && !cb {
			f.unify(p, f.vt[args[i]], sub)
		}
	}
	fixUninferred(o.typeParams(f, sig), sub, o.bounds(f))
	return f.subst(sig, sub)
}

// sharedResult is the result type of a call whose arguments leave several overloads: what every one's result agrees
// on (meet). filter's two overloads both give an array, so the call's result is an array of an element not
// established; find's both give a union with undefined. Each overload's result is instantiated as callResult
// instantiates one, by the arguments other than callbacks (a callback's result instantiates nothing here: which
// overload's context it is typed in is not known).
func (f *fn) sharedResult(left []overloadSig, args []model.ValIx, typeArgs []model.TypeIx) model.TypeIx {

	out := model.NoType
	for _, o := range left {
		r := f.resultType(f.instantiated(o, args, typeArgs))
		if out == model.NoType {
			out = r
			continue
		}
		out = f.meet(out, r)
	}
	return out
}

// meet is the type two results agree on: the type itself where they are one; an array, a slice or a union of the
// members they agree on where both are one of that shape (a union member by member, in order); two instances of one
// generic type are that type of the arguments they agree on; not established otherwise.
func (f *fn) meet(a, b model.TypeIx) model.TypeIx {
	if a == b {
		return a
	}
	sa, ok1 := f.tb.specs[a]
	sb, ok2 := f.tb.specs[b]
	if !ok1 || !ok2 {
		return f.unknown()
	}
	if sa.Kind != sb.Kind {
		return f.meetGeneric(a, sa, b, sb)
	}
	switch sa.Kind {
	case model.TypeArray, model.TypeSlice:
		if sa.Len != sb.Len {
			return f.unknown()
		}
		sp := sa
		sp.Elem = f.meet(sa.Elem, sb.Elem)
		return f.tb.Type(sp)
	case model.TypeUnion:
		if len(sa.Members) != len(sb.Members) {
			return f.unknown()
		}
		sp := sa
		sp.Members = make([]model.MemberSpec, len(sa.Members))
		for i, m := range sa.Members {
			if m.Kind != sb.Members[i].Kind || m.Name != sb.Members[i].Name {
				return f.unknown()
			}
			m.Type = f.meet(m.Type, sb.Members[i].Type)
			sp.Members[i] = m
		}
		return f.tb.Type(sp)
	case model.TypeInstance:
		if sa.Sym == model.NoSym || f.tb.syms[sa.Sym] != f.tb.syms[sb.Sym] || len(sa.Members) != len(sb.Members) {
			return f.unknown()
		}
		sp := sa
		sp.Members = make([]model.MemberSpec, len(sa.Members))
		for i, m := range sa.Members {
			m.Type = f.meet(m.Type, sb.Members[i].Type)
			sp.Members[i] = m
		}
		return f.tb.Type(sp)
	case model.TypeBasic, model.TypeChan, model.TypeFunc, model.TypeInterface, model.TypeIntersection,
		model.TypeLiteral, model.TypeMap, model.TypeMemberType, model.TypeMeta, model.TypeNamed, model.TypeParam,
		model.TypePointer, model.TypeStruct, model.TypeTuple, model.TypeUnresolved, model.TypeVariant, model.TypeInvalid:
	}
	return f.unknown()
}

// meetGeneric is the type a generic type written bare (a) and an instance of it (b), in either order, agree on: the
// generic named type, its type arguments not established by the instance's (route's two overloads give IRoute<T>
// and IRoute: an IRoute either way). Any other pair agrees on nothing established.
func (f *fn) meetGeneric(a model.TypeIx, sa model.TypeSpec, b model.TypeIx, sb model.TypeSpec) model.TypeIx {
	if sa.Kind == model.TypeInstance {
		a, sa, sb = b, sb, sa // a is the bare generic: the instance's own index is not the answer
	}
	if sa.Kind == model.TypeNamed && sb.Kind == model.TypeInstance && f.tb.syms[sa.Sym] == f.tb.syms[sb.Sym] {
		return a
	}
	return f.unknown()
}

// fit is whether a signature's parameters admit a call's arguments.
type fit uint8

const (
	fitMaybe fit = iota // not decided: an argument's or a parameter's type does not fix a primitive
	fitSure             // every argument is of the primitive its parameter declares
	fitNo               // an argument is of a primitive other than the one its parameter declares
)

// fits is whether overload o admits a call's nargs arguments of types argType(i), by their primitive types
// (primitiveOf): an argument and its parameter both of a primitive, the same one or not, decide it. A parameter that
// is one of o's declaration's own type parameters is decided by its constraint: none admits every argument; a
// primitive one decides as that primitive does (route<T extends string>(prefix: T) surely admits "/book"). Any other
// pair leaves it open.
func (f *fn) fits(o overloadSig, nargs int, argType func(int) model.TypeIx) fit {
	ps := paramTypes(f, o.t)
	out := fitSure
	for i := 0; i < nargs; i++ {
		if i >= len(ps) {
			return fitMaybe // past the declared parameters: a rest parameter's elements
		}
		p := ps[i]
		if c, own := f.ownConstraint(o, p); own {
			if c == model.NoType {
				continue // an unconstrained type parameter: any argument instantiates it
			}
			p = c
		}
		pk, ok1 := f.primitiveOf(p)
		ak, ok2 := f.primitiveOf(argType(i))
		switch {
		case ok1 && ok2 && pk != ak:
			return fitNo
		case !ok1 || !ok2:
			out = fitMaybe
		}
	}
	return out
}

// ownConstraint is the constraint of t where t is one of o's declaration's own type parameters (NoType: it has
// none); own is false for any other type, and for an overload with no declaration.
func (f *fn) ownConstraint(o overloadSig, t model.TypeIx) (c model.TypeIx, own bool) {
	sp, ok := f.tb.specs[t]
	if !ok || sp.Kind != model.TypeParam || !o.declared() {
		return model.NoType, false
	}
	d := o.l
	n := f.tb.syms[sp.Sym].Name
	for _, k := range d.fr.children(model.DeclIx(d.row)) {
		ds := &d.fr.f.Decls
		if ds.Kind[k] != model.DeclTypeParam || d.fr.str(ds.Name[k]) != n {
			continue
		}
		if ds.Type[k] == model.NoType {
			return model.NoType, true
		}
		return f.ftype(d.fr, ds.Type[k], nil), true
	}
	return model.NoType, false
}

// primitiveOf is the primitive type t fixes: a string, number, boolean or bigint type, or a literal of one.
func (f *fn) primitiveOf(t model.TypeIx) (model.BasicKind, bool) {
	sp, ok := f.tb.specs[f.reduce(t)]
	if ok && sp.Kind == model.TypeLiteral {
		sp, ok = f.tb.specs[sp.Elem]
	}
	if !ok || sp.Kind != model.TypeBasic || !overloadPrimitives[sp.Basic] {
		return model.BasicInvalid, false
	}
	return sp.Basic, true
}

// overloadPrimitives are the basic kinds of TypeScript's primitive types string, number, boolean and bigint: a value
// of one is of no other (null, undefined, any and unknown types admit more than one).
var overloadPrimitives = map[model.BasicKind]bool{model.BasicString: true, model.BasicFloat: true, model.BasicBool: true,
	model.BasicBigInt: true}

// callSignature is the signature a function passed where a value of type t is expected is typed in (its contextual
// signature), the function declaring nargs parameters: t's one call signature (a function type's, admitting any
// number); among several, the one admitting nargs, or their first where every one admitting it has the same
// parameter types (TypeScript's contextual signature of several is their intersection, none when their parameters
// differ). None where they differ: the callback's parameters are not established, never the first signature's.
func (f *fn) callSignature(t model.TypeIx, nargs int) model.TypeIx {
	sigs, _ := f.callSignatures(t)
	if len(sigs) == 1 {
		return sigs[0] // the one way to call it: a function may leave out parameters it does not read
	}
	out := model.NoType
	for _, s := range sigs {
		if !admits(f, s, nargs) {
			continue
		}
		if out == model.NoType {
			out = s
			continue
		}
		if !slices.Equal(paramTypes(f, out), paramTypes(f, s)) {
			return model.NoType
		}
	}
	return out
}

// lastSignature is the signature a type operator inferring from a function type reads (ReturnType, Parameters):
// TypeScript infers from the last of several call signatures. Signatures of several declarations of a named type
// (merged interfaces, ordered by the declarations' order across files) give none: which is last is not read here.
func (f *fn) lastSignature(t model.TypeIx) model.TypeIx {
	sigs, merged := f.callSignatures(t)
	if len(sigs) == 0 || merged {
		return model.NoType
	}
	return sigs[len(sigs)-1]
}

// callOverloads are the call signatures of a value of type t as the overloads of a call (overloadSig, no declaration
// of their own): a function type's one, an interface's or type literal's call signatures in order, an
// intersection's members' in order.
func (f *fn) callOverloads(t model.TypeIx) []overloadSig {
	sigs, _ := f.callSignatures(t)
	out := make([]overloadSig, len(sigs))
	for i, s := range sigs {
		out[i] = overloadSig{t: s}
	}
	return out
}

// callSignatures are the call signatures of a value of type t, in the order TypeScript reads them: a function type's
// one; an interface's or type literal's in declaration order; a named type's, those of each of its declarations;
// an intersection's, its members' in order. merged reports signatures from more than one declaration of a named type.
func (f *fn) callSignatures(t model.TypeIx) (sigs []model.TypeIx, merged bool) {
	return f.signaturesIn(t, nil)
}

// signaturesIn is callSignatures inside the declarations' expansions ex.
func (f *fn) signaturesIn(t model.TypeIx, ex expansion) (out []model.TypeIx, merged bool) {
	t = f.reduce(t)
	sp, ok := f.tb.specs[t]
	if !ok {
		return nil, false
	}
	switch sp.Kind {
	case model.TypeFunc:
		return []model.TypeIx{t}, false
	case model.TypeInterface:
		for _, m := range sp.Members {
			if m.Kind == model.MemberCallSignature {
				out = append(out, m.Type)
			}
		}
	case model.TypeNamed, model.TypeInstance:
		s := f.tb.syms[sp.Sym]
		in, ok := f.enter(ex, tname{pkg: s.Pkg, recv: s.Recv, name: s.Name}, f.typeArgs(t))
		if !ok {
			return nil, false // the declaration inside its own expansion: a circular alias
		}
		from := 0
		for _, p := range f.typeDecls(s) {
			if p.kind() != model.DeclTypeDecl {
				continue
			}
			c, m := f.signaturesIn(f.ftype(p.fr, p.typ(), p.bind(f.typeArgs(t))), in)
			if len(c) > 0 {
				from++
				out = append(out, c...)
				merged = merged || m
			}
		}
		merged = merged || from > 1
	case model.TypeIntersection:
		for _, m := range sp.Members {
			c, mg := f.signaturesIn(m.Type, ex)
			out = append(out, c...)
			merged = merged || mg
		}
	case model.TypeArray, model.TypeBasic, model.TypeChan, model.TypeLiteral, model.TypeMap, model.TypeMemberType, model.TypeMeta, model.TypeParam, model.TypePointer, model.TypeSlice, model.TypeStruct, model.TypeTuple, model.TypeUnion, model.TypeUnresolved, model.TypeVariant, model.TypeInvalid:
	}
	return out, merged
}

// paramTypes are a signature's parameter types in order.
func paramTypes(f *fn, sig model.TypeIx) []model.TypeIx {
	var out []model.TypeIx
	for _, m := range f.tb.specs[sig].Members {
		if m.Kind == model.MemberParam {
			out = append(out, m.Type)
		}
	}
	return out
}

// admits reports whether signature sig accepts nargs arguments: at least its required parameters and at most all
// of them (any number past them for a rest parameter); nargs < 0 admits any signature.
func admits(f *fn, sig model.TypeIx, nargs int) bool {
	sp, ok := f.tb.specs[sig]
	if !ok || sp.Kind != model.TypeFunc {
		return false
	}
	if nargs < 0 {
		return true // any number of arguments: the first signature
	}
	required, total := 0, 0
	for _, m := range sp.Members {
		if m.Kind != model.MemberParam {
			continue
		}
		total++
		if m.Flags&model.MemberOptional == 0 {
			required = total
		}
	}
	if sp.Flags&model.TypeVariadic != 0 && total > 0 {
		return nargs >= required-1
	}
	return nargs >= required && nargs <= total
}

// unify records in sub what type parameters of p an argument of type a instantiates (direct inference): p a type
// parameter takes a's type (the first argument that names it wins); arrays, promises and instances of one type
// are matched part by part, function types parameter by parameter and by their results, as deep as both are
// written (each step takes parts of p and a: the body's interned types never contain themselves).
func (f *fn) unify(p, a model.TypeIx, sub tsubst) {
	f.unifyIn(p, a, sub, map[[2]model.TypeIx]bool{})
}

// unifyIn is unify matching each pair of parts once (seen): a pair met again instantiates nothing more, the first
// argument naming a parameter having won.
func (f *fn) unifyIn(p, a model.TypeIx, sub tsubst, seen map[[2]model.TypeIx]bool) {
	ps, ok1 := f.tb.specs[p]
	as, ok2 := f.tb.specs[a]
	if !ok1 || !ok2 || !f.established(a) && as.Kind != model.TypeFunc || seen[[2]model.TypeIx{p, a}] {
		return
	}
	seen[[2]model.TypeIx{p, a}] = true
	switch ps.Kind {
	case model.TypeParam:
		n := f.tb.syms[ps.Sym].Name
		if _, done := sub[n]; !done {
			sub[n] = f.widen(a)
		}
	case model.TypeSlice:
		if as.Kind == model.TypeSlice {
			f.unifyIn(ps.Elem, as.Elem, sub, seen)
		}
	case model.TypeInstance:
		if as.Kind == model.TypeSlice && arrayLikes[f.tb.syms[ps.Sym].Name] && f.tb.syms[ps.Sym].Pkg == "globalThis" {
			if pa := f.typeArgs(p); len(pa) > 0 {
				f.unifyIn(pa[0], as.Elem, sub, seen) // an array is each of these lib types of its element
			}
			return
		}
		if as.Kind == model.TypeInstance && as.Sym == ps.Sym {
			pa, aa := f.typeArgs(p), f.typeArgs(a)
			for i := range pa {
				if i < len(aa) {
					f.unifyIn(pa[i], aa[i], sub, seen)
				}
			}
		}
	case model.TypeFunc:
		if as.Kind == model.TypeFunc {
			pp, ap := paramTypes(f, p), paramTypes(f, a)
			for i := range pp {
				if i < len(ap) {
					f.unifyIn(pp[i], ap[i], sub, seen)
				}
			}
			f.unifyIn(f.resultType(p), f.resultType(a), sub, seen)
		}
	case model.TypeUnion:
		// T | undefined, Iterable<T> | ArrayLike<T>: each term the argument can be instantiates what it names
		for _, m := range ps.Members {
			f.unifyIn(m.Type, a, sub, seen)
		}
	case model.TypeArray, model.TypeBasic, model.TypeChan, model.TypeInterface, model.TypeIntersection, model.TypeLiteral, model.TypeMap, model.TypeMemberType, model.TypeMeta, model.TypeNamed, model.TypePointer, model.TypeStruct, model.TypeTuple, model.TypeUnresolved, model.TypeVariant, model.TypeInvalid:
	}
}

// arrayLikes are the lib types an array is an instance of for inference: their first type argument is its element.
var arrayLikes = map[string]bool{"Array": true, "ReadonlyArray": true, "ArrayLike": true, "Iterable": true,
	"IterableIterator": true, "ConcatArray": true, "Iterator": true}

// widen is the type a literal argument instantiates a type parameter with: its primitive type.
func (f *fn) widen(t model.TypeIx) model.TypeIx {
	if sp, ok := f.tb.specs[t]; ok && sp.Kind == model.TypeLiteral {
		return sp.Elem
	}
	return t
}

// subst is t with sub's type parameters replaced (a parameter mapped to NoType becomes not established), as deep as
// t is written.
func (f *fn) subst(t model.TypeIx, sub tsubst) model.TypeIx {
	if len(sub) == 0 {
		return t
	}
	return f.substIn(t, sub, map[model.TypeIx]model.TypeIx{})
}

// substIn is subst with done, the parts already replaced (a part shared by several is replaced once; the body's
// interned types never contain themselves).
func (f *fn) substIn(t model.TypeIx, sub tsubst, done map[model.TypeIx]model.TypeIx) model.TypeIx {
	sp, ok := f.tb.specs[t]
	if !ok {
		return t
	}
	if v, ok := done[t]; ok {
		return v
	}
	v := f.replace(t, sp, sub, done)
	done[t] = v
	return v
}

// replace is substIn's replacement of t, of spec sp.
func (f *fn) replace(t model.TypeIx, sp model.TypeSpec, sub tsubst, done map[model.TypeIx]model.TypeIx) model.TypeIx {
	if sp.Kind == model.TypeParam {
		if v, ok := sub[f.tb.syms[sp.Sym].Name]; ok {
			if v == model.NoType {
				return f.unknown()
			}
			return v
		}
		return t
	}
	changed := false
	out := sp
	out.Members = append([]model.MemberSpec(nil), sp.Members...)
	if sp.Elem != model.NoType {
		if out.Elem = f.substIn(sp.Elem, sub, done); out.Elem != sp.Elem {
			changed = true
		}
	}
	if sp.Key != model.NoType {
		if out.Key = f.substIn(sp.Key, sub, done); out.Key != sp.Key {
			changed = true
		}
	}
	for i := range out.Members {
		if v := f.substIn(out.Members[i].Type, sub, done); v != out.Members[i].Type {
			out.Members[i].Type, changed = v, true
		}
	}
	if !changed {
		return t
	}
	return f.tb.Type(out)
}

// explicitTypeArgs are call n's type arguments (f<T>(…)).
func (f *fn) explicitTypeArgs(n nid) []model.TypeIx {
	ta := f.s.child(n, "type_arguments")
	if ta == noNode {
		return nil
	}
	var out []model.TypeIx
	for _, a := range f.s.children(ta) {
		out = append(out, f.w.typ(a))
	}
	return out
}

// typeParamsIn are the names of the type parameters type t mentions (a signature whose declaration is not known:
// a call signature or a function type), as deep as t is written.
func (f *fn) typeParamsIn(t model.TypeIx) []string {
	return f.paramsIn(t, nil, map[model.TypeIx]bool{})
}

// paramsIn is typeParamsIn reading each part once (seen: the body's interned types never contain themselves, and a
// part shared by several names its parameters at its first).
func (f *fn) paramsIn(t model.TypeIx, into []string, seen map[model.TypeIx]bool) []string {
	sp, ok := f.tb.specs[t]
	if !ok || seen[t] {
		return into
	}
	seen[t] = true
	if sp.Kind == model.TypeParam {
		return append(into, f.tb.syms[sp.Sym].Name)
	}
	for _, x := range []model.TypeIx{sp.Elem, sp.Key} {
		if x != model.NoType {
			into = f.paramsIn(x, into, seen)
		}
	}
	for _, m := range sp.Members {
		into = f.paramsIn(m.Type, into, seen)
	}
	return into
}

// ownTypeParams are the names of the type parameters callable declaration d of the file declares itself, in order.
func (f *fn) ownTypeParams(d int) []string {
	var out []string
	for j := d + 1; j < len(f.m.decls) && f.m.decls[j].parent == d; j++ {
		if p := &f.m.decls[j]; p.kind == model.DeclTypeParam {
			out = append(out, p.name)
		}
	}
	return out
}
