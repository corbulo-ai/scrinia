package python

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What a decorated def's name stands for. The def is always known; the name holds what the decorators return
// (Python Language Reference, "Function definitions"):
//
//   - the standard library's decorators that return the function itself, or a function that runs it and nothing else
//     of the program with the same arguments and the same result (standardSame): the name is the function;
//   - a decorator of the repository: the value its body returns, which the call graph follows like any other value;
//   - any other decorator (a library's, a value's): what it returns is not known, and most return the function or
//     something that runs it, so the name may hold either (fn.decorated): a call of it is open, with the function
//     as a candidate.
//
// A module's decorated or rebound def is therefore a variable of the module (kGlobal), which the def statement stores
// that value in.

// standardSame are the standard library's decorators whose result, called, is the function they are handed. made: the
// decorator is what a call of the name returns (@wraps(f)); plain: the name itself (@cache).
//
//   - typing (and typing_extensions) no_type_check, final, override: each sets an attribute and returns its argument;
//   - abc.abstractmethod: likewise;
//   - atexit.register: "returns func unchanged";
//   - functools.wraps(f): update_wrapper sets attributes of the wrapper handed to it and returns that wrapper;
//   - functools.cache, lru_cache: a call runs the function, or gives the result an earlier call of it gave.
var standardSame = map[string]struct{ plain, made bool }{
	"typing.no_type_check": {plain: true}, "typing_extensions.no_type_check": {plain: true},
	"typing.final": {plain: true}, "typing_extensions.final": {plain: true},
	"typing.override": {plain: true}, "typing_extensions.override": {plain: true},
	"abc.abstractmethod": {plain: true}, "atexit.register": {plain: true},
	"functools.wraps": {made: true}, "functools.cache": {plain: true}, "functools.lru_cache": {plain: true, made: true},
}

// decoratorHead is the name decorator d applies, and whether d is a call of it (@f(args)).
func decoratorHead(d *Node) (head *Node, made bool) {
	if d.C == "Call" {
		return d.Node("func"), true
	}
	return d, false
}

// sameDecorator reports a decorator that dotted path qn names, called where made, whose result is the function it is
// handed as far as a call of it goes.
func sameDecorator(qn string, made bool) bool {
	s := standardSame[qn]
	return made && s.made || !made && s.plain
}

// staysItself reports def n of module m, bound once, whose every decorator leaves its name the function
// (standardSame). specs are m's import statements: the names are not resolved yet when a module is declared, and a
// name of the standard library is none of the repository's (ownModules.own).
func (u *unit) staysItself(m *module, specs map[string][]importSpec, n *Node) bool {
	for _, d := range n.List("decorator_list") {
		_, made := decoratorHead(d)
		if !sameDecorator(decoratorPath(m, specs, d), made) {
			return false
		}
	}
	return true
}

// decoratorPath is the dotted path decorator d names by an import statement of module m (specs); "" when the module assigns
// its first name, or which module an import names is not known.
func decoratorPath(m *module, specs map[string][]importSpec, d *Node) string {
	head, _ := decoratorHead(d)
	var rest []string
	for head.C == "Attribute" {
		rest = append(rest, head.Str("attr"))
		head = head.Node("value")
	}
	if head.C != "Name" || has(m.doc.Scope[head.Str("id")], "assigned") {
		return ""
	}
	ss := specs[head.Str("id")]
	if len(ss) != 1 || ss[0].open {
		return ""
	}
	slices.Reverse(rest)
	return strings.Join(append([]string{join(ss[0].base, ss[0].name)}, rest...), ".")
}

// heldBy is the module variable a decorated or rebound def of the name is held in. The def itself is declared under
// the name.
func heldBy(m *module, name string) string { return m.name + "." + name + ".__bound__" }

// decoratorResult is what is known of what a decorator returns for the function it is handed.
type decoratorResult uint8

const (
	resultFollowed decoratorResult = iota // a value the call graph finds: what the decorator's body in the repository returns
	resultSame                            // the function (standardSame)
	resultUnknown                         // not known: the function, or something else
)

// resultOf is what is known of what decorator d returns.
func (x *fn) resultOf(d *Node) decoratorResult {
	head, made := decoratorHead(d)
	if head.C == "Name" && (x.isLocal(head.Str("id")) || x.captured(head.Str("id"))) {
		return resultFollowed // a variable of the function or of one around it
	}
	switch b := x.u.dotted(x.m, x.local, head); b.kind {
	case kGlobal:
		return resultFollowed
	case kFunction:
		if m, _ := x.u.libDef(b.qn); m == nil {
			return resultFollowed
		}
	case kLibrary:
		if sameDecorator(b.qn, made) {
			return resultSame
		}
	case kNone, kClass, kModule, kDynamic, kFailed:
	}
	return resultUnknown
}

// decorated is the value a def's name takes from decorator d applied to function value f: applied is the decorator's
// call on it, which runs whatever the value is.
func (x *fn) decorated(d *Node, out *ctree.Stmt, applied, f *ctree.Expr) *ctree.Expr {
	switch x.resultOf(d) {
	case resultSame:
		return &ctree.Expr{Kind: ctree.ExprSeq, Site: applied.Site, Type: f.Type, X: applied, Y: f}
	case resultUnknown:
		tmp := x.tempLocal("decorated", d, applied)
		out.List = append(out.List, tmp)
		either := &ctree.Expr{Kind: ctree.ExprOpaque, Site: applied.Site, Row: rowValueRef, Reason: model.ReasonOutsideCode, Type: ctree.Basic(model.BasicBool, 0)}
		return &ctree.Expr{Kind: ctree.ExprCond, Site: applied.Site, Type: unknownType(), X: either, Then: x.useTemp(tmp), Else: f}
	case resultFollowed:
	}
	return applied
}

// heldSite is where the first def of name stands: the site of the variable it is held in (heldBy).
func (m *module) heldSite(name string) ctree.Site {
	for _, s := range m.doc.Module.List("body") {
		if (s.C == "FunctionDef" || s.C == "AsyncFunctionDef") && s.Str("name") == name {
			return site(s)
		}
	}
	return ctree.Site{}
}
