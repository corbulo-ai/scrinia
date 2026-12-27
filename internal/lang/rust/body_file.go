package rust

import (
	"context"
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// fileCtx is what a file's body translations share: the source, the grammar and context to parse macro arguments
// again, and the trees those parses made (closed when the file's bodies are done).
type fileCtx struct {
	ctx     context.Context
	src     []byte
	grammar *treesitter.Grammar
	trees   []*treesitter.Tree
	fe      *fileExp
	blocks  map[span]treesitter.Node // a body invocation's expansion block, by the invocation node's span
}

// local is a binding of a body: its slot and its type.
type local struct {
	ix model.LocalIx
	t  *rt
}

// breakable is an open loop or labelled block: the values its breaks carry to its exit, by predecessor block.
type breakable struct {
	label string
	vals  []model.Incoming
	typ   *rt
	unit  bool // a break carries no value
	loop  bool
	depth int // the scopes a break or continue to it leaves: those from this depth on
}

// bx translates one body.
type bx struct {
	*typer
	b         *translate.Body
	e         *env
	tasks     []bodyTask
	task      int
	nodes     map[[2]uint32]treesitter.Node
	tc        tctx
	scopes    []map[string]local
	vt        map[model.ValIx]*rt // the type of each value op
	brks      []*breakable
	err       error
	parent    *bx // a closure's enclosing body translation (its captures read its scopes)
	capt      []capture
	move      bool                              // a move closure: captures by value
	bodies    []*model.Body                     // every task's body, by task index (closures filled by their parent)
	result    *rt                               // the declared result of the callable (a closure's: unknown)
	provs     map[model.ValIx]model.Provenance  // the provenance of callee values (FuncRef, opaque)
	members   map[model.ValIx]translate.SymSpec // the member a callee value names by a trait's or a primitive type's path
	binds     map[string]local                  // an or-pattern's bindings: every alternative binds the same slots
	self      treesitter.Node                   // a closure's syntax (its captures are anchored there)
	resite    map[[2]uint32]model.Site          // spans the grammar splits wrongly, re-anchored (see misparsedRange)
	inScope   map[string]bool                   // the traits in scope in the body's module (method lookup)
	fc        *fileCtx                          // the file's source and the trees its macro arguments were parsed into
	us        *unitShapes                       // the shapes (std\'s crates, stubs) the unit reads
	argTypes  []*rt                             // the argument types of the call whose callee path is being translated (multiImpl)
	dscopes   []*dscope                         // each scope's droppable locals (parallel to scopes)
	droppable map[model.LocalIx]*dropLocal      // the droppable locals in scope
	conds     []map[*dropLocal]bool             // the open conditional parts and what they moved out
	constant  int                               // >0 while translating what the compiler evaluates itself: a const's or static's value, a const block
	noMove    int                               // >0 while translating a use that does not move (a field's base, …)
	tries     []tryRegion                       // the finaliser regions droppable locals open
	held      *[]heldDrop                       // the bindings of a refutable pattern being matched (holdDrops)
	startTry  map[model.BlockIx]int             // the finaliser region open when each block was started (-1: none)
	fe        *fileExp                          // the file's expansions (sites map back; hygiene contexts)
	gaps      map[model.Site]bool               // the syntax gaps the body has stated (syntaxGaps)
	expSites  map[model.Site]bool               // the sites of ops an expansion's own tokens produced (OpExpanded)
	inf       *inference                        // local type inference (R16): shared with the body's closures
	resWant   *rt                               // the exact expected result of the call whose callee path is being translated
	// exprTail is the expansion block of an invocation in expression position about to be translated: rustc
	// ignores a `;` ending such an expansion (the lint semicolon_in_expressions_from_macros reports it), so the
	// block's last expression statement is its value.
	exprTail span
	// The impl questions' answers, kept for the body (the impls the unit reads do not change while it is
	// translated): the envs it reads (reachEnvs), the impl implFor finds and whether a type implements a trait.
	envs        []*env
	implFound   map[implAsk]*implRec
	implemented map[implAsk][2]bool
	probes      int // the impls matched against a type by implFor and implements (the work their memo saves)
	// glue is each type's drop glue as dropGlue found it, for the body (glueOf)
	glue  map[string]glueAnswer
	glues int // the types dropGlue reads (the work its memo saves)
}

// capture is one parent variable a closure captures, and the closure's cell for it.
type capture struct {
	name  string
	outer model.LocalIx
	inner local
	mode  model.CaptureMode
}

func newBx(ty *typer, e *env, tasks []bodyTask, k int, nodes map[[2]uint32]treesitter.Node, fe *fileExp) *bx {
	x := &bx{typer: ty, e: e, tasks: tasks, task: k, nodes: nodes, tc: tasks[k].tc, vt: map[model.ValIx]*rt{},
		provs: map[model.ValIx]model.Provenance{}, members: map[model.ValIx]translate.SymSpec{}, fe: fe, expSites: map[model.Site]bool{}}
	origin, _ := fe.origin(tasks[k].start, tasks[k].end) // an expansion's callable stands at its invocation
	x.b = translate.NewBody(ID, int(origin.start))
	x.unresolvedTo()
	x.inScope = x.t.traitsInScope(x.tc.mod)
	x.droppable = map[model.LocalIx]*dropLocal{}
	return x
}

// unresolvedTo sends the typer's unresolved records to this body.
func (x *bx) unresolvedTo() {
	x.typer = &typer{w: x.w, fld: x.fld, t: x.t, unitID: x.unitID, blocks: x.blocks}
	x.note = func(k model.UnresolvedKind, name string, r model.Reason, s *translate.SymSpec, at treesitter.Node) {
		sym := model.NoSym
		if s != nil {
			sym = x.b.Sym(*s)
		}
		x.b.Unresolved(k, name, r, x.site(at), sym, model.NoOp)
	}
}

func (x *bx) fail(format string, args ...any) {
	if x.err == nil {
		x.err = fmt.Errorf(format, args...)
	}
}

// site is a node's site, relative to the callable.
func (x *bx) site(n treesitter.Node) model.Site {
	if s, ok := x.resite[[2]uint32{n.Start(), n.End()}]; ok {
		return s
	}
	o, exp := x.fe.origin(n.Start(), n.End())
	st := x.b.Site(int(o.start), int(o.end))
	if exp {
		x.expSites[st] = true
	}
	return st
}

// hyg is a local's key in the scopes: its name, and for a name an expansion's own tokens wrote, the expansion's
// hygiene context (mixed-site hygiene: it neither captures nor shadows a caller's local of that name).
func (x *bx) hyg(name string, at treesitter.Node) string {
	off := at.Start()
	if x.fe.segAt(off) != nil {
		if id, ok := x.identIn(at, name); ok { // a binding's node (`&self`, `mut x`): its name's token
			off = id.Start()
		}
	}
	return x.hygAt(name, off)
}

// hygAt is the scopes' key of name written by the token at off (hyg).
func (x *bx) hygAt(name string, off uint32) string {
	if s := x.fe.segAt(off); s != nil {
		if c := s.ctxAt(off); c != 0 {
			return name + "\x00" + strconv.FormatUint(uint64(c), 10)
		}
	}
	return name
}

// node is the syntax of a span.
func (x *bx) node(start, end uint32) (treesitter.Node, bool) {
	n, ok := x.nodes[[2]uint32{start, end}]
	return n, ok
}

// Provenance of ops: typed when the op's type is established (the compiler checks Rust's types), syntax for an
// op whose meaning is its syntax (a definition, a use, a jump), Open with the reason where it may miss the truth.
var (
	syn   = model.Prov(model.BasisSyntax, model.CompletenessExact)
	typed = model.Prov(model.BasisTyped, model.CompletenessExact)
)

func open(r model.Reason) model.Provenance { return model.ProvOpen(model.BasisSyntax, r) }

// head is the head of an op yielding a value at n of type t: typed when t is known, else syntax and the type
// unresolved (the model gives every value a type; an unknown one is TypeUnresolved).
func (x *bx) head(n treesitter.Node, t *rt) model.OpHead {
	p := syn
	if t != nil && t.kind != model.TypeUnresolved {
		p = typed
	}
	return model.OpHead{Site: x.site(n), Prov: p, Type: x.tyOf(t)}
}

// headP is a value op's head with an explicit provenance.
func (x *bx) headP(n treesitter.Node, t *rt, p model.Provenance) model.OpHead {
	return model.OpHead{Site: x.site(n), Prov: p, Type: x.tyOf(t)}
}

// stmt is the head of an op yielding no value (a write, a definition).
func (x *bx) stmt(n treesitter.Node, p model.Provenance) model.OpHead {
	return model.OpHead{Site: x.site(n), Prov: p, Type: model.NoType}
}

// tyOf interns a type; an unknown one is TypeUnresolved.
func (x *bx) tyOf(t *rt) model.TypeIx {
	if t == nil {
		t = unresolvedT()
	}
	return intern(x.expand(t), x.b)
}

// typed records a value's type.
func (x *bx) typedV(v model.ValIx, t *rt) model.ValIx {
	if v != model.NoOp && t != nil {
		x.vt[v] = t
	}
	return v
}

// typeOf is a value's type (nil when unknown or no value).
func (x *bx) typeOf(v model.ValIx) *rt {
	if v == model.NoOp {
		return nil
	}
	return x.vt[v]
}

// Scopes.

// bind declares a binding of the innermost scope.
func (x *bx) bind(name string, t *rt, role model.LocalRole, at treesitter.Node) local {
	l := local{ix: x.b.Local(nil, name, x.tyOf(t), role, x.site(at)), t: t}
	x.scopes[len(x.scopes)-1][x.hyg(name, at)] = l
	x.bindDrop(l, at, role)
	return l
}

// temp is a slot the translation introduces.
func (x *bx) temp(t *rt, at treesitter.Node) local {
	return local{ix: x.b.Local(nil, "", x.tyOf(t), model.LocalTemp, x.site(at)), t: t}
}

// lookupLocal finds a binding by name, innermost first; in a closure, a variable of an enclosing body is captured.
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

// semantics is how a value of type t is assigned: a reference, raw pointer or std heap owner (Box, Vec, String,
// Rc, Arc, the std collections) keeps its object (Reference: a move of one shares the heap object
// §5); any other known type is copied bit for bit (a move or a Copy); an unknown type keeps its object, the choice
// that misses no write.
func (x *bx) semantics(t *rt) model.AssignSemantics {
	switch {
	case t == nil || t.kind == model.TypeUnresolved || t.kind == model.TypeParam:
		return model.AssignReference
	case t.kind == model.TypePointer, t.kind == model.TypeFunc, t.kind == model.TypeInterface:
		return model.AssignReference
	}
	for _, h := range heapOwners {
		if x.isItem(t.symOfT(), h) {
			return model.AssignReference
		}
	}
	return model.AssignCopy
}

// heapOwners are the std types whose value owns a heap object (std paths, resolved to their declarations).
var heapOwners = []string{"boxed::Box", "vec::Vec", "string::String", "rc::Rc", "sync::Arc", "collections::HashMap",
	"collections::BTreeMap", "collections::HashSet", "collections::BTreeSet", "collections::VecDeque",
	"collections::LinkedList", "collections::BinaryHeap"}

// envOf is the signatures of a crate: the unit's own, or a std crate's or stub's the unit reads; nil when none.
func (x *bx) envOf(crate string) *env {
	if crate == x.unitID {
		return x.e
	}
	if x.us != nil {
		return x.us.envs[crate]
	}
	return nil
}

// identIn is the identifier (or self) token named name within n, n itself when it is one.
func (x *bx) identIn(n treesitter.Node, name string) (treesitter.Node, bool) {
	if k := x.w.kind(n); (k == "identifier" || k == "self") && x.w.text(n) == name {
		return n, true
	}
	for i := range n.ChildCount() {
		if c, ok := n.Child(i); ok {
			if id, ok := x.identIn(c, name); ok {
				return id, true
			}
		}
	}
	return treesitter.Node{}, false
}
