package link

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// syntheticUnit is a build unit record with an import path and the paths it imports (configuration and variant
// fixed, so the unit table's Row matches them).
func syntheticUnit(path string, imports ...string) store.Unit {
	var r store.UnitRecord
	in := model.NewInterner(&r.Strings)
	r.Head = store.UnitHead{ImportPath: in.Intern(path), Config: in.Intern("c"), Variant: in.Intern("v"), Dir: in.Intern(path)}
	for _, p := range imports {
		im := &r.Imports
		im.ImportPath, im.Config = append(im.ImportPath, in.Intern(p)), append(im.Config, in.Intern("c"))
		im.Variant, im.Dir = append(im.Variant, in.Intern("v")), append(im.Dir, in.Intern(p))
	}
	return store.Unit{Name: path, Rec: r}
}

// accessorFixture is one unit's accessor input of n fields of one type, each written once, in one blob.
func accessorFixture(t *testing.T, rd store.Reader, n int) accessorInput {
	t.Helper()
	sc := &model.LinkScan{}
	in := model.NewInterner(&sc.Strings)
	ex := &sc.Exports
	add := func(kind model.DeclKind, recv, name string) model.KeyHash {
		k := model.StableKey{Package: "p", Name: name, Receiver: recv}.Hash()
		ex.Recv, ex.Name, ex.Ord = append(ex.Recv, in.Intern(recv)), append(ex.Name, in.Intern(name)), append(ex.Ord, 0)
		ex.Key, ex.Kind, ex.Sub = append(ex.Key, k), append(ex.Kind, kind), append(ex.Sub, 0)
		ex.Params, ex.Results, ex.Flags = append(ex.Params, 0), append(ex.Results, 0), append(ex.Flags, 0)
		return k
	}
	add(model.DeclTypeDecl, "", "T")
	tb := &model.LinkTable{}
	tin := model.NewInterner(&tb.Strings)
	u := &tb.Units
	u.Path, u.Config, u.Variant, u.Dir, u.Kind = append(u.Path, tin.Intern("p")), append(u.Config, tin.Intern("c")),
		append(u.Variant, tin.Intern("v")), append(u.Dir, tin.Intern("p")), append(u.Kind, model.LinkUnitRepo)
	fn := model.StableKey{Package: "p", Name: "set"}.Hash()
	tb.Keys = append(tb.Keys, fn)
	for i := 0; i < n; i++ {
		k := add(model.DeclField, "T", fmt.Sprintf("f%d", i))
		tb.Keys = append(tb.Keys, k)
		e := &tb.Edges
		e.Kind, e.Src = append(e.Kind, model.EdgeVFieldWrite), append(e.Src, model.LinkRef{Key: 0, Sub: uint32(i)})
		e.Dst, e.Aux = append(e.Dst, model.LinkRef{Key: uint32(len(tb.Keys) - 1)}), append(e.Aux, 0)
		e.Prov, e.Reason = append(e.Prov, exact), append(e.Reason, model.ReasonInvalid)
	}
	b := store.NewBuilder(store.KindLinks, store.NewStamps(0))
	require.NoError(t, b.Add(store.SecLinks, 0, 0, tb))
	data, err := b.Bytes()
	require.NoError(t, err)
	a := store.AddrOf(data)
	require.NoError(t, rd.Source.Put(context.Background(), rd.Project, a, bytes.NewReader(data)))
	return accessorInput{members: []accessorMember{{id: unitID{path: "p", config: "c", variant: "v", dir: "p", kind: model.LinkUnitRepo},
		scan: sc, blobs: []store.Addr{a}}}}
}

// An accessor group's work grows with its own exports and rows only: it waits for the
// groups importing it, so 1,000 units that do not import it add nothing to its input; and its work for a unit of
// 10n fields and rows is within 12× that of n.
func TestAccessorCostGrowth(t *testing.T) {
	units := []store.Unit{syntheticUnit("p"), syntheticUnit("q", "p")}
	for i := 0; i < 1000; i++ {
		units = append(units, syntheticUnit(fmt.Sprintf("other%04d", i)))
	}
	// The link stage's units are in canonical order (store.ReadUnits): its unit table's index searches it.
	sort.Slice(units, func(i, j int) bool { return units[i].Name < units[j].Name })
	groupOf := func(units []store.Unit, path string) ([][]int, int) {
		groups, deps := accessorGroups(units)
		for g, ms := range groups {
			for _, u := range ms {
				if units[u].Name == path {
					var names []string
					for _, d := range deps[g] {
						for _, m := range groups[d] {
							names = append(names, units[m].Name)
						}
					}
					require.Equal(t, []string{"q"}, names, "only q, which imports p, comes before p")
					return groups, g
				}
			}
		}
		t.Fatalf("no group of %s", path)
		return nil, 0
	}
	groupOf(units, "p")
	groupOf([]store.Unit{syntheticUnit("p"), syntheticUnit("q", "p")}, "p")

	dir := store.Dir{Root: t.TempDir()}
	pins, err := dir.OpenPins("x")
	require.NoError(t, err)
	defer func() { require.NoError(t, pins.Close()) }()
	dir.Pins = pins
	rd := store.Reader{Source: dir, Project: "x"}
	work := map[int]int64{}
	for _, n := range []int{100, 1000} {
		sets, _, w, err := accessorSets(context.Background(), rd, accessorFixture(t, rd, n))
		require.NoError(t, err)
		fs := sets[0]
		require.Len(t, fs.Key, n)
		for i := range fs.Key {
			require.Equal(t, uint32(1), fs.Writers[i])
			require.Equal(t, model.CompletenessClosedSet, fs.WritersCompl[i])
		}
		work[n] = w
	}
	require.LessOrEqual(t, float64(work[1000]), 12*float64(work[100]), "work grows linearly: %v", work)
}

// Accessor groups are the strongly connected components of the path import graph, importers first: a package and
// a package its test variant imports, which imports it, are one group.
func TestAccessorGroupsCycle(t *testing.T) {
	t.Parallel()
	p := syntheticUnit("p", "q")
	q := syntheticUnit("q", "p")
	r := syntheticUnit("r", "q")
	groups, deps := accessorGroups([]store.Unit{p, q, r})
	require.Equal(t, [][]int{{2}, {0, 1}}, groups)
	require.Equal(t, [][]int{nil, {0}}, deps)
}
