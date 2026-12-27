package python

import (
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Module values. A module is an object at run time (sys.modules holds one per module): an import binds a name to
// it, and its attributes are the module's globals. A module of the unit named as a value — a name an import binds
// (import app.urls, from app import urls), an attribute chain of modules (app.urls) — is the module object
// (moduleRef: the address of a global of the module's qualified name marked model.SymModule). A string a catalogue rule names as a
// module (ModulePath: Django's include("app.urls")) is the same value where the import resolver resolves the string
// as an absolute module path: a module of the unit is its object, a module outside the repository the library's
// value (as a library module bound by an import is), and a string naming no module the resolver knows stays the
// string, never guessed. One resolver serves both: the unit's own (moduleBinding).
//
// TypeScript names a module by a read of a model.SymPackage symbol (require.resolve): there a module is a package of
// the index, the symbol's Pkg its identity, and link reads the package's callables. A Python module is no package of
// the index — every module is a file of the one unit python/program — so a SymPackage could name it only by putting a
// module path where a package identity is read. And a read is a value from memory that any object may be: a list
// router's patterns handed to a call beside such a read (include's argument) meet it only as two foreign objects
// (alias_unknown on every route of the list), where the address of the module's storage is one known object.

// ModulePath is an argument of a library callee that a catalogue rule names as a module (catalog Entry.ModulePaths):
// the callee by its package, receiver class and name as the translation names a library callee (Pkg "py:m"),
// positional argument Arg or the argument passed under Keyword.
type ModulePath struct {
	Pkg, Recv, Name string
	Arg             uint8
	Keyword         string
}

// modulePathCallee is a library callee's identity among the module paths.
type modulePathCallee struct{ pkg, recv, name string }

// setModulePaths holds paths by callee, and their digest (the code version mixes it in).
func (l *Language) setModulePaths(paths []ModulePath) {
	l.modulePaths = map[modulePathCallee][]ModulePath{}
	keys := make([]string, 0, len(paths))
	for _, p := range paths {
		k := modulePathCallee{p.Pkg, p.Recv, p.Name}
		l.modulePaths[k] = append(l.modulePaths[k], p)
		keys = append(keys, fmt.Sprintf("%s|%s|%s|%d|%s", p.Pkg, p.Recv, p.Name, p.Arg, p.Keyword))
	}
	sort.Strings(keys)
	l.modulePathsDigest = strings.Join(keys, "\n")
}

// moduleRef is the module object of module qn of the unit, named at at: the address of the module's storage (a
// global marked model.SymModule), one known object whose cells are the module's globals — never a value read from
// memory that any object could be.
func moduleRef(at ctree.Site, qn string) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprAddr, Site: at, Type: unknownType(),
		X: &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknownType(), Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: qn, Module: true}}}
}

// moduleValue is the value of a name or attribute chain b binds to a module: the unit's module object, or a library
// module's value by its dotted path; nil for any other binding.
func moduleValue(at ctree.Site, b binding) *ctree.Expr {
	switch b.kind {
	case kModule:
		return moduleRef(at, b.qn)
	case kLibrary:
		return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknownType(), Sym: librarySym(ctree.SymGlobal, b.qn)}
	case kNone, kFunction, kClass, kGlobal, kDynamic, kFailed:
	}
	return nil
}

// modulePathArgs makes each argument of call sym (a library callee) that a catalogue rule names as a module, and is
// written as a string, the module that string names (moduleNamed): positional ones in pos, keyword ones in kws; a list
// or tuple display there is a list of modules, each element so.
func (x *fn) modulePathArgs(sym ctree.Sym, pos, kws []*ctree.Expr) {
	for _, p := range x.u.l.modulePaths[modulePathCallee{sym.Pkg, sym.Owner, sym.Name}] {
		var at *ctree.Expr
		if int(p.Arg) < len(pos) && !pos[p.Arg].Spread {
			at = pos[p.Arg]
		}
		for _, k := range kws {
			if p.Keyword != "" && k.Keyword == p.Keyword {
				at = k
			}
		}
		if at == nil {
			continue
		}
		if at.Kind == ctree.ExprCollection && at.Keys == nil {
			for i, e := range at.Args {
				at.Args[i] = x.moduleNamed(e)
			}
			continue
		}
		*at = *x.moduleNamed(at)
	}
}

// moduleNamed is e, a string literal naming a module by its absolute dotted path, as that module's value
// (moduleValue: the import resolver's binding of the path); e itself for any other expression, and for a string
// naming no module of the unit nor a library module (a dotted path below a package of the unit that the unit has no
// module of).
func (x *fn) moduleNamed(e *ctree.Expr) *ctree.Expr {
	if e == nil || e.Kind != ctree.ExprLit || e.Lit != model.LitString || e.Spread {
		return e
	}
	path := e.Text
	if path == "" || strings.HasPrefix(path, ".") || strings.HasSuffix(path, ".") || strings.Contains(path, "..") {
		return e
	}
	path, known := x.u.own.own(x.m.path, path, "")
	if !known {
		return e
	}
	b := x.u.moduleBinding(path)
	if b.kind == kLibrary && (x.u.packageOf(firstPart(path)) || x.u.mods[firstPart(path)] != nil) {
		return e // a path into a package of the unit that names no module of it: no module the resolver knows
	}
	v := moduleValue(e.Site, b)
	if v == nil {
		return e
	}
	v.Keyword = e.Keyword
	return v
}

// firstPart is the first component of dotted path p.
func firstPart(p string) string {
	first, _, _ := strings.Cut(p, ".")
	return first
}
