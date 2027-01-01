package memgraph

import (
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// In a language where a type stands for those alone that it names as its bases (model.SubtypesDeclared), code that does not know a type of
// the repository has none that stands for it: no library has, and only a module that imports the repository can (query.Break.OtherModules).
// Two things are left open all the same:
//
//   - a type of which the repository has no implementation: a library makes one from the declaration alone while the program runs (a client
//     made of an interface), and what that does is not known. One beside an implementation of the repository's runs that in turn;
//   - an interface, or a class of which no object is made, that a library gives an object of: a call of a library, or a cast, whose result is
//     of that type. The library made one from the declaration, whatever implementations the repository has (a proxy, a plugin that is loaded).
//     An object of any other class is of that class, whoever makes it;
//   - everything, where some code of the language is not read: a type may be declared there.

// madeOutside reports whether a library gives the program an object of type t, one of its own that only names what an object does.
func (gr *Graph) madeOutside(t string) bool {
	o := &gr.ownTypes
	o.made.Do(func() {
		o.given = map[string]bool{}
		for _, f := range gr.fns {
			if f == nil || f.absent || gr.testCode(f.value(0)) {
				continue
			}
			for i, k := range f.b.Ops.Kind {
				ty := f.b.Ops.Type[i]
				if ty == model.NoType || k != model.OpTypeAssert && (k != model.OpCall && k != model.OpOpaqueCall || !gr.runsOutside(f.value(uint32(i)))) {
					continue
				}
				names, _ := namedTypes(&f.b.Types, &f.b.TypeMembers, ty, func(s model.SymIx) (string, bool) { return symKey(f.b, s) })
				for _, n := range names {
					if o.abstract[n] {
						o.given[n] = true
					}
				}
			}
		}
	})
	return o.given[t]
}

// ownDeclared is what the repository's own code declares in the languages of a generation.
type ownDeclared struct {
	types    map[string]model.LanguageID // the types, by key
	unread   map[model.LanguageID]bool   // the languages of which some code is not read
	abstract map[string]bool             // those of types of which no object is made: interfaces, and classes marked so
	made     sync.Once
	given    map[string]bool // those of abstract that a library gives objects of (madeOutside)
}

// noteTypes notes the types that f, file row r of the repository's own code, declares in package pkg.
func (o *ownDeclared) noteTypes(l model.LanguageID, pkg string, f *model.FileFragment) {
	if o.types == nil {
		o.types, o.unread, o.abstract = map[string]model.LanguageID{}, map[model.LanguageID]bool{}, map[string]bool{}
	}
	if skipsDeclarations(f) {
		o.unread[l] = true
	}
	d := &f.Decls
	for x, k := range d.Kind {
		if k != model.DeclTypeDecl || d.Name[x] == model.NoStr || model.TypeDeclKind(d.Sub[x]) == model.TypeDeclAlias {
			continue
		}
		name := f.Strings.At(d.Name[x])
		if r := d.Recv[x]; r != model.NoStr && f.Strings.At(r) != "" {
			name = f.Strings.At(r) + "." + name
		}
		o.types[pkg+"."+name] = l
		if model.TypeDeclKind(d.Sub[x]) == model.TypeDeclInterface || d.Flags[x]&model.DeclAbstract != 0 {
			o.abstract[pkg+"."+name] = true
		}
	}
}

// holdOwnDeclared settles of which languages some code of the repository's own is not read. It runs when the absences are held.
func (gr *Graph) holdOwnDeclared() {
	o := &gr.ownTypes
	if o.types == nil {
		return
	}
	t := &gr.g.Manifest.Files
	own := func(r int) bool {
		u, of := t.Unit[r], gr.g.Manifest.Units.Origin
		return t.Class[r] != model.CodeClassVendored && (u == model.NoIndex || int(u) >= len(of) || of[u] != model.CodeOriginLibrary)
	}
	for _, a := range gr.absentUnits {
		switch gr.Kinds[a.node] {
		case KindFile:
			if r := int(a.node - gr.fileBase); own(r) {
				o.unread[t.Lang[r]] = true
			}
		case KindUnit:
			for r := range t.Path {
				if t.Unit[r] == a.node-gr.unitBase && own(r) {
					o.unread[t.Lang[r]] = true
				}
			}
		default: // the generation's own absence names no code: it may be of any
			for _, l := range o.types {
				o.unread[l] = true
			}
		}
	}
	for _, f := range gr.fns {
		if f == nil || !f.absent || f.fileNode < gr.fileBase || int(f.fileNode-gr.fileBase) >= len(t.Path) {
			continue
		}
		if r := int(f.fileNode - gr.fileBase); own(r) {
			o.unread[t.Lang[r]] = true // a type may be declared in the body
		}
	}
}

// declaredType is the type of the repository that dispatch node x is of, where only a type that names it can stand for it and the
// repository has one that does; else "".
func (gr *Graph) declaredType(x uint32) string {
	if gr.Kinds[x] != KindCallable || gr.Fn(x) || gr.cl.Nodes.Kind[x] != model.LinkUnitDispatch || gr.cl.Nodes.Reason[x] != model.ReasonOutsideCode {
		return ""
	}
	t, ok := gr.recvType(x)
	if !ok {
		return ""
	}
	if k, _, generic := strings.Cut(t, "["); generic {
		t = k
	}
	l, own := gr.ownTypes.types[t]
	if !own || gr.madeOutside(t) || gr.ownTypes.unread[l] || gr.langProfiles[l].Subtypes != model.SubtypesDeclared {
		return ""
	}
	runs := false
	gr.callRows(&gr.Fwd, x, ProductionCode, func(r uint32) { runs = runs || gr.Fn(gr.Fwd.To[r]) })
	if !runs {
		return ""
	}
	return t
}

// onlyModulesAdd is the type at which alone a module that imports the repository could add what dispatch node x runs; else "".
func (gr *Graph) onlyModulesAdd(x uint32) string {
	if k := gr.ownInterface(x); k != "" {
		return k
	}
	return gr.declaredType(x)
}

// restOutside reports whether break b is a call through a type that the repository does not declare, whose candidates are all that the
// repository has for it: whatever else it runs is code outside (query.Break.RestOutside).
func (gr *Graph) restOutside(b ResBreak) bool {
	if b.Kind != "open_dispatch" || b.Reason != model.ReasonOpenDispatch || b.NoneStored || b.Far != b.At || gr.Kinds[b.At] != KindValue ||
		gr.Flags[b.At]&(FlagIndirect|FlagAbsentCandidate|FlagAbsent|FlagBodilessCandidate) != 0 || gr.directFallback(b.At) {
		return false
	}
	if l, ok := gr.languageOf(b.At); !ok || gr.ownTypes.unread[l] {
		return false
	}
	some, all := false, true
	gr.Fwd.Edges(b.At, graphaccess.FamLink, func(e uint32) {
		x := gr.Fwd.To[e]
		if !callKinds[gr.Fwd.Kind[e]] || gr.Fwd.Aux[e]&model.AuxCreation != 0 {
			return
		}
		some = true
		all = all && gr.Kinds[x] == KindCallable && !gr.Fn(x) && gr.cl.Nodes.Kind[x] == model.LinkUnitDispatch &&
			gr.cl.Nodes.Reason[x] == model.ReasonOutsideCode && gr.libraryType(x)
	})
	return some && all
}

// libraryType reports whether dispatch node x is of a type that no code of the repository declares.
func (gr *Graph) libraryType(x uint32) bool {
	t, ok := gr.recvType(x)
	if !ok || gr.ownTypes.types == nil {
		return false
	}
	if k, _, generic := strings.Cut(t, "["); generic {
		t = k
	}
	_, own := gr.ownTypes.types[t]
	return !own
}

// allFollowed reports whether break b is a call through a type whose objects there are all made in the program, as the value-flow record
// states it: what it runs is among the candidates (query.Break.Followed).
func (gr *Graph) allFollowed(b ResBreak) bool {
	if b.Kind != "open_dispatch" || b.Reason != model.ReasonOpenDispatch || b.NoneStored || b.Far != b.At || gr.Kinds[b.At] != KindValue ||
		gr.Flags[b.At]&(FlagIndirect|FlagAbsentCandidate|FlagAbsent|FlagBodilessCandidate) != 0 || gr.directFallback(b.At) || gr.flow.rec == nil {
		return false
	}
	i, ok := gr.flow.site[b.At]
	return ok && gr.flow.rec.SiteKind[i] == model.ValueSiteDispatch && gr.flow.rec.SiteWhy[i] == model.ReasonInvalid && gr.flow.rec.SiteCallees[i].N > 0
}
