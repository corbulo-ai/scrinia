// Package lower is the kit's one lowering of a checked tree (kit/ctree) into the model: blocks and control edges,
// loops with their regions, locals, calls, field and element accesses, construction, conversions, not-modelled
// records. Every language on the kit lowers through it; a construct only one language has is an extension node
// (ctree.Ext) the language lowers through the same builder. Nothing here names a language.
package lower

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// Env is what lowering needs from the language and its unit: the language's identity, the unit's package (what
// every repository symbol of the unit is named under) and the rows of the language's construct table.
type Env struct {
	Lang model.LanguageID
	Pkg  string
	Rows map[uint16]translate.Row
	// RecordValues: the language's classes are held by value (front.RecordValues); the class a method's this
	// points to is spelled so
	RecordValues bool
}

// Stats are the counts one body adds to its unit's coverage, and the calls it holds.
type Stats struct {
	Rows   map[uint16]int64 // construct rows that fired
	Opaque map[uint16]int64 // not-modelled occurrences by row
	// Calls are the call ops of the body's call expressions (what a decorator's application names).
	Calls map[*ctree.Expr]model.OpIx
}

var (
	typed    = model.Prov(model.BasisTyped, model.CompletenessExact)
	resolved = model.Prov(model.BasisResolved, model.CompletenessExact)
	syn      = model.Prov(model.BasisSyntax, model.CompletenessExact)
)

type lowerer struct {
	env    Env
	fn     *ctree.Func
	b      *translate.Body
	locals map[ctree.LocalID]model.LocalIx
	this   model.LocalIx
	held   map[ctree.LocalID]bool // the locals only closures name (ctree.HeldOnly), read once per callable
	stats  Stats
	err    error

	frames     []frame
	loopLabel  string // the Breakable label over the loop about to be entered (takeLoopLabel)
	prot       int    // the pending protected region in force (-1: none)
	protOf     []int  // per reserved block, the region in force when it was reserved
	tries      []pendingTry
	nreg       int           // structured regions added so far
	caught     []model.ValIx // the values the enclosing handlers caught, innermost last
	caseBlocks []map[*ctree.Stmt]model.BlockIx
	fellInto   map[*ctree.Stmt]bool

	// written is where the ops lowered from now on were written (nil: in the file); marked is how many ops have been
	// given theirs (enter)
	written *ctree.Written
	marked  int
}

// Body lowers callable f, whose declaration starts at file offset origin.
func Body(env Env, f *ctree.Func, origin uint32) (*model.Body, Stats, error) {
	if f.Body == nil {
		return nil, Stats{}, fmt.Errorf("%s: no body to lower", f.Name)
	}
	l := &lowerer{env: env, fn: f, b: translate.NewBody(env.Lang, int(origin)), locals: map[ctree.LocalID]model.LocalIx{},
		this: model.NoLocal, stats: Stats{Rows: map[uint16]int64{}, Opaque: map[uint16]int64{}, Calls: map[*ctree.Expr]model.OpIx{}}, prot: -1,
		fellInto: map[*ctree.Stmt]bool{}}
	l.b.Start(l.block())
	for i, c := range f.Captures {
		t := l.typ(c.Type)
		lx := l.b.Local(nil, c.Name, t, model.LocalCapture, l.site(c.Site))
		mode := model.CaptureByValue
		if c.ByRef {
			mode = model.CaptureByReference
		}
		l.b.Ops().CaptureIn(model.OpHead{Site: l.site(c.Site), Prov: typed, Type: t}, mode, lx, uint32(i))
		if c.This {
			l.this = lx
		} else {
			l.locals[c.Inner] = lx
		}
	}
	pos := uint32(0)
	if f.Instance {
		t := l.typ(ctree.PointerTo(ctree.Record("", f.Owner, l.env.RecordValues)))
		l.this = l.b.Local(nil, "this", t, model.LocalReceiver, l.site(f.Site))
		l.b.Ops().Param(model.OpHead{Site: l.site(f.Site), Prov: typed, Type: t}, model.ParamReceiver, l.this, 0)
	}
	for _, p := range f.Params {
		t := l.typ(p.Type)
		role := model.LocalParam
		if p.Name == "" {
			role = model.LocalTemp
		}
		lx := l.b.Local(nil, p.Name, t, role, l.site(p.Site))
		l.locals[p.Local] = lx
		l.b.Ops().Param(model.OpHead{Site: l.site(p.Site), Prov: typed, Type: t}, model.ParamPositional, lx, pos)
		pos++
	}
	l.stmt(f.Body)
	if l.b.Live() {
		end := ctree.Site{Start: f.Body.Site.End, End: f.Body.Site.End}
		l.b.Ops().Return(l.site(end), syn)
	}
	if l.err != nil {
		return nil, Stats{}, l.err
	}
	l.mark()
	l.addTries()
	body, err := l.b.Finish()
	return body, l.stats, err
}

func (l *lowerer) fail(format string, args ...any) {
	if l.err == nil {
		l.err = fmt.Errorf(l.fn.Name+": "+format, args...)
	}
}

// opaqueRow is the construct row a not-modelled part is recorded under, counted; a row the language's table lacks is
// a defect of the language, so its callable fails rather than record a part no report could name.
func (l *lowerer) opaqueRow(no uint16) translate.Row {
	r, ok := l.env.Rows[no]
	if !ok {
		l.fail("a not-modelled part names construct row %d, which the construct table has no row for", no)
	}
	l.stats.Opaque[no]++
	return r
}

func (l *lowerer) site(s ctree.Site) model.Site { return l.b.Site(int(s.Start), int(s.End)) }

func (l *lowerer) fired(row uint16) {
	if row != 0 {
		l.stats.Rows[row]++
	}
}

// Interner interns symbols and types: a body's or a file fragment's tables.
type Interner interface {
	Sym(translate.SymSpec) model.SymIx
	Type(model.TypeSpec) model.TypeIx
}

// TypeOf interns a type reference of unit pkg. A type the language did not establish (nil, or Unknown) is the
// unknown basic type; the op's provenance carries the reason.
func TypeOf(in Interner, pkg string, t *ctree.TypeRef) model.TypeIx {
	if t == nil {
		return basic(in, model.BasicUnknown, 0)
	}
	sp := model.TypeSpec{Elem: model.NoType, Key: model.NoType, Len: -1, Lit: model.NoLit, Sym: model.NoSym}
	switch t.Kind {
	case ctree.TypeUnknown:
		return basic(in, model.BasicUnknown, 0)
	case ctree.TypeBasic:
		return basic(in, t.Basic, t.Bits)
	case ctree.TypeNamed:
		p := pkg
		if t.Pkg != "" {
			p = t.Pkg
		}
		sp.Kind, sp.Sym = model.TypeNamed, in.Sym(translate.SymSpec{Kind: model.SymType, Pkg: p, Name: t.Named})
		if t.Value {
			sp.Flags |= model.TypeNoNil
		}
	case ctree.TypePointer:
		sp.Kind, sp.Elem = model.TypePointer, TypeOf(in, pkg, t.Elem)
	case ctree.TypeArray:
		sp.Kind, sp.Elem, sp.Len = model.TypeArray, TypeOf(in, pkg, t.Elem), t.Len
	case ctree.TypeSlice:
		sp.Kind, sp.Elem = model.TypeSlice, TypeOf(in, pkg, t.Elem)
	case ctree.TypeMap:
		sp.Kind, sp.Key, sp.Elem = model.TypeMap, TypeOf(in, pkg, t.Key), TypeOf(in, pkg, t.Elem)
	case ctree.TypeChan:
		sp.Kind, sp.Elem, sp.Flags = model.TypeChan, TypeOf(in, pkg, t.Elem), model.TypeChanSend|model.TypeChanRecv
	case ctree.TypeFunc:
		sp.Kind = model.TypeFunc
		for _, p := range t.Params {
			sp.Members = append(sp.Members, model.MemberSpec{Kind: model.MemberParam, Name: model.NoStr, Type: TypeOf(in, pkg, p), Tag: model.NoStr})
		}
		if t.Result != nil && !t.Result.IsVoid() {
			sp.Members = append(sp.Members, model.MemberSpec{Kind: model.MemberResult, Name: model.NoStr, Type: TypeOf(in, pkg, t.Result), Tag: model.NoStr})
		}
	default:
		return basic(in, model.BasicUnknown, 0)
	}
	return in.Type(sp)
}

func basic(in Interner, k model.BasicKind, bits uint16) model.TypeIx {
	return in.Type(model.TypeSpec{Kind: model.TypeBasic, Basic: k, Bits: bits, Elem: model.NoType, Key: model.NoType,
		Sym: model.NoSym, Len: -1, Lit: model.NoLit})
}

// callType is the function type a call site states: its arguments' types, then the call's own.
func (l *lowerer) callType(e *ctree.Expr, args []*ctree.Expr) model.TypeIx {
	sp := model.TypeSpec{Kind: model.TypeFunc, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit}
	for _, a := range args {
		sp.Members = append(sp.Members, model.MemberSpec{Kind: model.MemberParam, Name: model.NoStr, Type: l.typ(a.Type), Tag: model.NoStr})
	}
	if e.Type != nil && !e.Type.IsVoid() {
		sp.Members = append(sp.Members, model.MemberSpec{Kind: model.MemberResult, Name: model.NoStr, Type: l.typ(e.Type), Tag: model.NoStr})
	}
	return l.b.Type(sp)
}

func (l *lowerer) typ(t *ctree.TypeRef) model.TypeIx { return TypeOf(l.b, l.env.Pkg, t) }

// Head is the op head of expression e: its site, its type and the evidence for it.
func (l *lowerer) Head(e *ctree.Expr) model.OpHead {
	h := model.OpHead{Site: l.site(e.Site), Prov: typed, Type: l.typ(e.Type), Panics: e.Panics}
	if e.Type == nil {
		h.Prov = model.ProvOpen(model.BasisTyped, model.ReasonMissingType)
	} else if e.Type.Kind == ctree.TypeUnknown {
		h.Prov = model.ProvOpen(model.BasisTyped, unknownReason(e.Type))
	}
	if e.Overloadable {
		h.Flags |= model.OpOverloadable
		h.Prov = model.ProvOpen(model.BasisTyped, model.ReasonOpenDispatch)
	}
	return h
}

func (l *lowerer) stmtHead(s ctree.Site) model.OpHead {
	return model.OpHead{Site: l.site(s), Prov: syn, Type: model.NoType}
}

// Ops is the builder an extension writes its ops with.
func (l *lowerer) Ops() *model.BodyBuilder { return l.b.Ops() }

func (l *lowerer) stmt(s *ctree.Stmt) {
	if s == nil {
		return
	}
	defer l.enter(s.Written)()
	if s.Kind != ctree.StmtCase && s.Kind != ctree.StmtLabel {
		l.claim()
		l.b.Ensure() // statements after an exit are unreachable but still translated; a label starts its own block
		l.claim()
	}
	l.fired(s.Row)
	switch s.Kind {
	case ctree.StmtBlock:
		l.blockList(s.List)
	case ctree.StmtNull:
	case ctree.StmtLocal:
		l.declare(s.Local)
	case ctree.StmtExpr:
		l.Expr(s.X)
	case ctree.StmtIf:
		c := l.Expr(s.X)
		then, join := l.block(), l.block()
		els := join
		if s.Else != nil {
			els = l.block()
		}
		l.b.Ops().Branch(l.site(s.Site), syn, c, then, els)
		l.b.Start(then)
		l.stmt(s.Then)
		if l.b.Live() {
			l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, join)
		}
		if s.Else != nil {
			l.b.Start(els)
			l.stmt(s.Else)
			if l.b.Live() {
				l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, join)
			}
		}
		l.b.Start(join)
	case ctree.StmtWhile, ctree.StmtFor:
		label := l.takeLoopLabel() // before Init: a loop's own initialiser is no loop the label is on
		if s.Init != nil {
			l.stmt(s.Init)
		}
		head, body, exit := l.block(), l.block(), l.block()
		l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, head)
		l.b.Start(head)
		if s.X != nil {
			l.b.Ops().Branch(l.site(s.X.Site), syn, l.Expr(s.X), body, exit)
		} else {
			l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, body)
		}
		cont := head
		if s.Post != nil {
			cont = l.block()
		}
		l.push(frame{kind: frLoop, brk: exit, cont: cont, label: label})
		l.b.Start(body)
		l.stmt(s.Body)
		if l.b.Live() {
			l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, cont)
		}
		if s.Post != nil {
			l.b.Start(cont)
			l.Expr(s.Post)
			l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCBack, head)
		}
		l.pop()
		l.region(model.RegionForLoop, head, exit, 0, s.Site)
		l.b.Start(exit)
	case ctree.StmtForEach:
		l.forEach(s)
	case ctree.StmtDoWhile:
		body, test, exit := l.block(), l.block(), l.block()
		l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, body)
		l.push(frame{kind: frLoop, brk: exit, cont: test, label: l.takeLoopLabel()})
		l.b.Start(body)
		l.stmt(s.Body)
		if l.b.Live() {
			l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, test)
		}
		l.b.Start(test)
		l.b.Ops().Branch(l.site(s.X.Site), syn, l.Expr(s.X), body, exit)
		l.pop()
		l.region(model.RegionForLoop, body, exit, 0, s.Site)
		l.b.Start(exit)
	case ctree.StmtReturn:
		l.ret(s)
	case ctree.StmtBreak:
		l.jumpOut(s, false)
	case ctree.StmtContinue:
		l.jumpOut(s, true)
	case ctree.StmtSwitch:
		l.switchStmt(s)
	case ctree.StmtCase:
		l.caseLabel(s)
	case ctree.StmtLabel:
		l.label(s)
	case ctree.StmtGoto:
		l.gotoStmt(s)
	case ctree.StmtThrow:
		l.throw(s)
	case ctree.StmtTry:
		l.try(s)
	case ctree.StmtOpaque:
		var ins []model.ValIx
		for _, x := range s.Exprs {
			if v := l.Expr(x); v != model.NoOp {
				ins = append(ins, v)
			}
		}
		open := s.Open
		if open == 0 {
			open = model.LayerControl | model.LayerValue | model.LayerCall
		}
		kind := model.OpaqueRegion
		if s.Hides {
			kind = model.OpaqueSyntaxGap
		}
		l.b.OpaqueStmt(translate.OpaqueSpec{Row: l.opaqueRow(s.Row), Kind: kind, Reason: s.Reason,
			Open: open, Site: l.site(s.Site), Sym: model.NoSym}, syn, ins...)
	default:
		l.fail("statement kind %d has no lowering", s.Kind)
	}
}

// forEach is iteration over X by the language's protocol: at the head the next step is taken; when there is one,
// its element is bound to the loop variable and the body runs, then control returns to the head. By reference
// (ctree.Stmt.ByRef) the array is iterated through its address and the variable bound to each element's.
func (l *lowerer) forEach(s *ctree.Stmt) {
	label := l.takeLoopLabel() // before X: a loop inside the iterated expression is no loop the label is on
	if s.ByRef && (iterSource(s.X.Type) != model.IterArray || !isPlace(s.X)) {
		l.fail("a for-each by reference over %v at %d, which is no array place", s.X.Kind, s.Site.Start)
		return
	}
	var it model.ValIx
	src := iterSource(s.X.Type)
	if s.ByRef {
		// the array's address: each element is reached through it (IterKey: its index), never a copy of it
		it, src = l.placeAddr(s.X, l.implicitHead(s.X.Site, ctree.PointerTo(s.X.Type))), model.IterArrayPointer
	} else {
		it = l.Expr(s.X)
	}
	head, body, exit := l.block(), l.block(), l.block()
	l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCNext, head)
	l.b.Start(head)
	bt := basic(l.b, model.BasicBool, 0)
	step := model.OpHead{Site: l.site(s.X.Site), Prov: syn, Type: bt}
	if s.Overloadable {
		step.Flags = model.OpOverloadable
	}
	next := l.b.Ops().IterNext(step, src, it)
	l.b.Ops().Branch(l.site(s.X.Site), syn, next, body, exit)
	l.push(frame{kind: frLoop, brk: exit, cont: head, label: label})
	l.b.Start(body)
	lc := s.Local
	lx, ok := l.locals[lc.ID]
	if !ok {
		lx = l.b.Local(nil, lc.Name, l.typ(lc.Type), model.LocalVar, l.site(lc.Site))
		l.locals[lc.ID] = lx
	}
	h := model.OpHead{Site: l.site(lc.Site), Prov: model.ProvOpen(model.BasisSyntax, model.ReasonMissingType), Type: l.typ(lc.Type)}
	var elem model.ValIx
	switch src {
	case model.IterArrayPointer:
		if !s.ByRef {
			elem = l.b.Ops().IterElem(h, next, 0)
			break
		}
		// by reference: the element's address, at the index the step is at
		ih := model.OpHead{Site: l.site(lc.Site), Prov: syn, Type: basic(l.b, model.BasicInt, 0)}
		elem = l.b.Ops().AddrElem(model.OpHead{Site: l.site(lc.Site), Prov: typed, Type: l.typ(lc.Type)}, it, l.b.Ops().IterKey(ih, next, 0))
	case model.IterMap:
		elem = l.b.Ops().IterKey(h, next, 0) // a map's iteration binds its keys
	case model.IterString:
		elem = l.b.Ops().IterDerived(h, model.IterString, next) // a string's element is computed from the string
	case model.IterInvalid, model.IterSlice, model.IterArray, model.IterChannel, model.IterInteger,
		model.IterFunction, model.IterUnknown, model.IterProtocol, model.IterAsyncProtocol, model.IterKeys, model.IterIntegerRange:
		elem = l.b.Ops().IterElem(h, next, 0)
	}
	l.b.Ops().Assign(l.stmtHead(lc.Site), model.AssignCopy, lx, elem)
	l.stmt(s.Body)
	if l.b.Live() {
		l.b.Ops().Jump(l.site(s.Site), syn, model.EdgeCBack, head)
	}
	l.pop()
	l.region(model.RegionRangeLoop, head, exit, 0, s.Site)
	l.b.Start(exit)
}

// unknownReason is why a type was not established (missing type when the language gave none).
func unknownReason(t *ctree.TypeRef) model.Reason {
	if t.Unknown == model.ReasonInvalid {
		return model.ReasonMissingType
	}
	return t.Unknown
}

// iterSource is how a for-each iterates a value of type t: an array's, a sequence's and a string's elements in
// order, a map's keys, and any other value through the language's iteration protocol.
func iterSource(t *ctree.TypeRef) model.IterSource {
	if t == nil {
		return model.IterProtocol
	}
	switch t.Kind {
	case ctree.TypeArray:
		return model.IterArray
	case ctree.TypeSlice:
		return model.IterSlice
	case ctree.TypeMap:
		return model.IterMap
	case ctree.TypeChan:
		return model.IterChannel
	case ctree.TypeBasic:
		if t.Basic == model.BasicString {
			return model.IterString
		}
	case ctree.TypeUnknown, ctree.TypeNamed, ctree.TypePointer, ctree.TypeFunc:
	}
	return model.IterProtocol
}
