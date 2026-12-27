package python

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// fileImports are module m's import declarations where importsOf reads them (its top level, inside an if, a try, a
// with or a loop; never a function's or a class's), one per name each statement binds, in source order: import a.b
// imports module a.b (binding a), import a.b as x the same binding x; from m import n imports submodule m.n when the
// unit has it, else member n of m (from m import * every name, ImportDot). A module of the repository is named by
// its file's path; one outside it by its package (the library module's, as calls name it); one the emitter failed
// on by its dotted name, as written. A member is named under the module it is imported from, with its kind as m's
// own source fixes it (unknown otherwise: a re-export, a name m does not bind).
func (u *unit) fileImports(m *module) []ctree.Import {
	path := func(mod string) string {
		if t, ok := u.mods[mod]; ok {
			return t.path
		}
		if u.failed[mod] {
			return mod
		}
		return pyPkg(mod)
	}
	var out []ctree.Import
	var visit func(ns []*Node)
	visit = func(ns []*Node) {
		for _, s := range ns {
			switch s.C {
			case "Import":
				for _, a := range s.List("names") {
					target, as, kind := a.Str("name"), a.Str("asname"), model.ImportAlias
					if as == "" { // import a.b binds a
						as, _, _ = strings.Cut(target, ".")
						kind = model.ImportPlain
					}
					target, _ = u.own.own(m.path, target, "")
					out = append(out, ctree.Import{Site: site(s), Kind: kind, Name: as, Path: path(target)})
				}
			case "ImportFrom":
				for _, a := range s.List("names") {
					name, as := a.Str("name"), a.Str("asname")
					base, _ := u.fromBase(m, s, name)
					kind := model.ImportAlias
					if as == "" {
						as, kind = name, model.ImportPlain
					}
					switch _, sub := u.mods[join(base, name)]; {
					case name == "*":
						out = append(out, ctree.Import{Site: site(s), Kind: model.ImportDot, Name: "*", Path: path(base)})
					case sub:
						out = append(out, ctree.Import{Site: site(s), Kind: kind, Name: as, Path: path(join(base, name))})
					default:
						out = append(out, ctree.Import{Site: site(s), Kind: model.ImportMember, Name: as,
							Member: ctree.ImportMember{Kind: u.memberKind(base, name), Pkg: path(base), Name: name}})
					}
				}
			case "FunctionDef", "AsyncFunctionDef", "ClassDef":
			default:
				for _, f := range []string{"body", "orelse", "finalbody"} {
					visit(s.List(f))
				}
				for _, h := range s.List("handlers") {
					visit(h.List("body"))
				}
			}
		}
	}
	visit(m.doc.Module.List("body"))
	return out
}

// fromBase is the module a from-import statement s of module m imports from: its module, a relative one (level > 0)
// resolved from m's package, an absolute one by its name in the graph (ownModules.own; known: its). name is what the
// statement takes from it.
func (u *unit) fromBase(m *module, s *Node, name string) (base string, known bool) {
	base = s.Str("module")
	if lv := s.Int("level"); lv > 0 {
		pkg := m.name
		if !m.isPackage() {
			pkg = parent(pkg)
		}
		for i := 1; i < lv; i++ {
			pkg = parent(pkg)
		}
		return join(pkg, base), true
	}
	return u.own.own(m.path, base, name)
}

// memberKind is what module base's own source makes its name: a function, a class or a variable it defines, else
// not fixed (unknown).
func (u *unit) memberKind(base, name string) model.SymKind {
	if t, ok := u.mods[base]; ok {
		switch t.defined[name].kind {
		case kFunction:
			return model.SymFunction
		case kClass:
			return model.SymType
		case kGlobal:
			if t.defined[name].qn == heldBy(t, name) {
				return model.SymFunction // a decorated or rebound def: the module declares the function under the name
			}
			return model.SymGlobal
		case kNone, kModule, kDynamic, kLibrary, kFailed:
		}
	}
	return model.SymUnknown
}
