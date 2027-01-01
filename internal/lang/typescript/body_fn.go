package typescript

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// fn translates one callable body of a group: its own state over the group's module.
// Every row translates through it; 3b's lowerings (lower_*.go) use the same helpers.
type fn struct {
	g        *group
	m        *mod
	s        *syntax
	w        *fragWriter     // types and declaring identities, interned in the body's tables
	tb       *bodyTables     // the body's tables (with the specs of the types and symbols interned)
	b        *translate.Body // the body under construction
	decl     int             // the callable's declaration
	node     nid             // its function node (the program for a module init)
	scope    int             // the scope it runs (its function context)
	kind     model.CallableKind
	result   bool                                    // it returns a value (every callable but a constructor, a setter and a module init)
	heldBy   map[translate.SymSpec]translate.SymSpec // the closure that a constant another module exports holds, by the constant (moduleMember)
	locals   map[localKey]model.LocalIx
	ltype    map[model.LocalIx]model.TypeIx
	over     map[int]model.LocalIx        // a per-iteration copy of a for (let …) binding, while its body runs
	caps     []localKey                   // the captures (a closure), in order of first use
	vt       map[model.ValIx]model.TypeIx // the type of every value op
	frames   []frame
	frameSeq int                        // the identity the next pushed frame gets
	leaves   map[leaveKey]model.BlockIx // a jump statement's translated way out through cleanups (leaveTo)
	tries    []pendingTry
	prot     int                          // the pending protected region new blocks belong to (-1: none)
	inTry    map[model.BlockIx]int        // the pending region of each protected block
	nreg     int                          // regions added during translation (loops, switches, labels)
	lastC    lastCall                     // the call translated last (a branch test reads its guard)
	chains   []chain                      // the optional chains being translated, innermost last (lower_chain.go)
	notNil   map[model.ValIx]bool         // values an optional link proved neither null nor undefined
	ftypes   map[fragTypeKey]model.TypeIx // the declarations' types read from other fragments, in the body's tables
	closures map[model.ValIx]int          // the closure each Closure op makes (contextual typing of its parameters)
	reading  map[translate.SymSpec]bool   // the values whose declared types are being read (a type query cycle)
	typing   map[int]bool                 // the bindings whose initialisers the static typer is typing (a cyclic initialiser)
	expects  map[nid]model.TypeIx         // the types expected of the expressions asked for (expected)
	sizes    map[model.TypeIx]int         // typeSize of the body's types (expansion)
	fuse     lang.Fuse                    // the MaxOpsPerCallable fuse of the body
	err      error
	// evaluated are the values of the members of object literals, where the program has a database's generated client (keep)
	evaluated map[nid]model.ValIx
}

// localKey names a local slot by what it holds: a binding of the file, the this or arguments of a function scope,
// or a slot the translation introduces.
type localKey struct {
	kind keyKind
	id   int // the binding, or the providing scope
}

type keyKind uint8

const (
	keyBinding keyKind = iota + 1
	keyThis
	keyArguments
	keyCopy // a per-iteration copy of binding id
)

// Provenances of body ops: from the syntax and the file's bindings, from resolution
// across modules or of the environment, from a declared or inferred TypeScript type. A fact resting on a TS type is
// never Exact for dispatch or nil-ness and is Open for one reason only: the run time does not check the type
// (UncheckedType, R1). Every other Open fact names its own reason (syntaxOpen, resolvedOpen).
var (
	syntaxExact   = model.Prov(model.BasisSyntax, model.CompletenessExact)
	resolvedExact = model.Prov(model.BasisResolved, model.CompletenessExact)
	typedOpen     = model.ProvOpen(model.BasisTyped, model.ReasonUncheckedType)
)

// syntaxOpen is an Open fact the syntax and the file's bindings establish, which may miss the truth because of why.
func syntaxOpen(why model.Reason) model.Provenance { return model.ProvOpen(model.BasisSyntax, why) }

// resolvedOpen is an Open fact resolved across modules or of the environment, which may miss the truth because of
// why.
func resolvedOpen(why model.Reason) model.Provenance { return model.ProvOpen(model.BasisResolved, why) }

// maxOps is the work budget of one callable body (lang.MaxOpsPerCallable); tests lower it.
var maxOps = lang.MaxOpsPerCallable()

func (f *fn) fail(format string, args ...any) {
	if f.err == nil {
		f.err = fmt.Errorf("%s: %s", f.m.path, fmt.Sprintf(format, args...))
	}
}

// rowProbe, when set (tests only), is called with every construct row as it fires: T2 makes one panic.
var rowProbe func(no uint16)

// row counts construct row no as fired.
func (f *fn) row(no uint16) {
	f.g.st.Rows[no]++
	if rowProbe != nil {
		rowProbe(no)
	}
}

// kindRow counts the row of node n's kind.
func (f *fn) kindRow(n nid) {
	if no, ok := kindRows[f.s.k(n)]; ok {
		f.row(no)
	}
}

// site is a node's callable-relative anchor.
func (f *fn) site(n nid) model.Site {
	if n == noNode {
		return model.Site{}
	}
	return f.b.Site(int(f.s.start[n]), int(f.s.end[n]))
}

// head is the shared part of an op of node n yielding a value of type t.
func (f *fn) head(n nid, t model.TypeIx, p model.Provenance) model.OpHead {
	return model.OpHead{Site: f.site(n), Prov: p, Type: t}
}

// stmtHead is the head of an op that yields no value.
func (f *fn) stmtHead(n nid, p model.Provenance) model.OpHead {
	return model.OpHead{Site: f.site(n), Prov: p, Type: model.NoType}
}

// typed records the type of value v and returns v: every value op goes through it.
func (f *fn) typed(v model.ValIx, t model.TypeIx) model.ValIx {
	f.vt[v] = t
	return v
}

// overBudget reports whether the body reached the MaxOpsPerCallable fuse (lang.Fuse): past it nothing
// more is translated, the group's sub-unit fails (translate) and the unit stores Absent bodies in its place
// (absentGroup).
func (f *fn) overBudget(nid) bool { return f.fuse.Over(f.b.NumOps(), f.g.ru, &f.g.st.Counters) }

// block reserves a block in the current protected region.
func (f *fn) block() model.BlockIx { return f.blockIn(f.prot) }

// blockIn reserves a block protected by pending region r (-1: none).
func (f *fn) blockIn(r int) model.BlockIx {
	x := f.b.Block()
	if r >= 0 {
		f.inTry[x] = r
	}
	return x
}

// ensure opens a fresh block when none is open: statements after an exit are unreachable but still translated.
func (f *fn) ensure() {
	if !f.b.Live() {
		f.b.Start(f.block())
	}
}

// jump closes the open block with a jump of kind k to x.
func (f *fn) jump(n nid, k model.EdgeKind, x model.BlockIx) {
	f.b.Ops().Jump(f.site(n), syntaxExact, k, x)
}

// branch closes the open block on cond's truthiness.
func (f *fn) branch(n nid, cond model.ValIx, t, e model.BlockIx) {
	f.b.Ops().Branch(f.site(n), syntaxExact, cond, t, e)
}

// region adds a structured region row (a loop, switch or labelled statement).
func (f *fn) region(kind model.RegionKind, head, after model.BlockIx, label string, flags model.RegionFlags, n nid) {
	l := model.NoStr
	if label != "" {
		l = f.b.String(label)
	}
	f.b.Ops().AddRegion(kind, head, after, l, flags, f.site(n))
	f.nreg++
}

// opaque records a not-modeled construct (row no, kind k, reason r) and counts it by row and reason.
func (f *fn) opaque(no uint16, k model.OpaqueKind, r model.Reason, n nid) translate.OpaqueSpec {
	row, _ := rowByNo(no)
	f.g.st.NotModeled[row.Name]++
	return translate.OpaqueSpec{Row: row.Row, Kind: k, Reason: r, Open: model.LayerControl | model.LayerValue | model.LayerCall,
		Site: f.site(n), Sym: model.NoSym, Type: f.unknown()}
}

// opaqueValue is a value not modeled (row no, reason r) computed from inputs.
func (f *fn) opaqueValue(no uint16, r model.Reason, n nid, inputs ...model.ValIx) model.ValIx {
	sp := f.opaque(no, model.OpaqueValue, r, n)
	sp.Open = model.LayerValue
	return f.typed(f.b.OpaqueValue(sp, syntaxOpen(r), inputs...), sp.Type)
}

// opaqueStmt is code not modeled (row no, reason r) reading inputs.
func (f *fn) opaqueStmt(no uint16, r model.Reason, n nid, inputs ...model.ValIx) {
	f.b.OpaqueStmt(f.opaque(no, model.OpaqueRegion, r, n), syntaxOpen(r), inputs...)
}
