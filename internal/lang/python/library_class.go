package python

import (
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang"
)

// Library classes for the repository's code, and the names library declarations are published under.
//
// A library unit declares under its file's path; the catalogue's rules name a library's declarations as a consumer
// imports them (py:flask Flask.route). The published name of a library function or class is the dotted path the
// repository's code names it by (libWorld.aliases): the unit states it (lang.PublishedName, front.LibraryRead), and
// link reads a declaration's rules by it. A method is published under its class's name. One an instance inherits is
// declared on a base class, and which class's rule a call of it answers to is the receiver's, which the base's one
// declaration cannot say: the base is published under the class its inherited methods are called through when
// that is one class; when two classes' instances call through one base, each call keeps the identity of its
// receiver's class as the repository names it — the library reference it is with nothing held — so each rule binds
// on the calls of its own class, and nothing is picked.

// constructible reports a library class whose construction the source read establishes: along its MRO (unit.mro),
// the first class to define __init__ or __new__ defines __init__, once (__new__ builds the instance itself); where
// none does, the whole MRO is known. A class whose MRO reaches a builtin or a class of a library not read (or a
// metaclass) before that is not: the repository's code naming it names the library reference.
func (u *unit) constructible(qn string) bool {
	lin, known := u.mro(qn)
	for _, c := range lin { // the MRO (unit.mro): the first class defining __new__ or __init__ decides
		if _, own := c.methods["__new__"]; own {
			return false
		}
		if _, own := c.methods["__init__"]; own {
			return c.defs["__init__"] == 1
		}
	}
	return known // a part of the MRO not known may define either
}

// inheritedCall is a call (or a construction) e on a value of library class cls of a method class owner, a base of
// cls, declares.
type inheritedCall struct {
	e          *ctree.Expr
	cls, owner string
}

// inherited notes e, a call on a value of class cls of a method class owner declares, when cls is a library class
// and owner another: a method the instance inherits.
func (u *unit) inherited(cls, owner string, e *ctree.Expr) *ctree.Expr {
	if u.lib != nil && owner != "" && owner != cls && u.libraryClass(cls) && u.libraryClass(owner) {
		u.lib.calls = append(u.lib.calls, inheritedCall{e: e, cls: cls, owner: owner})
	}
	return e
}

// publishedAs is the name the repository's code names library function or class qn by: the module and the name of
// its dotted path. Of several the shallowest path, then the first in order, holds (a package's own name before a
// submodule's). ok false when the repository names it by none.
func (w *libWorld) publishedAs(qn string) (mod, name string, ok bool) {
	var paths []string
	for p := range w.aliases[qn] {
		if strings.Contains(p, ".") {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return "", "", false
	}
	sort.Slice(paths, func(i, j int) bool {
		if a, b := strings.Count(paths[i], "."), strings.Count(paths[j], "."); a != b {
			return a < b
		}
		return paths[i] < paths[j]
	})
	i := strings.LastIndex(paths[0], ".")
	return paths[0][:i], paths[0][i+1:], true
}

// settleInherited decides, per base class the repository's calls reach an inherited method through, how those
// calls are named: a base reached through one class is published under that class's name (the returned map: base →
// that class); the calls through a base two classes share, or one the repository also names itself, are rewritten
// to name their receiver's class by the repository's path for it, as they do with nothing held.
func (u *unit) settleInherited() map[string]string {
	w := u.lib
	through := map[string]map[string]bool{}
	for _, c := range w.calls {
		if through[c.owner] == nil {
			through[c.owner] = map[string]bool{}
		}
		through[c.owner][c.cls] = true
	}
	one := map[string]string{}
	for owner, classes := range through {
		if _, _, named := w.publishedAs(owner); len(classes) == 1 && !named {
			for cls := range classes {
				one[owner] = cls
			}
		}
	}
	for _, c := range w.calls {
		if _, single := one[c.owner]; single {
			continue
		}
		mod, name, ok := w.publishedAs(c.cls)
		if !ok {
			continue // a receiver the repository names by no path: its call names the declaration
		}
		if c.e.Kind == ctree.ExprConstruct {
			c.e.Kind, c.e.Heap = ctree.ExprCall, false
			c.e.Sym = ctree.Sym{Kind: ctree.SymFunction, Pkg: pyPkg(mod), Name: name}
			continue
		}
		c.e.Sym = ctree.Sym{Kind: ctree.SymMethod, Pkg: pyPkg(mod), Owner: name, Name: c.e.Sym.Name}
	}
	return one
}

// published are the published names of the library declarations nd keeps (front.LibraryRead.Published): each class
// and function under the path the repository names it by, a class's constructor as the call of the class, and a
// base class reached through one class (through: settleInherited) under that class's name.
func (u *unit) published(nd *needs, through map[string]string) []lang.PublishedName {
	var out []lang.PublishedName
	class := func(decl, as string) {
		c := u.classes[decl]
		mod, name, ok := u.lib.publishedAs(as)
		if c == nil || !ok || !nd.classes[decl] {
			return
		}
		pkg, local := libraryUnitID(c.mod.lib), c.node.Str("name")
		out = append(out, lang.PublishedName{Pkg: pkg, Path: local, Module: pyPkg(mod), Base: name, Name: name})
		if owner, exact := u.method(as, "__init__"); exact && owner == decl {
			// constructing the class runs this __init__: the call of the class, as the rules state a constructor
			out = append(out, lang.PublishedName{Pkg: pkg, Path: local + ".__init__", Module: pyPkg(mod), Name: name})
		}
	}
	for _, qn := range sortedKeys(nd.classes) {
		class(qn, qn)
	}
	for _, base := range sortedKeys(through) {
		class(base, through[base])
	}
	for _, qn := range sortedKeys(nd.funcs) {
		m, n := u.libDef(qn)
		mod, name, ok := u.lib.publishedAs(qn)
		if n == nil || !ok {
			continue
		}
		out = append(out, lang.PublishedName{Pkg: libraryUnitID(m.lib), Path: n.Str("name"), Module: pyPkg(mod), Name: name})
	}
	return out
}
