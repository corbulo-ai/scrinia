package cfamily

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// altKey is what several declarations of one file may share: a name in a name space (a tag, a typedef name, a
// variable, or a function with its signature).
type altKey struct {
	file, space, name string
}

// alternatives settles the declarations of one file that share a name and name space, each at its own place, so
// the file declares the name once. A translation unit holds at most one definition of a name, so several come from
// one of three things, each with its own answer:
//
//   - a repeated declaration of one thing, which is one declaration: a function declared twice with no body, a
//     typedef written twice for the same type (C11 allows it), a variable's tentative definitions beside its
//     definition (int n; … int n = 0;). The definition stands (the first declaration where there is none) and the
//     others are dropped: they say nothing more.
//   - declarations clang found invalid (in a unit lacking a header, a macro call read as a function definition, once
//     per call): they are set aside, each a not-modelled record of the file for its unit's reason, and say nothing
//     of the name. Where every one is invalid the first stands, its types unknown and its body not translated.
//   - definitions that differ, in arms of a conditional the units select differently (each unit read one). Which
//     one the program has depends on how it is built, so none is stated as the definition: the first stands as the
//     declaration with what depends on the arm left open (a function's body is not translated, a typedef's type and
//     a variable's initialiser are not known; a record keeps its own members, and its member set is open), and each
//     other is a not-modelled record of the file.
//
// The order is the file's (by offset), which no unit order changes.
func (p *program) alternatives() {
	groups := map[altKey][]*Decl{}
	var order []altKey
	for _, d := range p.decls {
		p.members(d)
		k := altKey{file: d.File, name: d.Self.Q}
		switch d.Decl {
		case "Var":
			k.space = "variable"
		case "Typedef":
			k.space = "typedef"
		case "Record", "Enum":
			k.space = "tag"
		case "Function":
			k.space, k.name = "function", d.Self.Q+"\x00"+overloadKey(d.Self)
		default:
			continue
		}
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], d)
	}
	drop := map[*Decl]bool{}
	for _, k := range order {
		g := groups[k]
		if len(g) < 2 {
			continue
		}
		sort.SliceStable(g, func(i, j int) bool { return g[i].At < g[j].At })
		if g = p.setAsideInvalid(g, drop); len(g) < 2 {
			continue
		}
		defs := definitions(k.space, g)
		keep := g[0]
		if len(defs) > 0 {
			keep = defs[0]
		}
		keep.ArmsDiffer = keep.ArmsDiffer || len(defs) > 1
		for _, d := range g {
			if d == keep {
				continue
			}
			drop[d] = true
			if len(defs) > 1 && isOf(defs, d) {
				p.unstated(d, RowAlternative, model.ReasonBuildModeDependent)
			}
		}
	}
	p.oneKind(drop)
	if len(drop) == 0 {
		return
	}
	kept := p.decls[:0]
	for _, d := range p.decls {
		if !drop[d] {
			kept = append(kept, d)
		}
	}
	p.decls = kept
}

// oneKind settles the names a file declares both as a variable and as a function, among the declarations drop does
// not hold. The two share one name space, so a unit that compiles has one or the other: both come from a unit
// clang recovered in (with a macro's header absent, MACRO(fn); beside the function fn reads as a variable fn, and a
// second TEST(a, b) { beside the first as a variable TEST), or from arms the units select differently. The
// declarations clang found invalid are set aside (setAsideInvalid). Of what is left, the kind of the first in the
// file stands and each declaration of the other kind is a not-modelled record of the file: for the unit's reason
// where every one is invalid, else as an alternative the build selects. A function's overloads are one kind.
func (p *program) oneKind(drop map[*Decl]bool) {
	groups := map[altKey][]*Decl{}
	var order []altKey
	for _, d := range p.decls {
		if drop[d] || d.Self.Owner != "" || d.Decl != "Var" && d.Decl != "Function" {
			continue
		}
		k := altKey{file: d.File, space: "ordinary", name: d.Self.Q}
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], d)
	}
	for _, k := range order {
		g := groups[k]
		if !kindsDiffer(g) {
			continue
		}
		sort.SliceStable(g, func(i, j int) bool { return g[i].At < g[j].At })
		valid := g[:0:0]
		for _, d := range g {
			if !d.Invalid {
				valid = append(valid, d)
			}
		}
		row, left := RowAlternative, valid
		if len(valid) == 0 {
			row, left = RowInvalidDecl, g
		}
		for _, d := range g {
			switch {
			case d.Invalid && len(valid) > 0:
				drop[d] = true
				p.unstated(d, RowInvalidDecl, p.gaps.unit(p.unitOf[d]))
			case d.Decl != left[0].Decl && row == RowInvalidDecl:
				drop[d] = true
				p.unstated(d, row, p.gaps.unit(p.unitOf[d]))
			case d.Decl != left[0].Decl:
				drop[d], left[0].ArmsDiffer = true, true
				p.unstated(d, row, model.ReasonBuildModeDependent)
			}
		}
	}
}

// members settles the members of record d that share an overload key (one name, one parameter list). clang lists
// such a pair where it found one of them invalid: a parameter type an absent header declares reads as int, so
// Arg(dep::view *) beside Arg(int *) is a second Arg(int *). The members clang found invalid are set aside for the
// valid one, each a not-modelled record of its file for the unit's reason; where every one is invalid the first
// stands (its types unknown, its body not translated). Valid members are left as they are.
func (p *program) members(d *Decl) {
	groups := map[string][]*Decl{}
	for _, m := range d.Methods {
		groups[overloadKey(m.Self)] = append(groups[overloadKey(m.Self)], m)
	}
	if len(groups) == len(d.Methods) {
		return
	}
	drop := map[*Decl]bool{}
	for _, m := range d.Methods {
		g := groups[overloadKey(m.Self)]
		if len(g) < 2 || g[0] != m {
			continue
		}
		keep := g[0]
		for _, x := range g {
			if !x.Invalid {
				keep = nil
			}
		}
		for _, x := range g {
			if x.Invalid && x != keep {
				drop[x] = true
				p.unstated(x, RowInvalidDecl, p.gaps.unit(p.unitOf[d]))
			}
		}
	}
	kept := d.Methods[:0]
	for _, m := range d.Methods {
		if !drop[m] {
			kept = append(kept, m)
		}
	}
	d.Methods = kept
}

// kindsDiffer reports declarations of more than one kind.
func kindsDiffer(g []*Decl) bool {
	for _, d := range g[1:] {
		if d.Decl != g[0].Decl {
			return true
		}
	}
	return false
}

// setAsideInvalid drops from group g (in file order) the declarations clang found invalid, each a record of its
// file, and returns the others; where all are invalid it keeps the first.
func (p *program) setAsideInvalid(g []*Decl, drop map[*Decl]bool) []*Decl {
	var valid []*Decl
	for _, d := range g {
		if !d.Invalid {
			valid = append(valid, d)
		}
	}
	if len(valid) == len(g) {
		return g
	}
	if len(valid) == 0 {
		valid = g[:1]
	}
	for _, d := range g {
		if d.Invalid && d != valid[0] {
			drop[d] = true
			p.unstated(d, RowInvalidDecl, p.gaps.unit(p.unitOf[d]))
		}
	}
	return valid
}

// unstated records declaration d, which the file's tree does not state, as a not-modelled part of its file.
func (p *program) unstated(d *Decl, row uint16, why model.Reason) {
	f := p.file(d.File)
	f.Opaque = append(f.Opaque, ctree.FileOpaque{Site: ctree.Site{Start: d.S, End: d.E}, Row: row, Reason: why,
		Open: model.LayerDecl | model.LayerControl | model.LayerValue | model.LayerCall})
}

// definitions are the declarations of group g (one name of one space, in file order) that define it, one for each
// distinct definition: a function's bodies, a variable's initialised definitions, a tag's definitions, and a
// typedef's distinct types (the same type written again is the same definition).
func definitions(space string, g []*Decl) []*Decl {
	var out []*Decl
	seen := map[string]bool{}
	for _, d := range g {
		switch space {
		case "function":
			if d.Body == nil {
				continue
			}
		case "variable":
			if d.Init == nil {
				continue
			}
		case "typedef":
			if d.Aliased == nil || seen[d.Aliased.Class+"\x00"+d.Aliased.Spell] {
				continue
			}
			seen[d.Aliased.Class+"\x00"+d.Aliased.Spell] = true
		}
		out = append(out, d)
	}
	return out
}

func isOf(ds []*Decl, d *Decl) bool {
	for _, x := range ds {
		if x == d {
			return true
		}
	}
	return false
}
