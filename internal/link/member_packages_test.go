package link

import (
	"context"
	"fmt"
	"math/bits"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// methodSetType is one type row of a hand-built scan's method sets: its package and name, its value methods (name and
// declaring package) and its extends base (package, name; empty for none).
type methodSetType struct {
	pkg, name string
	methods   [][2]string
	base      [2]string
}

// methodSetScan is a settled scan of the unit at path whose method sets are types, as scanUnit writes them.
func methodSetScan(t *testing.T, rd store.Reader, path string, types []methodSetType) run.Result {
	t.Helper()
	sc := &model.LinkScan{}
	in := model.NewInterner(&sc.Strings)
	sc.Head = model.ScanHead{Path: in.Intern(path)}
	ms := &sc.Methods
	for _, ty := range types {
		ms.Pkg, ms.Name, ms.Flags = append(ms.Pkg, in.Intern(ty.pkg)), append(ms.Name, in.Intern(ty.name)), append(ms.Flags, model.SurfaceClass)
		ms.TypeKey, ms.Decl = append(ms.TypeKey, model.KeyHash{}), append(ms.Decl, model.KeyHash{})
		ms.ValueFirst, ms.ValueCount = append(ms.ValueFirst, uint32(len(ms.DeclName))), append(ms.ValueCount, uint32(len(ty.methods)))
		ms.PtrFirst, ms.PtrCount = append(ms.PtrFirst, uint32(len(ms.DeclName))+uint32(len(ty.methods))), append(ms.PtrCount, 0)
		bp, bn := model.NoStr, model.NoStr
		if ty.base[0] != "" {
			bp, bn = in.Intern(ty.base[0]), in.Intern(ty.base[1])
		}
		ms.BasePkg, ms.BaseName = append(ms.BasePkg, bp), append(ms.BaseName, bn)
		for _, m := range ty.methods {
			ms.Match, ms.Sig, ms.Shape, ms.Tree = append(ms.Match, in.Intern(m[0])), append(ms.Sig, model.KeyHash{}), append(ms.Shape, 0),
				append(ms.Tree, model.NoStr)
			ms.DeclPkg, ms.DeclRecv, ms.DeclName = append(ms.DeclPkg, in.Intern(m[1])), append(ms.DeclRecv, in.Intern(ty.name)),
				append(ms.DeclName, in.Intern(m[0]))
		}
	}
	ms.ByType = methodSetOrder(sc)
	return storedScan(t, rd, path, sc)
}

// memberFixture is package p's one unit, declaring n types T0..T(n-1) of two methods each (declared in p), the first
// k of them with a third method M declared in package q<i>, and T0 extending base.B of package base, whose unit
// declares B with method Inherited declared in package b.
func memberFixture(t *testing.T, rd store.Reader, n, k int) (scans []run.Result, byPath map[string][]int) {
	t.Helper()
	var types []methodSetType
	for i := 0; i < n; i++ {
		ty := methodSetType{pkg: "p", name: fmt.Sprintf("T%d", i), methods: [][2]string{{"A", "p"}, {"B", "p"}}}
		if i < k {
			ty.methods = append(ty.methods, [2]string{"M", fmt.Sprintf("q%d", i)})
		}
		if i == 0 {
			ty.base = [2]string{"base", "B"}
		}
		types = append(types, ty)
	}
	scans = []run.Result{
		methodSetScan(t, rd, "p", types),
		methodSetScan(t, rd, "base", []methodSetType{{pkg: "base", name: "B", methods: [][2]string{{"Inherited", "b"}}}}),
	}
	return scans, map[string][]int{"p": {0}, "base": {1}}
}

// A link unit resolving a member through a type's method set reads that type's rows, never every type of the
// package: the scan unit stores its types' method sets in (package, type) order once (ScanMethodSets.ByType), and
// memberPackages, run by every link unit touching the package three to five times (Key, Work, the parameter
// classes, the failed-node and failed-call marks), finds each wanted type by search. Its work for one member is the
// type's method rows and a search's probes, whatever the package's other types; for k members it grows with k.
func TestMemberPackagesReadOnlyTheWantedTypes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rd := testReader(t)
	read := func(n, k int, members map[string]map[[2]string]bool) memberRead {
		scans, byPath := memberFixture(t, rd, n, k)
		r, err := memberPackages(ctx, rd, scans, byPath, members)
		require.NoError(t, err)
		sort.Strings(r.pkgs)
		return r
	}

	// one member, the package's other types growing: the same packages, the same rows
	work := map[int]int{}
	for _, n := range []int{10, 100, 1000} {
		r := read(n, 1, map[string]map[[2]string]bool{"p": {{"T0", "M"}: true}})
		require.Equal(t, []string{"q0"}, r.pkgs, "the package declaring T0's M")
		// T0's three method rows, its type row and a search's probes of the n type rows
		require.LessOrEqual(t, r.rows, 3+1+bits.Len(uint(n)), "n=%d: rows read for one member of one type", n)
		work[n] = r.rows
	}
	t.Logf("rows read for one member, by the package's types: %v", work)
	require.LessOrEqual(t, float64(work[1000]), 2.2*float64(work[10]), "work for one member grows with the package's other types: %v", work)

	// a member T0 lacks is read on through its base, in the base's package
	require.Equal(t, []string{"b", "base"}, read(50, 1, map[string]map[[2]string]bool{"p": {{"T0", "Inherited"}: true}}).pkgs)

	// every member of a type (a conversion to an interface)
	require.Equal(t, []string{"p", "p", "q0"}, read(50, 1, map[string]map[[2]string]bool{"p": {{"T0", everyMember}: true}}).pkgs)

	// GROW in members: k wanted members of k types, k doubling, the package fixed: at most 2.2× per doubling
	var prev int
	for _, k := range []int{16, 32, 64} {
		want := map[[2]string]bool{}
		for i := 0; i < k; i++ {
			want[[2]string{fmt.Sprintf("T%d", i), "M"}] = true
		}
		r := read(256, k, map[string]map[[2]string]bool{"p": want})
		require.Len(t, r.pkgs, k)
		if prev > 0 {
			require.LessOrEqual(t, float64(r.rows), 2.2*float64(prev), "k=%d: rows %d after %d", k, r.rows, prev)
		}
		prev = r.rows
	}
}
