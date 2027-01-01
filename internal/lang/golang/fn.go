package golang

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// fn translates one callable body.
type fn struct {
	t         *unitTrans
	b         *translate.Body
	st        *stats
	file      *ast.File
	top       string        // the top-level callable's name: closures are named after it
	facts     *closureFacts // the top-level callable's closure ordinals, captures, defers and escapes
	captures  map[types.Object]model.LocalIx
	results   []model.LocalIx          // named result locals
	rtypes    []types.Type             // result types
	fall      model.BlockIx            // the next clause's body inside a switch clause (fallthrough)
	jobs      []closureJob             // closures met, translated after this body
	tags      map[model.LocalIx]string // unresolved module a local's value comes from
	vtags     map[model.ValIx]string   // unresolved module a value comes from
	override  map[types.Object]model.LocalIx
	defers    bool                           // the body has a defer statement: its exits run deferred calls (cleanup)
	fuse      lang.Fuse                      // the MaxOpsPerCallable fuse of the body
	declTypes map[types.Object]ast.Expr      // the type expression of each declared variable
	ltypes    map[model.LocalIx]model.TypeIx // the type each local was declared with
	err       error
}

// closureJob is a closure to translate after its parent: a function literal, or the closure the compiler makes for
// a builtin called by a go or defer statement (stmt, call and builtin set, params its operand types).
type closureJob struct {
	lit      *ast.FuncLit
	ord      uint32
	captures []types.Object
	stmt     ast.Stmt
	call     *ast.CallExpr
	builtin  string
	params   []*types.Var
}

func (t *unitTrans) newFn(origin int, file *ast.File, top string, facts *closureFacts, st *stats) *fn {
	b := translate.NewBody(ID, origin)
	b.AllowOpenWithoutReason() // Go's Open ops and exits carry no Provenance.Why
	return &fn{t: t, b: b, st: st, file: file, top: top, facts: facts,
		captures: map[types.Object]model.LocalIx{}, tags: map[model.LocalIx]string{}, vtags: map[model.ValIx]string{},
		override: map[types.Object]model.LocalIx{}, fall: model.NoBlock, declTypes: map[types.Object]ast.Expr{},
		ltypes: map[model.LocalIx]model.TypeIx{}, fuse: lang.NewFuse(maxOps)}
}

func (f *fn) fail(format string, args ...any) {
	if f.err == nil {
		f.err = fmt.Errorf(format, args...)
	}
}

// rowProbe, when set (tests only), is called with every construct row as it fires: T2 makes one panic.
var rowProbe func(no uint16)

// walkProbe, when set (tests only), is called with every node a per-body analysis walk visits: the body view and
// the facts translation reads before its descent (TestBodyWalksVisitEachNodeTwice counts them).
var walkProbe func(n ast.Node)

func probeVisit(n ast.Node) {
	if walkProbe != nil && n != nil {
		walkProbe(n)
	}
}

// maxOps is the work budget of one callable body (lang.MaxOpsPerCallable); tests lower it.
var maxOps = lang.MaxOpsPerCallable()

func (f *fn) row(no uint16) {
	f.st.Rows[no]++
	if rowProbe != nil {
		rowProbe(no)
	}
}

// overBudget reports whether the body reached the MaxOpsPerCallable fuse (lang.Fuse); past it nothing more is
// translated, its translation is replaced by an Absent body (absentBody) and the function's sub-unit fails
// (translateFunc).
func (f *fn) overBudget(ast.Node) bool { return f.fuse.Over(f.b.NumOps(), f.t.ru, &f.st.Counters) }

// absentBody is the body stored for callable n when a translation passed the MaxOpsPerCallable fuse
// (translate.AbsentBody, anchored on Go's construct row D14), counted in st. Its exit is Open: nothing translated
// shows whether the function returns.
func (t *unitTrans) absentBody(n ast.Node, st *stats) (*model.Body, error) {
	body, err := translate.AbsentBody(ID, rowByNo(rD14), t.offset(n.Pos()), t.offset(t.end(n)),
		model.ProvOpen(model.BasisSyntax, model.ReasonBudget))
	if err != nil {
		return nil, err
	}
	st.CountBody(body)
	return body, nil
}

func (f *fn) site(n ast.Node) model.Site {
	if n == nil {
		return model.Site{}
	}
	return f.b.Site(f.t.offset(n.Pos()), f.t.offset(f.t.end(n)))
}

// typ maps a type for an op: untyped constants take their default type; an unknown type is unresolved.
func (f *fn) typ(t types.Type) model.TypeIx {
	if t == nil {
		return f.t.typeOf(f.b, nil)
	}
	if b, ok := t.(*types.Basic); ok && b.Info()&types.IsUntyped != 0 && b.Kind() != types.UntypedNil {
		t = types.Default(t)
	}
	return f.t.typeOf(f.b, t)
}

var typedExact = model.Prov(model.BasisTyped, model.CompletenessExact)
var typedOpen = model.Prov(model.BasisTyped, model.CompletenessOpen)
var syntaxOpen = model.Prov(model.BasisSyntax, model.CompletenessOpen)

// head is the shared part of an op yielding a value of type t: an unknown type makes the op Open.
func (f *fn) head(n ast.Node, t types.Type) model.OpHead {
	p := typedExact
	if isInvalid(t) {
		p = typedOpen
	}
	return model.OpHead{Site: f.site(n), Prov: p, Type: f.typ(t)}
}

// refHead is head for a callee reference (a function reference or a closure), which states why it is Open (model
// validation): refProv.
func (f *fn) refHead(n ast.Node, t types.Type) model.OpHead {
	return model.OpHead{Site: f.site(n), Prov: refProv(t), Type: f.typ(t)}
}

// refProv is the provenance of a callee reference of type t: Open for a type that could not be established
// (ReasonMissingType), else exact.
func refProv(t types.Type) model.Provenance {
	if isInvalid(t) {
		return model.ProvOpen(model.BasisTyped, model.ReasonMissingType)
	}
	return typedExact
}

// headT is head for a type already mapped.
func (f *fn) headT(n ast.Node, t model.TypeIx, p model.Provenance) model.OpHead {
	return model.OpHead{Site: f.site(n), Prov: p, Type: t}
}

// stmtHead is the head of an op that yields no value.
func (f *fn) stmtHead(n ast.Node) model.OpHead {
	return model.OpHead{Site: f.site(n), Prov: typedExact, Type: model.NoType}
}

// semantics is the copy-or-share sub-kind of a store of type t, with its provenance (Open when the type does not
// decide it: a type parameter or an unknown type).
func (f *fn) semantics(t types.Type) (model.AssignSemantics, model.Provenance) {
	share, known := shares(t)
	p := typedExact
	if !known {
		p = typedOpen
	}
	if share {
		return model.AssignReference, p
	}
	return model.AssignCopy, p
}

// declare creates the local slot of a variable. A variable whose type does not resolve takes the type its
// declaration spells (pkg.T, *pkg.T), Open, and is attributed to that type's module.
func (f *fn) declare(obj types.Object, role model.LocalRole, n ast.Node) model.LocalIx {
	name := obj.Name()
	if name == "_" {
		name = ""
	}
	t, module := f.typ(obj.Type()), ""
	if isInvalid(obj.Type()) {
		if e, ok := f.declTypes[obj]; ok {
			if pkg, tn := f.typeName(e); tn != "" {
				t = unresolvedType(f.b, pkg, tn)
				for x, ok := unparen(e).(*ast.StarExpr); ok; x, ok = unparen(x.X).(*ast.StarExpr) {
					t = f.b.Type(model.TypeSpec{Kind: model.TypePointer, Elem: t, Key: model.NoType, Sym: model.NoSym, Len: -1})
				}
			}
			module = f.typeModule(e)
		}
	}
	l := f.b.Local(obj, name, t, role, f.site(n))
	f.ltypes[l] = t
	if module != "" {
		f.tags[l] = module
	}
	return l
}

// typeExprs records the type expressions of a field list's names (parameters, results, receiver).
func (f *fn) typeExprs(fl *ast.FieldList) {
	if fl == nil {
		return
	}
	for _, fld := range fl.List {
		for _, n := range fld.Names {
			if obj := f.t.info.Defs[n]; obj != nil {
				f.declTypes[obj] = fld.Type
			}
		}
	}
}

// useHead is the head of a read of local l holding a variable of type t.
func (f *fn) useHead(n ast.Node, l model.LocalIx, t types.Type) model.OpHead {
	if isInvalid(t) {
		return f.headT(n, f.ltypes[l], typedOpen)
	}
	return f.head(n, t)
}

// local finds the slot of a variable: the iteration copy of a loop variable, a local of this body, or a capture.
func (f *fn) local(obj types.Object) (model.LocalIx, bool) {
	if l, ok := f.override[obj]; ok {
		return l, true
	}
	if l, ok := f.b.LocalOf(obj); ok {
		return l, true
	}
	if l, ok := f.captures[obj]; ok {
		return l, true
	}
	return 0, false
}

// isLocalVar reports whether obj is a variable of a function (not a package-level one or a field).
func (f *fn) isLocalVar(obj types.Object) bool {
	v, ok := obj.(*types.Var)
	if !ok || v.IsField() || v.Pkg() == nil {
		return false
	}
	return v.Parent() != v.Pkg().Scope() && v.Parent() != types.Universe
}

// entry fills the entry block (already open): the receiver, the parameters and the zeroed named results.
func (f *fn) entry(recv *types.Var, ftype *ast.FuncType, sig *types.Signature) {
	f.typeExprs(ftype.Params)
	f.typeExprs(ftype.Results)
	pos := 0
	if recv != nil {
		l := f.declare(recv, model.LocalReceiver, ftype)
		f.b.Ops().Param(f.useHead(ftype, l, recv.Type()), model.ParamReceiver, l, 0)
	}
	for i := 0; i < sig.Params().Len(); i++ {
		v := sig.Params().At(i)
		sub := model.ParamPositional
		if sig.Variadic() && i == sig.Params().Len()-1 {
			sub = model.ParamVariadic
		}
		l := f.declare(v, model.LocalParam, ftype)
		f.b.Ops().Param(f.useHead(ftype, l, v.Type()), sub, l, uint32(pos))
		pos++
	}
	for i := 0; i < sig.Results().Len(); i++ {
		v := sig.Results().At(i)
		f.rtypes = append(f.rtypes, v.Type())
		if v.Name() == "" {
			continue
		}
		l := f.declare(v, model.LocalResult, ftype)
		f.results = append(f.results, l)
		z := f.b.Ops().Zero(f.useHead(ftype, l, v.Type()))
		sem, p := f.semantics(v.Type())
		f.b.Ops().Define(model.OpHead{Site: f.site(ftype), Prov: p, Type: model.NoType}, sem, l, z)
	}
}

func (f *fn) provOf(t types.Type) model.Provenance {
	if isInvalid(t) {
		return typedOpen
	}
	return typedExact
}

// closingBrace is the one-character node of a body's closing brace.
type closingBrace token.Pos

func (c closingBrace) Pos() token.Pos { return token.Pos(c) }
func (c closingBrace) End() token.Pos { return token.Pos(c) + 1 }

// cleanup marks the point the callable's deferred calls run: immediately before a return or an explicit panic exit
// of a callable with a defer statement (after a return's named results are assigned, before they are read).
func (f *fn) cleanup(n ast.Node) {
	if f.defers {
		f.row(rS20)
		f.b.Ops().Cleanup(f.stmtHead(n))
	}
}

// recovered adds the recovered-return block of a callable with a defer statement: where it returns after a
// deferred call recovered a panic. The deferred calls ran; each named result is delivered as it then is, an unnamed
// one as the zero value of its type. Its ops and exit are anchored at the body's closing brace.
func (f *fn) recovered(end ast.Node) {
	if body, ok := end.(*ast.BlockStmt); ok && body.Rbrace.IsValid() {
		end = closingBrace(body.Rbrace)
	}
	f.b.Start(f.b.Ops().NewRecoveredBlock())
	f.cleanup(end)
	var vals []model.ValIx
	for i, t := range f.rtypes {
		if len(f.results) > 0 {
			vals = append(vals, f.b.Ops().Use(f.headT(end, f.typ(t), f.provOf(t)), f.results[i]))
			continue
		}
		vals = append(vals, f.b.Ops().Zero(f.head(end, t)))
	}
	f.b.Ops().Return(f.site(end), typedExact, vals...)
}

// finish closes the body (an open end of a body without results returns) and returns it. A live end the language
// does not allow (a body with results: a missing-return type error) is an exit nothing proves: Open. A body past the
// fuse is never finished (translate.Body.Finish refuses it): finish returns no body, and the caller replaces the
// callable and its closures by Absent bodies (translateFunc, the init scope).
func (f *fn) finish(end ast.Node) (*model.Body, error) {
	if f.fuse.Tripped() {
		return nil, f.err
	}
	if f.b.Live() {
		if len(f.rtypes) > 0 {
			f.b.Ops().NoReturn(f.site(end), model.ProvOpen(model.BasisTyped, model.ReasonTypeCheckError))
		} else {
			f.cleanup(end)
			f.b.Ops().Return(f.site(end), typedExact)
		}
	}
	if f.defers && f.err == nil {
		f.recovered(end)
	}
	if f.err != nil {
		return nil, f.err
	}
	body, err := f.b.Finish()
	if err != nil {
		return nil, err
	}
	model.MarkConfined(body) // every read, write and address of a Go variable is an op naming its slot
	f.st.CountBody(body)
	return body, nil
}
