package translate

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Body is one callable under construction: the model builder plus everything a row needs that is not syntax
// (interning, locals by language object, open loops, labels, the current block).
type Body struct {
	b      *model.BodyBuilder
	t      *tables
	lang   model.LanguageID
	origin int
	locals map[any]model.LocalIx
	loops  []loop
	labels map[string]model.BlockIx
}

type loop struct {
	label       string
	brk, cont   model.BlockIx // NoBlock when not yet needed (break) or not a loop (switch, select)
	isLoop      bool
	breakNeeded bool
}

// NewBody starts a callable whose source starts at file offset origin.
func NewBody(lang model.LanguageID, origin int) *Body {
	mb := model.NewBodyBuilder()
	t := &tables{str: mb.String, addS: mb.AddSym, addT: mb.AddType, addL: mb.AddLit,
		syms: map[SymSpec]model.SymIx{}, types: map[string]model.TypeIx{}, lits: map[litKey]model.LitIx{}}
	return &Body{b: mb, t: t, lang: lang, origin: origin, locals: map[any]model.LocalIx{}, labels: map[string]model.BlockIx{}}
}

// AllowOpenWithoutReason lets this body's ops and blocks be Open without a reason (model.BodyBuilder
// AllowOpenWithoutReason: the Go translation only).
func (b *Body) AllowOpenWithoutReason() { b.b.AllowOpenWithoutReason() }

// Ops returns the model builder the generated op builders write through.
func (b *Body) Ops() *model.BodyBuilder { return b.b }

// String interns a string.
func (b *Body) String(s string) model.StrIx { return b.b.String(s) }

// Sym interns a symbol.
func (b *Body) Sym(s SymSpec) model.SymIx { return b.t.sym(s) }

// Type interns a type structurally.
func (b *Body) Type(t model.TypeSpec) model.TypeIx { return b.t.typ(t) }

// Lit interns a literal.
func (b *Body) Lit(k model.LitKind, bits uint64, text string) model.LitIx {
	return b.t.lit(k, bits, text)
}

// Site converts file offsets to a callable-relative site.
func (b *Body) Site(start, end int) model.Site {
	return model.Site{Start: uint32(max(start-b.origin, 0)), End: uint32(max(end-b.origin, 0))}
}

// Local declares the slot of a language object (a variable, parameter, result or capture).
func (b *Body) Local(key any, name string, t model.TypeIx, role model.LocalRole, site model.Site) model.LocalIx {
	n := model.NoStr
	if name != "" {
		n = b.b.String(name)
	}
	l := b.b.AddLocal(n, t, role, 0, site)
	if key != nil {
		b.locals[key] = l
	}
	return l
}

// LocalOf returns the slot declared for a language object.
func (b *Body) LocalOf(key any) (model.LocalIx, bool) {
	l, ok := b.locals[key]
	return l, ok
}

// Mark adds flags to a local (captured, written by a closure, address taken).
func (b *Body) Mark(l model.LocalIx, f model.LocalFlags) { b.b.MarkLocal(l, f) }

// Block reserves a block.
func (b *Body) Block() model.BlockIx { return b.b.NewBlock() }

// Start opens a reserved block.
func (b *Body) Start(x model.BlockIx) { b.b.StartBlock(x) }

// Live reports whether a block is open (false right after an exit).
func (b *Body) Live() bool { return b.b.LiveBlock() != model.NoBlock }

// Current returns the open block (NoBlock if none).
func (b *Body) Current() model.BlockIx { return b.b.LiveBlock() }

// Ensure opens a fresh block when none is open: statements after an exit are unreachable but still translated.
func (b *Body) Ensure() {
	if !b.Live() {
		b.Start(b.Block())
	}
}

// PushLoop opens a loop (or a switch/select when isLoop is false: break only) with its label.
func (b *Body) PushLoop(label string, isLoop bool, brk, cont model.BlockIx) {
	b.loops = append(b.loops, loop{label: label, brk: brk, cont: cont, isLoop: isLoop})
}

// PopLoop closes the innermost loop and returns its break block, NoBlock when nothing broke out of it.
func (b *Body) PopLoop() model.BlockIx {
	l := b.loops[len(b.loops)-1]
	b.loops = b.loops[:len(b.loops)-1]
	if !l.breakNeeded {
		return model.NoBlock
	}
	return l.brk
}

// BreakTarget returns the block a break (with label, or the innermost breakable statement) leaves to, reserving
// it on first use.
func (b *Body) BreakTarget(label string) (model.BlockIx, error) {
	for i := len(b.loops) - 1; i >= 0; i-- {
		l := &b.loops[i]
		if label == "" || l.label == label {
			if l.brk == model.NoBlock {
				l.brk = b.Block()
			}
			l.breakNeeded = true
			return l.brk, nil
		}
	}
	return model.NoBlock, fmt.Errorf("break %q outside a breakable statement", label)
}

// ContinueTarget returns the block a continue goes to.
func (b *Body) ContinueTarget(label string) (model.BlockIx, error) {
	for i := len(b.loops) - 1; i >= 0; i-- {
		l := b.loops[i]
		if l.isLoop && (label == "" || l.label == label) {
			return l.cont, nil
		}
	}
	return model.NoBlock, fmt.Errorf("continue %q outside a loop", label)
}

// LabelBlock returns the block a label names, reserving it on first mention (a forward goto).
func (b *Body) LabelBlock(name string) model.BlockIx {
	if x, ok := b.labels[name]; ok {
		return x
	}
	x := b.Block()
	b.labels[name] = x
	return x
}

// ShortCircuit lowers a short-circuit boolean operator (A12): the right operand runs only in the block the left
// operand's branch reaches, and the expression's value is the merge at the join. An operand that diverges (a
// language whose operands may return or break: Rust's `a || break`) leaves no edge: when the left one does, nothing
// follows it (NoOp, control gone); when the right one does, only the left's decided value reaches the join.
func (b *Body) ShortCircuit(and bool, h model.OpHead, left, right func() model.ValIx) model.ValIx {
	l := left()
	if !b.Live() {
		return model.NoOp
	}
	from := b.Current()
	r, j := b.Block(), b.Block()
	if and {
		b.b.Branch(h.Site, h.Prov, l, r, j)
	} else {
		b.b.Branch(h.Site, h.Prov, l, j, r)
	}
	b.Start(r)
	rv := right()
	if !b.Live() {
		b.Start(j)
		return l
	}
	rfrom := b.Current()
	b.b.Jump(h.Site, h.Prov, model.EdgeCNext, j)
	b.Start(j)
	return b.b.Merge(h, model.MergeShortCircuit, model.Incoming{From: from, Value: l}, model.Incoming{From: rfrom, Value: rv})
}

// OpaqueSpec describes a not-modeled site.
type OpaqueSpec struct {
	Row    Row              // the construct row
	Kind   model.OpaqueKind // what is not modeled
	Reason model.Reason     // why
	Open   model.Layers     // layers left open
	Site   model.Site       // anchor
	Sym    model.SymIx      // the callee or member it names; NoSym if none
	Type   model.TypeIx     // the type of the value it yields (OpaqueValue, OpaqueCall)
}

func (b *Body) record(s OpaqueSpec) model.OpaqueIx {
	return b.b.AddOpaque(model.OpaqueSpec{Kind: s.Kind, Reason: s.Reason, Construct: model.ConstructID{Lang: b.lang, Row: s.Row.No},
		Open: s.Open, Site: s.Site, Sym: s.Sym})
}

// OpaqueValue records a value whose relation to its inputs is unknown.
func (b *Body) OpaqueValue(s OpaqueSpec, prov model.Provenance, inputs ...model.ValIx) model.ValIx {
	o := b.record(s)
	v := b.b.OpaqueValue(model.OpHead{Site: s.Site, Prov: prov, Type: s.Type}, o, inputs...)
	b.b.SetOpaqueOp(o, v)
	return v
}

// OpaqueStmt records code present but not translated.
func (b *Body) OpaqueStmt(s OpaqueSpec, prov model.Provenance, inputs ...model.ValIx) model.OpIx {
	o := b.record(s)
	op := b.b.OpaqueStmt(model.OpHead{Site: s.Site, Prov: prov, Type: model.NoType}, o, inputs...)
	b.b.SetOpaqueOp(o, op)
	return op
}

// OpaqueCall records a call (plain, spawned or deferred) whose callee is unknown, keeping its receiver and every
// argument.
func (b *Body) OpaqueCall(s OpaqueSpec, prov model.Provenance, mode model.CallMode, receiver model.ValIx, args ...model.ValIx) model.ValIx {
	o := b.record(s)
	v := b.b.OpaqueCall(model.OpHead{Site: s.Site, Prov: prov, Type: s.Type}, mode, o, receiver, args...)
	b.b.SetOpaqueOp(o, v)
	return v
}

// Unresolved records a reference that resolved to nothing, at the op standing for its site.
func (b *Body) Unresolved(k model.UnresolvedKind, name string, r model.Reason, site model.Site, sym model.SymIx, op model.OpIx) {
	b.b.AddUnresolved(model.UnresolvedSpec{Kind: k, Name: b.b.String(name), Reason: r, Site: site, Sym: sym, Op: op})
}

// NumOps counts the ops emitted so far.
func (b *Body) NumOps() int { return b.b.NumOps() }

// MaxOps is the work budget of one callable body (capacity.MaxOpsPerCallable), enforced by Finish for every
// language; tests lower it.
var MaxOps = int(capacity.Constant(capacity.MaxOpsPerCallable))

// Finish validates and returns the body. A body of MaxOps ops or more is refused with a *capacity.FuseError: it is
// never stored partial; the language fails the callable's sub-unit (lang.Fused) and stores Absent bodies
// (AbsentBody) in its place.
func (b *Body) Finish() (*model.Body, error) {
	if n := b.b.NumOps(); n >= MaxOps {
		return nil, &capacity.FuseError{Limit: capacity.MaxOpsPerCallable, At: int64(n), Max: int64(MaxOps)}
	}
	return b.b.Finish()
}
