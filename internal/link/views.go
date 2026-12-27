package link

import (
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Views: which units' declarations a build holds, and the nodes of a sealed interface per view of its package.

// unitView is the repository units whose declarations build unit u's build holds: u itself when it owns files, and
// the units its Imports name (the owners of the files it selects but does not own, and of the files of the units it
// imports), sorted.
func unitView(u *store.Unit) []unitID {
	var view []unitID
	if len(u.Rec.Files.Path) > 0 {
		view = append(view, unitIDOf(u))
	}
	im, s := &u.Rec.Imports, &u.Rec.Strings
	for j := range im.ImportPath {
		view = append(view, unitID{path: s.At(im.ImportPath[j]), config: s.At(im.Config[j]), variant: s.At(im.Variant[j]),
			dir: s.At(im.Dir[j]), kind: model.LinkUnitRepo})
	}
	sort.Slice(view, func(i, j int) bool { return idLess(view[i], view[j]) })
	return view
}

// unitIDOf is build unit u's identity as a repository unit.
func unitIDOf(u *store.Unit) unitID {
	path, config, variant, dir := u.Identity()
	return unitID{path: path, config: config, variant: variant, dir: dir, kind: model.LinkUnitRepo}
}

// sealedView is the units of package pkg in view: what names the node of a sealed interface of pkg a call site of
// a unit with that view reaches. A sealed interface's methods are declared in its own package (callsSealed), so two
// builds holding the same units of it hold the same candidates; a package and its test variant hold different ones.
func sealedView(view []unitID, pkg string) []unitID {
	var out []unitID
	for _, u := range view {
		if u.path == pkg {
			out = append(out, u)
		}
	}
	return out
}

// unionView is the sorted union of two sorted views.
func unionView(a, b []unitID) []unitID {
	out := make([]unitID, 0, len(a)+len(b))
	for len(a) > 0 || len(b) > 0 {
		switch {
		case len(b) == 0 || len(a) > 0 && idLess(a[0], b[0]):
			out, a = append(out, a[0]), a[1:]
		case len(a) == 0 || idLess(b[0], a[0]):
			out, b = append(out, b[0]), b[1:]
		default:
			out, a, b = append(out, a[0]), a[1:], b[1:]
		}
	}
	return out
}

// meets reports whether view holds some unit of units.
func meets(view, units []unitID) bool {
	for _, u := range units {
		if holds(view, u) {
			return true
		}
	}
	return false
}

// viewText is a view's canonical text (a key part).
func viewText(view []unitID) string {
	var b strings.Builder
	for _, u := range view {
		b.WriteString(u.path + "\x00" + u.config + "\x00" + u.variant + "\x00" + u.dir + "\x01")
	}
	return b.String()
}

// holds reports whether view (sorted) holds unit id.
func holds(view []unitID, id unitID) bool {
	i := sort.Search(len(view), func(i int) bool { return !idLess(view[i], id) })
	return i < len(view) && view[i] == id
}

// sealedGroup is one node view of the sealed interfaces a unit declares: the units of its package that some builds
// hold (view: the nodes' keys hold it, ifaceNodeKey), the declarations those builds hold (full: the union of their
// views) and the views of the other configurations of their variants that compile some of those units' files
// (others). sealCands limits the nodes' candidates by them.
type sealedGroup struct {
	view, full []unitID
	others     [][]unitID
}

// sealedGroups are the node views of the sealed interfaces unit i declares: one per distinct view of its package
// among the units whose builds hold unit i (itself included), in unit order. A call site reaches the node of its own
// unit's view of the package (an importer's view of it is the view of the unit it imports).
func sealedGroups(i int, ids []unitID, views [][]unitID, byPath map[string][]int) []sealedGroup {
	self := ids[i]
	var out []sealedGroup
	at := map[string]int{}
	for _, j := range byPath[self.path] {
		if j != i && !holds(views[j], self) {
			continue
		}
		sv := sealedView(views[j], self.path)
		g, ok := at[viewText(sv)]
		if !ok {
			g = len(out)
			at[viewText(sv)] = g
			out = append(out, sealedGroup{view: sv})
		}
		out[g].full = unionView(out[g].full, views[j])
		for _, k := range byPath[self.path] {
			if ids[k].variant == ids[j].variant && ids[k].config != ids[j].config && meets(views[k], sv) {
				out[g].others = append(out[g].others, views[k])
			}
		}
	}
	return out
}

// groups are the node views of interface d declared by a unit whose sealed views are sealed: those for an interface
// whose calls run only repository code (declared.closed, as the call rows key it: callsSealed), one without a view
// otherwise.
func (d declared) groups(sealed []sealedGroup) []sealedGroup {
	if d.closed {
		return sealed
	}
	return []sealedGroup{{}}
}

// sealCands limits the candidates of the nodes of a sealed interface built for one unit to the declarations its
// build holds (view, unitView), as never-returns cuts are decided per unit (derive/noreturn_cond.go): a declaration
// only another variant's build holds (a package's test files, for its production unit) is no candidate of the
// unit's call sites. A declaration that only another configuration of the same variant holds (others: the views of
// those configurations whose builds compile some of this unit's files) is what a site reaches when its body is
// compiled there (a method declared once per build condition, a type only that configuration declares): the node
// lists it, its presence that configuration's unit, and stays closed — every configuration selecting a file is an
// indexed unit, so the set over all of them is complete (a fact carries its presence condition).
// Library candidates are in every build that imports them.
func sealCands(ns []builtNode, view []unitID, others [][]unitID, work *int64) {
	for i := range ns {
		n := &ns[i]
		kept := n.cands[:0]
		for _, c := range n.cands {
			*work++
			if c.id.kind != model.LinkUnitRepo || holds(view, c.id) {
				kept = append(kept, c)
				continue
			}
			for _, o := range others {
				*work++
				if holds(o, c.id) {
					kept = append(kept, c)
					break
				}
			}
		}
		n.cands = kept
	}
}
