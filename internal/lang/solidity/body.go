package solidity

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// bodyFieldIDs are the grammar fields body translation reads.
type bodyFieldIDs struct {
	left, right, operator, argument, function, object, property, base, index, condition, body, value, name, typ,
	location, initial, update, from, to, attempt treesitter.Field
}

// bodyFields binds the grammar's fields of bodies.
func (l *Language) bodyFields() (*bodyFieldIDs, error) {
	fl := &bodyFieldIDs{}
	var errs []error
	for name, dst := range map[string]*treesitter.Field{"left": &fl.left, "right": &fl.right, "operator": &fl.operator,
		"argument": &fl.argument, "function": &fl.function, "object": &fl.object, "property": &fl.property, "base": &fl.base,
		"index": &fl.index, "condition": &fl.condition, "body": &fl.body, "value": &fl.value, "name": &fl.name, "type": &fl.typ,
		"location": &fl.location, "initial": &fl.initial, "update": &fl.update, "from": &fl.from, "to": &fl.to,
		"attempt": &fl.attempt} {
		id, err := l.grammar.Field(name)
		errs = append(errs, err)
		*dst = id
	}
	return fl, errors.Join(errs...)
}

// local is a variable of a body: its slot and its type (with its data location).
type local struct {
	ix   model.LocalIx
	t    *st
	made bool // its value is the creation of this body (madeHere)
}

// mark is how the counting of a body's syntax treats one node: on a context row (translated), or pending its row
// (a construct of a later order: the node on row, its subtree on its kinds' rows).
type mark struct {
	row     uint16
	pending bool // the node is pending
	tree    bool // and its whole subtree
	skip    bool // another body counts the node and its subtree (a Yul function's own body)
}

// bx translates one body.
type bx struct {
	p      *plan
	f      int
	w      *walker
	fl     *bodyFieldIDs
	nodes  map[[2]uint32]treesitter.Node
	tk     bodyTask
	b      *translate.Body
	scopes []map[string]local
	vt     map[model.ValIx]*st
	// whyUntyped is why an opaque value has no type (opaqueWhy): what a call of its member is open for
	whyUntyped map[model.ValIx]model.Reason
	this       *local   // the receiver of a contract member (nil elsewhere)
	result     []*st    // the declared results
	res        []*local // the named results' variables (nil for an unnamed result)
	uncheck    int      // depth of unchecked blocks around the op being translated
	// unchecked are the ops translated inside an unchecked block (Solidity documentation, "Checked or Unchecked
	// Arithmetic"): the arithmetic that wraps instead of reverting in a checked file (order 3b marks the others).
	unchecked  []model.ValIx
	marks      map[[2]uint32]mark
	roots      []treesitter.Node            // the syntax this body counts
	yulFns     []map[string]treesitter.Node // the Yul functions each enclosing Yul block defines, by name
	yulResults []local                      // a Yul function's result variables
	synth      bool                         // every op is the language's (a synthesized body): flagged OpImplicit
	err        error
	// A modified callable's continuations (taskChain) are translated inside the body creating them: parent is that
	// body's translation, capt the parent's variables captured, file the file's translation (its tasks and the
	// continuations' bodies).
	file      *fileTr
	ix        int // the task's index in the file's tasks
	parent    *bx
	capt      []capture
	chainBody bool     // the body proper of a modified callable: a return writes the callable's result cells
	loops     int      // depth of loops around the statement being translated
	opts      []option // the call options written on the call being translated (optionsCall)
	try       *tryHook // the try statement whose call is being translated
	runs      int      // a modifier's `_` calls translated so far
	resKeys   []string // the scope keys of the callable's result cells (named results, and #r<i> for unnamed ones)
}

// capture is one variable of the parent body a continuation captures, and the continuation's cell for it.
type capture struct {
	name  string
	outer model.LocalIx
	inner local
}

// fileTr is one file's body translation: its tasks, the bodies translated so far by task, the counters.
type fileTr struct {
	tasks  []bodyTask
	bodies []*model.Body
	stats  *bodyRows
	// outside are, per task, the calls that leave the contract (externalCall), by their callee's site: this.f() among them,
	// which is named as f() is
	outside []map[model.Site]bool
}

func newBx(p *plan, f int, w *walker, fl *bodyFieldIDs, nodes map[[2]uint32]treesitter.Node, tk bodyTask) *bx {
	return &bx{p: p, f: f, w: w, fl: fl, nodes: nodes, tk: tk, b: translate.NewBody(ID, int(tk.origin)), vt: map[model.ValIx]*st{},
		whyUntyped: map[model.ValIx]model.Reason{}, marks: map[[2]uint32]mark{}}
}

func (x *bx) fail(format string, args ...any) {
	if x.err == nil {
		x.err = fmt.Errorf(format, args...)
	}
}

// Provenance of ops: typed when the op's type is established (solc checks Solidity's types), syntax for an op whose
// meaning is its syntax (a definition, a use, a jump), resolved for a name resolved across the unit's files.
var (
	syn      = model.Prov(model.BasisSyntax, model.CompletenessExact)
	typed    = model.Prov(model.BasisTyped, model.CompletenessExact)
	resolved = model.Prov(model.BasisResolved, model.CompletenessExact)
)

func open(r model.Reason) model.Provenance { return model.ProvOpen(model.BasisSyntax, r) }

// site is a node's site, relative to the callable.
func (x *bx) site(n treesitter.Node) model.Site { return x.b.Site(int(n.Start()), int(n.End())) }

// head is the head of an op yielding a value of type t at n: typed when t is known.
func (x *bx) head(n treesitter.Node, t *st) model.OpHead {
	p := typed
	if t == nil || t.k == kUnres {
		p = open(model.ReasonMissingType)
		if t != nil && t.why != model.ReasonInvalid {
			p = open(t.why)
		}
	}
	h := model.OpHead{Site: x.site(n), Prov: p, Type: x.p.intern(t, x.b)}
	if x.synth {
		h.Flags |= model.OpImplicit
	}
	return h
}

// implicit is head with the op flagged as inserted by the language (no syntax of its own).
func (x *bx) implicit(n treesitter.Node, t *st) model.OpHead {
	h := x.head(n, t)
	h.Flags |= model.OpImplicit
	return h
}

// stmt is the head of an op yielding no value.
func (x *bx) stmt(n treesitter.Node, p model.Provenance) model.OpHead {
	return model.OpHead{Site: x.site(n), Prov: p, Type: model.NoType}
}

// typedV records a value's type.
func (x *bx) typedV(v model.ValIx, t *st) model.ValIx {
	if v != model.NoOp {
		x.vt[v] = t
		if x.uncheck > 0 {
			x.unchecked = append(x.unchecked, v)
		}
	}
	return v
}

// typeOf is a value's type (nil when it has none).
func (x *bx) typeOf(v model.ValIx) *st {
	if v == model.NoOp {
		return nil
	}
	return x.vt[v]
}

// Scopes (Solidity documentation, "Scoping and Declarations": a variable is visible from its declaration to the end
// of the innermost block holding it).
func (x *bx) push() { x.scopes = append(x.scopes, map[string]local{}) }
func (x *bx) pop()  { x.scopes = x.scopes[:len(x.scopes)-1] }

// bind declares a variable of the innermost scope.
func (x *bx) bind(name string, t *st, role model.LocalRole, at treesitter.Node) local {
	l := local{ix: x.b.Local(nil, name, x.p.intern(t, x.b), role, x.site(at)), t: t}
	if name != "" {
		x.scopes[len(x.scopes)-1][name] = l
	}
	return l
}

// lookupLocal finds a variable by name, innermost first.
func (x *bx) lookupLocal(name string) (local, bool) {
	for i := len(x.scopes) - 1; i >= 0; i-- {
		if l, ok := x.scopes[i][name]; ok {
			return l, true
		}
	}
	if x.parent == nil {
		return local{}, false
	}
	outer, ok := x.parent.lookupLocal(name)
	if !ok {
		return local{}, false
	}
	return x.captureOf(name, outer), true
}

// node is the syntax of a span.
func (x *bx) node(start, end uint32) (treesitter.Node, bool) {
	n, ok := x.nodes[[2]uint32{start, end}]
	return n, ok
}

// fieldAll are n's children in a field, in order (a field the grammar repeats: an if statement's two bodies).
func (x *bx) fieldAll(n treesitter.Node, f treesitter.Field) []treesitter.Node {
	var out []treesitter.Node
	c := x.w.t.Walk(n)
	defer c.Close()
	for ok := c.FirstChild(); ok; ok = c.NextSibling() {
		if c.Field() == f && c.Node().IsNamed() {
			out = append(out, c.Node())
		}
	}
	return out
}

// named are n's named children that are no comment.
func (x *bx) named(n treesitter.Node) []treesitter.Node {
	var out []treesitter.Node
	for _, c := range n.NamedChildren() {
		if x.w.kind(c) != "comment" {
			out = append(out, c)
		}
	}
	return out
}

// unwrap is the node an expression or statement wrapper stands for.
func (x *bx) unwrap(n treesitter.Node) treesitter.Node {
	for {
		k := x.w.kind(n)
		if k != "expression" && k != "statement" && k != "call_argument" {
			return n
		}
		cs := x.named(n)
		if len(cs) != 1 {
			return n
		}
		n = cs[0]
	}
}

// ctxRow counts n on a context row of the table instead of its kind row.
func (x *bx) ctxRow(n treesitter.Node, row uint16) {
	x.marks[[2]uint32{n.Start(), n.End()}] = mark{row: row}
}

// pendingRow counts n pending on row and its subtree pending on its kinds' rows: a construct a later order
// translates.
func (x *bx) pendingRow(n treesitter.Node, row uint16) {
	x.marks[[2]uint32{n.Start(), n.End()}] = mark{row: row, pending: true, tree: true}
}

// pendingNode counts n alone pending on row: a construct a later order translates whose parts (a call's
// arguments) this order translates.
func (x *bx) pendingNode(n treesitter.Node, row uint16) {
	x.marks[[2]uint32{n.Start(), n.End()}] = mark{row: row, pending: true}
}

// count adds the body's syntax to the counters: every named node under the body's roots on its kind row (or the
// context row a mark names), translated or pending.
func (x *bx) count(s *bodyRows) {
	var walk func(n treesitter.Node, pending bool)
	walk = func(n treesitter.Node, pending bool) {
		if n.IsError() || n.IsMissing() {
			return
		}
		if n.IsNamed() {
			row, ok := x.w.rowOf[n.Kind()]
			self := pending
			if m, marked := x.marks[[2]uint32{n.Start(), n.End()}]; marked {
				if m.skip {
					return
				}
				row, ok = m.row, true
				self = pending || m.pending
				pending = pending || m.tree
			}
			switch {
			case !ok:
			case self || x.w.stage[row] > stageBodies:
				s.Pending[row]++
			default:
				s.Rows[row]++
			}
		}
		for _, c := range n.NamedChildren() {
			walk(c, pending)
		}
	}
	for _, r := range x.roots {
		walk(r, false)
	}
}

// opaque records a construct a later order translates (or that has no model here): an opaque value of type t,
// named on its row, the reason NotBuilt (the translation of order 3a does not build it).
func (x *bx) opaque(n treesitter.Node, row uint16, t *st) model.ValIx {
	x.pendingRow(n, row)
	return x.typedV(x.b.OpaqueValue(translate.OpaqueSpec{Row: translate.Row{No: row}, Kind: model.OpaqueValue,
		Reason: model.ReasonNotBuilt, Open: model.LayerValue | model.LayerCall | model.LayerControl, Site: x.site(n), Sym: model.NoSym,
		Type: x.p.intern(t, x.b)}, open(model.ReasonNotBuilt)), t)
}

// opaqueCall records a call a later order translates (its caller marks what is pending): its callee is not
// established here; its receiver and arguments are evaluated and passed. The call of a try statement is still the
// protected one.
func (x *bx) opaqueCall(n treesitter.Node, row uint16, t *st, recv model.ValIx, args ...model.ValIx) model.ValIx {
	x.enterCall(n)
	return x.typedV(x.b.OpaqueCall(translate.OpaqueSpec{Row: translate.Row{No: row}, Kind: model.OpaqueCall,
		Reason: model.ReasonNotBuilt, Open: model.LayerValue | model.LayerCall | model.LayerControl, Site: x.site(n), Sym: model.NoSym,
		Type: x.p.intern(t, x.b)}, open(model.ReasonNotBuilt), model.CallPlain, recv, args...), t)
}

// opaqueStmt records a statement a later order translates, its whole syntax pending.
func (x *bx) opaqueStmt(n treesitter.Node, row uint16, inputs ...model.ValIx) {
	x.pendingRow(n, row)
	x.opaqueStmtKeep(n, row, inputs...)
}

// opaqueStmtKeep records a statement a later order translates (its caller marks what is pending).
func (x *bx) opaqueStmtKeep(n treesitter.Node, row uint16, inputs ...model.ValIx) {
	x.b.OpaqueStmt(translate.OpaqueSpec{Row: translate.Row{No: row}, Kind: model.OpaqueRegion, Reason: model.ReasonNotBuilt,
		Open: model.LayerValue | model.LayerCall | model.LayerControl, Site: x.site(n), Sym: model.NoSym}, open(model.ReasonNotBuilt), inputs...)
}

// gap is a statement holding a syntax gap (the parser recovered from an error inside it): not translated, its
// control, values and calls open (ParseRecovery, the syntax gap row; the file's fragment records the gap itself).
func (x *bx) gap(n treesitter.Node) {
	x.untranslated(n)
	x.b.OpaqueStmt(translate.OpaqueSpec{Row: translate.Row{No: rSyntaxGap}, Kind: model.OpaqueRegion, Reason: model.ReasonParseRecovery,
		Open: x.gapOpens(n), Site: x.site(n), Sym: model.NoSym}, open(model.ReasonParseRecovery))
}

// declares are the words that begin what a function's body cannot hold.
var declares = regexp.MustCompile(`\b(function|constructor|modifier|contract|library|interface)\b`)

// gapOpens is what is not known at a syntax gap: declarations too, where a brace is missing and the body took in what follows the function.
func (x *bx) gapOpens(n treesitter.Node) model.Layers {
	open := model.LayerValue | model.LayerCall | model.LayerControl
	if declares.MatchString(x.w.text(n)) {
		open |= model.LayerDecl
	}
	return open
}

// gapValue is an expression the parser could not read (an error or a missing node).
func (x *bx) gapValue(n treesitter.Node) model.ValIx {
	x.untranslated(n)
	return x.typedV(x.b.OpaqueValue(translate.OpaqueSpec{Row: translate.Row{No: rSyntaxGap}, Kind: model.OpaqueValue,
		Reason: model.ReasonParseRecovery, Open: x.gapOpens(n), Site: x.site(n),
		Sym: model.NoSym, Type: x.p.intern(nil, x.b)}, open(model.ReasonParseRecovery)), nil)
}

// untranslated counts a syntax gap's statement as not translated: its nodes on their own rows, pending (the gap is
// counted by the declarations, on the syntax gap row).
func (x *bx) untranslated(n treesitter.Node) {
	if row, ok := x.w.rowOf[n.Kind()]; ok {
		x.marks[[2]uint32{n.Start(), n.End()}] = mark{row: row, pending: true, tree: true}
	}
}
