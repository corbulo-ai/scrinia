package solidity

import (
	"crypto/sha256"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// taskKind is what a translated body is.
type taskKind uint8

const (
	taskCallable taskKind = iota + 1 // a function, modifier, constructor, receive or fallback with a body
	taskCtor                         // the constructor a contract with initialisers and without a written one has
	taskInits                        // a contract's state-variable initialisers (<init>)
	taskInit                         // the file's constants: each constant's value
	taskChain                        // a modified callable's continuation: the next modifier's call, or the body proper
	taskBases                        // a contract's base arguments written in its `is` list (<bases>)
	taskYul                          // a Yul function of a callable's inline assembly (translated where the body defines it)
	taskGetter                       // a public state variable's getter: its body synthesized from the declaration
)

// initName is the name of the method holding a contract's state-variable initialisers, basesName the one evaluating
// the base arguments its `is` list writes: no Solidity identifiers, so no declaration of the program has them.
const (
	initName  = "<init>"
	basesName = "<bases>"
)

// bodyTask is one callable with a body, as the declaration walk declared it: its Callables row, its name in the
// unit, the span of its syntax, and the scope its body is read in.
type bodyTask struct {
	row        uint32
	name       string
	line       uint32
	kind       taskKind
	start, end uint32   // the callable's syntax (taskCtor, taskInits: the contract's; taskInit: none)
	origin     uint32   // the file offset its body's sites count from: its declaration's start (0 for taskInits, taskInit)
	contract   string   // the enclosing contract, interface or library ("" at top level)
	ckind      declKind // its kind
	fn         funcKind
	inits      []initSrc // taskInits: the state variables' initialisers; taskInit: the constants
	callInits  bool      // a constructor of a contract with initialisers: it runs <init> first
	callSuper  bool      // a constructor of a contract with bases: it runs the next constructor of the linearisation
	cstart     uint32    // a constructor: its contract's syntax (the bases and their arguments)
	cend       uint32
	parent     int    // taskChain, taskYul: the task whose body creates this continuation or defines this function; -1 otherwise
	step       int    // taskChain: 1..n, the continuation of modifier step (n: the body proper); taskYul: the function's ordinal
	steps      int    // taskChain, and a modified callable: its number of modifiers
	key        string // a modified callable and its continuations: the callable's member key (continuations key under it)
	getter     string // taskGetter: the state variable
	fnStart    uint32 // taskChain: the modified callable's syntax
	fnEnd      uint32
}

// initSrc is one initialiser: a state variable's (in the constructor's prologue) or a constant's (in the file's
// initialiser), by its declaration's span.
type initSrc struct {
	start, end uint32
	name       string
	owner      string // the declaring contract ("" for a file-level constant)
	constant   bool
	// zero: a state variable with no initialiser: its initial value is its type's zero (Solidity documentation,
	// "Scoping and Declarations": a declared variable has its default value), stored at creation as an
	// initialiser's value is, so the instance's initial state is a write of every state variable
	zero bool
}

// noteBody registers a callable's Callables row and its task (its source hash is both its source and body key: the
// body reads the unit's declarations, whose keys key its sub-unit) with the role the runner calls it as, then its
// Yul functions; it returns the task.
func (dw *declWriter) noteBody(d model.DeclIx, n treesitter.Node, sc scope, name string, ord uint32, fn funcKind, role model.CallableRole) int {
	h := sha256.Sum256(dw.w.t.Text(n))
	row := uint32(len(dw.fb.Fragment().Callables.Decl))
	dw.fb.AddCallable(d, n.Start(), h, h, role, 0)
	dw.tasks = append(dw.tasks, bodyTask{row: row, name: taskName(sc.recv, name, ord), line: dw.w.line(n.Start()), kind: taskCallable,
		start: n.Start(), end: n.End(), origin: n.Start(), contract: sc.contract, ckind: sc.kind, fn: fn, parent: -1})
	task := len(dw.tasks) - 1
	dw.yulClosures(d, n, task, memberKey(sc, name, ord))
	return task
}

// taskName is a callable's name in its unit: owner.name, #ordinal for an overload after the first.
func taskName(recv, name string, ord uint32) string {
	out := name
	if recv != "" {
		out = recv + "." + name
	}
	if ord > 0 {
		out += "#" + strconv.Itoa(int(ord))
	}
	return out
}

// prologue completes a contract's creation (Solidity documentation, "Constructors", "Arguments for Base
// Constructors"): its state-variable initialisers are the body of its method <init> (Callable.Method, private, its
// sites counted from the file's start: an initialiser may be written before the constructor, outside its syntax), in
// declaration order; its constructor — the written one, or the one a contract without one has (`constructor() {}`,
// declared here at the contract) when it has initialisers or a base — runs the next constructor of the instance's
// linearisation (callSuper), then <init>, then its own code.
func (dw *declWriter) prologue(n treesitter.Node, sc scope, first int) {
	var inits []initSrc
	body, ok := n.Field(dw.w.f.body)
	if !ok {
		return
	}
	for i := range body.NamedChildCount() {
		m, _ := body.NamedChild(i)
		if dw.w.kind(m) != "state_variable_declaration" || dw.w.hasToken(m, "constant") {
			continue
		}
		in := initSrc{start: m.Start(), end: m.End(), name: dw.nameOf(m), owner: sc.contract}
		if _, ok := m.Field(dw.w.f.value); !ok {
			if dw.immutable(m) {
				continue // its value is the constructor's assignment: no code reads it before (solc refuses such a read)
			}
			in.zero = true
		}
		inits = append(inits, in)
	}
	bases := dw.p.hasContractBase(ckey{dw.f, sc.contract})
	if len(inits) == 0 && !bases {
		return
	}
	if bases {
		dw.basesMethod(n, sc)
	}
	if len(inits) > 0 {
		is := dw.decl(model.DeclCallable, uint8(model.CallableMethod), initName, sc, n)
		is.Site, is.Type, is.Flags = model.Site{}, dw.funcType(sig{}), model.DeclHasBody|model.DeclSynthetic
		d := dw.fb.AddDecl(is)
		dw.visibility(d, "private")
		dw.fb.AddStateEffect(d, model.StateEffectMutating)
		dw.signature(d, sc, memberKey(sc, initName, is.Ord), sig{}, n)
		h := sha256.Sum256(dw.initText(inits))
		row := uint32(len(dw.fb.Fragment().Callables.Decl))
		dw.fb.AddCallable(d, 0, h, h, model.RoleNone, 0)
		dw.tasks = append(dw.tasks, bodyTask{row: row, name: taskName(sc.recv, initName, is.Ord), line: dw.w.line(n.Start()),
			kind: taskInits, start: n.Start(), end: n.End(), contract: sc.contract, ckind: sc.kind, fn: fnFunction, inits: inits, parent: -1})
	}
	for k := first; k < len(dw.tasks); k++ {
		if t := &dw.tasks[k]; t.fn == fnConstructor && t.contract == sc.contract && t.kind == taskCallable {
			t.callInits, t.callSuper, t.cstart, t.cend = len(inits) > 0, bases, n.Start(), n.End()
			return
		}
	}
	ds := dw.decl(model.DeclCallable, uint8(model.CallableConstructor), "constructor", sc, n)
	ds.Type = dw.funcType(sig{})
	// the default constructor the language gives a contract that writes none: synthetic
	ds.Flags = model.DeclExported | model.DeclHasBody | model.DeclSynthetic
	if sc.deployable {
		ds.Flags |= model.DeclOutside
	}
	c := dw.fb.AddDecl(ds)
	dw.fb.AddStateEffect(c, model.StateEffectMutating)
	dw.signature(c, sc, memberKey(sc, "constructor", ds.Ord), sig{}, n)
	hc := sha256.Sum256(dw.w.t.Text(n))
	row := uint32(len(dw.fb.Fragment().Callables.Decl))
	dw.fb.AddCallable(c, n.Start(), hc, hc, model.RoleNone, 0)
	dw.tasks = append(dw.tasks, bodyTask{row: row, name: taskName(sc.recv, "constructor", ds.Ord), line: dw.w.line(n.Start()),
		kind: taskCtor, start: n.Start(), end: n.End(), origin: n.Start(), contract: sc.contract, ckind: sc.kind,
		fn: fnConstructor, callInits: len(inits) > 0, callSuper: bases, cstart: n.Start(), cend: n.End(), parent: -1})
}

// initText is the source of initialisers, in order.
func (dw *declWriter) initText(inits []initSrc) []byte {
	var out []byte
	for _, in := range inits {
		out = append(out, dw.w.t.Source()[in.start:in.end]...)
		out = append(out, 0)
	}
	return out
}

// initCallable declares the file's initialiser (Callable.PackageInit, role Init) when the file has constants with
// values (file-level and contracts'): its body evaluates each value into its constant, in source order (a
// constant's value is fixed before any code of the program runs: solc substitutes it where it is read).
func (dw *declWriter) initCallable() {
	if len(dw.consts) == 0 {
		return
	}
	ds := dw.decl(model.DeclCallable, uint8(model.CallablePackageInit), "", scope{parent: model.NoDecl, key: "<init>"}, dw.w.t.Root())
	ds.Site, ds.Flags, ds.Name = model.Site{}, model.DeclHasBody, model.NoStr
	d := dw.fb.AddDecl(ds)
	h := sha256.Sum256(dw.initText(dw.consts))
	row := uint32(len(dw.fb.Fragment().Callables.Decl))
	dw.fb.AddCallable(d, 0, h, h, model.RoleInit, 0)
	dw.tasks = append(dw.tasks, bodyTask{row: row, name: "init:" + dw.path, line: 1, kind: taskInit, inits: dw.consts, parent: -1})
}
