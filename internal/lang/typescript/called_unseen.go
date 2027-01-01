package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/imports"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// The methods that run with no call of them written in the repository: those a library calls on an object of a class derived from its own, and
// those the language calls by their name.

// calledUnseen states whether declaration d is such a method. The language calls one of a name of imports.LanguageCalls, and one whose name is
// computed: a symbol of the language (Symbol.iterator, Symbol.toPrimitive, Symbol.dispose), one that Node asks for ([util.inspect.custom], by
// console.log), or a key that whoever has it may call. So it does the getter of an object literal: JSON.stringify, Object.entries, Object.assign
// and {...x} read the object's own properties. A class's getter is its prototype's, and none of them runs it.
func (w *fragWriter) calledUnseen(d *declIR) model.DeclFlags {
	if w.env == nil || w.library != nil || d.kind != model.DeclCallable || d.body == noNode || d.recv == "" ||
		d.name == "" || d.name == "constructor" || strings.HasPrefix(d.name, "#") || d.vis == model.VisibilityPrivate {
		return 0
	}
	var fl model.DeclFlags
	static := d.flags&model.DeclStatic != 0
	if !static && (imports.LanguageCalls(d.name) || computedName(d.name)) || d.sub == uint8(model.CallableGetter) && !w.inClass(d) {
		fl |= model.DeclLanguageCalls
	}
	if w.libraryCalls(d) {
		fl |= model.DeclLibraryCalls
	}
	return fl
}

// inClass reports whether d is declared in a class, rather than in an object literal.
func (w *fragWriter) inClass(d *declIR) bool {
	for p := d.parent; p >= 0 && w.m.decls[p].kind != model.DeclCallable; p = w.m.decls[p].parent { // an accessor is under its field
		if w.m.decls[p].kind == model.DeclTypeDecl {
			return true
		}
	}
	return false
}

// computedName reports whether a member's name is an expression in brackets whose value the text does not say: [key], not ["key"].
func computedName(name string) bool {
	return strings.HasPrefix(name, "[") && !strings.HasPrefix(name, `["`) && !strings.HasPrefix(name, "['")
}

// libraryCalls reports whether method d's class is derived from a library's class that declares a member of its name, or from a base that is
// not read: what such a base calls is not known, so it may be any method of the class, a static one too (React's getDerivedStateFromError).
func (w *fragWriter) libraryCalls(d *declIR) bool {
	recv, name := "", d.recv
	if i := strings.LastIndex(name, "."); i >= 0 {
		recv, name = name[:i], name[i+1:]
	}
	own := tname{pkg: w.m.path, recv: recv, name: name} // the class itself is no base of its own, in a declaration file neither
	seen := map[tname]bool{own: true}
	next := w.env.decls(w.m.path, recv, name)
	for len(next) > 0 { // each class is visited once: the declarations are finite
		l := next[0]
		next = next[1:]
		if l.kind() != model.DeclTypeDecl {
			continue
		}
		repo := repositoryPkg(l.fr.pkg()) && !isDeclarationFile(l.fr.pkg()) && !w.p.libraryModule(l.fr.pkg())
		if !repo && (tname{pkg: l.fr.pkg(), recv: recv, name: l.name()}) != own && len(l.members(d.name, d.flags&model.DeclStatic != 0)) > 0 {
			return true
		}
		if repo && model.TypeDeclKind(l.sub()) != model.TypeDeclClass {
			continue
		}
		for _, t := range l.bases() {
			base, named := l.fr.named(t)
			if !named {
				return true // a base computed at run time, or one of a module that nothing provides
			}
			k := tname{pkg: base.Pkg, recv: base.Recv, name: base.Name}
			if seen[k] {
				continue
			}
			seen[k] = true
			ls := w.env.decls(base.Pkg, base.Recv, base.Name)
			if len(ls) == 0 {
				return true // a library whose declarations are not read
			}
			next = append(next, ls...)
		}
	}
	return false
}

// named is the declaration that type t of fragment fr names; false for a type that names none.
func (fr *tfrag) named(t model.TypeIx) (translate.SymSpec, bool) {
	ty := &fr.f.Types
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed && ty.Kind[t] != model.TypeInstance || ty.Sym[t] == model.NoSym {
		return translate.SymSpec{}, false
	}
	s, y := ty.Sym[t], &fr.f.Syms
	return translate.SymSpec{Kind: y.Kind[s], Pkg: fr.str(y.Pkg[s]), Recv: fr.str(y.Recv[s]), Name: fr.str(y.Name[s])}, true
}
