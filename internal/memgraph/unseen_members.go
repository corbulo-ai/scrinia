package memgraph

import (
	"cmp"
	"context"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// What the repository's types have from bases that are no code of its own (UnresolvedInherited rows), read with their
// declarations (constants.go) and answered by query.Reader UnseenMembers. A list of the repository's functions
// does not hold such a member: it states it as a gap.

// unseenType is a type with such members as the pass holds it: its declaration node and its file's row, placed when asked.
type unseenType struct {
	node, file uint32
	is         query.UnseenMembers
	key        string // in basesOf, for a type whose file does not state it
}

// basedType is a type and its declared bases, each by package and name, as symKey writes them: what a file that does
// not state what its types inherit still says of them.
type basedType struct {
	class    model.CodeClass
	iface    bool
	abstract bool                 // it is declared abstract
	bases    []query.UnseenMember // Base and Package, in the order the language reads them
}

// holdUnseen holds the rows of fragment f of repository unit u, declared in file row r. A file that keeps its types'
// fields in place (UnitStorageInPlace: a language whose types are deployed) and does not state what they inherit
// (UnitInheritedStated) was made before the index stated it: each of its types that has a base and is not abstract is
// held as one whose members of it are not recorded, with every file's types' bases to follow (outsideBases).
func (gr *Graph) holdUnseen(u, r uint32, pkg string, f *model.FileFragment) {
	stated := f.Header.Semantics&model.UnitInheritedStated != 0
	if !stated && f.Header.Semantics&model.UnitStorageInPlace == 0 {
		return
	}
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return f.Strings.At(x)
	}
	members := map[uint32][]query.UnseenMember{} // by the start of the type's declaration
	v := &f.Unresolveds
	for i, k := range v.Kind {
		s := v.Sym[i]
		if k != model.UnresolvedInherited || s == model.NoSym {
			continue
		}
		m := query.UnseenMember{Name: str(v.Name[i]), Package: str(f.Syms.Pkg[s]), Reason: v.Reason[i].String(), Held: v.Reason[i] == model.ReasonOutsideCode}
		if i < len(v.Sought) { // a fragment stored before the column has none
			m.Library = str(v.Sought[i])
		}
		if f.Syms.Kind[s] == model.SymUnknown {
			m.Base, m.Name = m.Name, ""
		} else {
			m.Base = str(f.Syms.Recv[s])
		}
		members[v.Site[i].Start] = append(members[v.Site[i].Start], m)
	}
	d := &f.Decls
	based := map[model.DeclIx][]query.UnseenMember{}
	for x, k := range d.Kind {
		if p := d.Parent[x]; k == model.DeclBase && p != model.NoDecl {
			b := query.UnseenMember{Base: "?"}
			if t := d.Type[x]; t != model.NoType && f.Types.Sym[t] != model.NoSym {
				s := f.Types.Sym[t]
				b.Base, b.Package = str(f.Syms.Name[s]), str(f.Syms.Pkg[s])
			}
			based[p] = append(based[p], b)
		}
	}
	for x, k := range d.Kind {
		if k != model.DeclTypeDecl {
			continue
		}
		bases, kind := based[model.DeclIx(x)], model.TypeDeclKind(d.Sub[x])
		key := pkg + "." + str(d.Name[x])
		gr.basesOf[key] = basedType{class: f.Header.Class, iface: kind == model.TypeDeclInterface,
			abstract: d.Flags[x]&model.DeclAbstract != 0, bases: bases}
		if kind != model.TypeDeclClass || d.Flags[x]&model.DeclAbstract != 0 || len(bases) == 0 {
			continue
		}
		ms := members[d.Site[x].Start]
		n, ok := gr.Decls[DeclKey{Unit: u, Key: d.Key[x], Plane: KindDecl}]
		if !ok || stated && len(ms) == 0 {
			continue
		}
		line, _ := lineCol(f.LineStarts, d.Site[x].Start)
		gr.unseen = append(gr.unseen, unseenType{node: n, file: r, key: key, is: query.UnseenMembers{Name: str(d.Name[x]), Line: line, Unit: pkg,
			Class: f.Header.Class.String(), Language: gr.langNames[f.Header.Lang], Members: ms, NotRecorded: !stated}})
	}
}

// outsideBases are the bases that are no code of the repository's own among those the type key names has, its bases'
// bases followed: a library's (one whose files are not in the checkout may be an interface, which only its source says),
// a library's copy in the checkout that is no interface (Held), or one that was not found.
func (gr *Graph) outsideBases(key string) []query.UnseenMember {
	var out []query.UnseenMember
	t := gr.basesOf[key]
	seen := map[string]bool{}
	next := slices.Clone(t.bases)
	for len(next) > 0 {
		b := next[0]
		next = next[1:]
		k := b.Package + "." + b.Base
		if seen[k] {
			continue
		}
		seen[k] = true
		of, own := gr.basesOf[k]
		switch {
		case own && of.iface:
		case own && (of.class != model.CodeClassVendored || t.class == model.CodeClassVendored):
			next = append(next, of.bases...)
		default:
			b.Reason, b.Held = model.ReasonNotBuilt.String(), own
			out = append(out, b)
		}
	}
	return out
}

// UnseenMembers are the types with such members, by path and line.
func (r *reader) UnseenMembers(context.Context) ([]query.UnseenMembers, error) {
	out := make([]query.UnseenMembers, 0, len(r.gr.unseen))
	for _, t := range r.gr.unseen {
		if t.is.NotRecorded {
			if t.is.Members = r.gr.outsideBases(t.key); len(t.is.Members) == 0 {
				continue
			}
		}
		t.is.Type, t.is.Path = r.gr.handle(t.node).String(), r.gr.rowPath(t.file)
		out = append(out, t.is)
	}
	slices.SortFunc(out, func(a, b query.UnseenMembers) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}
