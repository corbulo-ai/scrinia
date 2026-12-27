package store

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// unitKey is a unit table row's identity: import path, configuration, variant, directory, the table's order.
type unitKey [4]string

func (t *UnitTable) key(s *model.Strings, i int) unitKey {
	return unitKey{s.At(t.ImportPath[i]), s.At(t.Config[i]), s.At(t.Variant[i]), s.At(t.Dir[i])}
}

// search returns the first row whose identity's first n parts are want's, by binary search over the table's order.
func (t *UnitTable) search(s *model.Strings, want unitKey, n int) (uint32, bool) {
	less := func(a unitKey) bool {
		for k := 0; k < n; k++ {
			if a[k] != want[k] {
				return a[k] < want[k]
			}
		}
		return false
	}
	rows := len(t.ImportPath)
	i := sort.Search(rows, func(i int) bool { return !less(t.key(s, i)) })
	if i == rows {
		return 0, false
	}
	got := t.key(s, i)
	for k := 0; k < n; k++ {
		if got[k] != want[k] {
			return 0, false
		}
	}
	r, err := u32(i, "units")
	return r, err == nil
}

// Row returns the row of the unit (import path, configuration, variant, directory) in t, whose strings are s: the
// one index of the unit table (Generation.UnitOfDir, the link planner and the import rows read it); ok false when no
// unit has that identity.
func (t *UnitTable) Row(s *model.Strings, path, config, variant, dir string) (uint32, bool) {
	return t.search(s, unitKey{path, config, variant, dir}, 4)
}

// addIdentity appends unit u's identity columns to t, interning into in.
func (t *UnitTable) addIdentity(in *model.Interner, u Unit) {
	t.ImportPath, t.Config = append(t.ImportPath, in.Intern(u.str(u.Rec.Head.ImportPath))), append(t.Config, in.Intern(u.str(u.Rec.Head.Config)))
	t.Variant, t.Dir = append(t.Variant, in.Intern(u.str(u.Rec.Head.Variant))), append(t.Dir, in.Intern(u.str(u.Rec.Head.Dir)))
}

// IdentityTable is the unit table of recs (in their canonical order, as ReadUnits returns them) with its identity
// columns only, and its strings: the rows the generation's manifest will give them.
func IdentityTable(recs []Unit) (*UnitTable, *model.Strings) {
	t, s := &UnitTable{}, &model.Strings{}
	in := model.NewInterner(s)
	for _, u := range recs {
		t.addIdentity(in, u)
	}
	return t, s
}

// Imports returns the rows in t (strings s) of the units u's Imports name, and the import paths of the named units
// without a row (their resolve unit failed, so they are not published): never dropped, the importer's calls into
// them have an unknown status.
func (u Unit) Imports(t *UnitTable, s *model.Strings) (rows []int, unpublished []string) {
	im := &u.Rec.Imports
	for j := range im.ImportPath {
		path := u.str(im.ImportPath[j])
		if r, ok := t.Row(s, path, u.str(im.Config[j]), u.str(im.Variant[j]), u.str(im.Dir[j])); ok {
			rows = append(rows, int(r))
			continue
		}
		unpublished = append(unpublished, path)
	}
	return rows, unpublished
}
