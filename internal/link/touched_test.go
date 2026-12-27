package link

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// testReader is a blob reader over a fresh store directory, closed with the test.
func testReader(t *testing.T) store.Reader {
	t.Helper()
	dir := store.Dir{Root: t.TempDir()}
	pins, err := dir.OpenPins("x")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pins.Close()) })
	dir.Pins = pins
	return store.Reader{Source: dir, Project: "x"}
}

// storedScan stores sc as a scan unit's blob and returns the unit's settled result (its head).
func storedScan(t *testing.T, rd store.Reader, name string, sc *model.LinkScan) run.Result {
	t.Helper()
	b := store.NewBuilder(store.KindPortion, store.NewStamps(0))
	require.NoError(t, b.Add(store.SecLinkScan, 0, 0, sc))
	data, err := b.Bytes()
	require.NoError(t, err)
	a, _, err := putBlob(context.Background(), rd, data)
	require.NoError(t, err)
	h := &store.ScanOutput{Scan: a, Exports: sc.Head.Exports, Methods: sc.Head.Methods, Callables: callablesDigest(sc),
		CallableCount: uint32(len(sc.Callables.Key))}
	out := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	require.NoError(t, out.Add(store.SecScanOutput, 0, 0, h))
	bs, err := out.Bytes()
	require.NoError(t, err)
	return run.Result{ID: run.UnitID{Name: "scan " + name}, State: run.StateDone, Output: bs}
}

// scanResult is a settled scan of the unit at path: n exported functions, touching the given paths (its own first).
func scanResult(t *testing.T, rd store.Reader, path string, n int, touches ...string) run.Result {
	t.Helper()
	sc := &model.LinkScan{}
	in := model.NewInterner(&sc.Strings)
	sc.Head = model.ScanHead{Path: in.Intern(path), Exports: digest([]byte(path), []byte(fmt.Sprint(n)))}
	ex := &sc.Exports
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("F%d", i)
		ex.Recv, ex.Name, ex.Ord = append(ex.Recv, in.Intern("")), append(ex.Name, in.Intern(name)), append(ex.Ord, 0)
		ex.Key, ex.Kind, ex.Sub = append(ex.Key, model.StableKey{Package: path, Name: name}.Hash()), append(ex.Kind, model.DeclCallable), append(ex.Sub, 0)
		ex.Params, ex.Results, ex.Flags = append(ex.Params, 0), append(ex.Results, 0), append(ex.Flags, model.ExportExported)
	}
	for _, p := range append([]string{path}, touches...) {
		sc.Refs.Touches = append(sc.Refs.Touches, in.Intern(p))
	}
	return storedScan(t, rd, path, sc)
}

// A link unit reads the portions of the units it touches only: adding 1,000 units
// it does not touch leaves the record it resolves with (its rows: the work of building and searching it) and its key
// unchanged.
func TestLinkWorkIndependentOfUnrelatedUnits(t *testing.T) {
	t.Parallel()
	rd := testReader(t)
	build := func(others int) (*touched, *store.RepoRecord) {
		units := []store.Unit{syntheticUnit("a"), syntheticUnit("b")}
		scans := []run.Result{scanResult(t, rd, "a", 10, "b", "fmt"), scanResult(t, rd, "b", 20)}
		for i := 0; i < others; i++ {
			p := fmt.Sprintf("z%04d", i)
			units, scans = append(units, syntheticUnit(p, "a")), append(scans, scanResult(t, rd, p, 100, "a"))
		}
		byPath := map[string][]int{}
		for i := range units {
			p, _, _, _ := units[i].Identity()
			byPath[p] = append(byPath[p], i)
		}
		v, err := touchedOf(context.Background(), rd, units, scans, byPath, 0, true, nil)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, v.close()) })
		rec, err := newRecord(v.units, v.scans, make([]bool, len(v.units)))
		require.NoError(t, err)
		return v, rec
	}
	v0, r0 := build(0)
	v1, r1 := build(1000)
	require.Len(t, v1.units, 2, "a touches a and b")
	require.Len(t, r1.Exports.Key, 30)
	require.Equal(t, len(r0.Exports.Key), len(r1.Exports.Key))
	require.Equal(t, len(r0.Units.Path), len(r1.Units.Path))
	require.Equal(t, v0.key(), v1.key())
	lk := unitLookup(r1, v1.paths)
	require.Len(t, lk.resolve(nil, sym{kind: model.SymFunction, pkg: "b", name: "F3"}), 1)
	require.NoError(t, lk.touchErr("a"))
}

// Two units of different directories exporting one stable key are refused: the record that would resolve a
// reference to either as one declaration is not built (SharedKeyError names the unit and both directories).
func TestRecordRefusesOneKeyFromTwoDirectories(t *testing.T) {
	t.Parallel()
	rd := testReader(t)
	scanOf := func(r run.Result) *model.LinkScan {
		sc, release, err := openScan(context.Background(), rd, r.Output)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, release()) })
		return sc
	}
	a, b := syntheticUnit("p"), store.Unit{Name: "p in q"}
	in := model.NewInterner(&b.Rec.Strings)
	b.Rec.Head = store.UnitHead{ImportPath: in.Intern("p"), Config: in.Intern("c"), Variant: in.Intern("v"), Dir: in.Intern("q")}
	_, err := newRecord([]store.Unit{a, b}, []*model.LinkScan{scanOf(scanResult(t, rd, "p", 2)), scanOf(scanResult(t, rd, "p", 2))}, []bool{false, false})
	var se *SharedKeyError
	require.ErrorAs(t, err, &se)
	require.Equal(t, SharedKeyError{Unit: "p in q", Name: "F0", Dirs: [2]string{"p", "q"}}, *se)

	_, err = newRecord([]store.Unit{a, a}, []*model.LinkScan{scanOf(scanResult(t, rd, "p", 2)), scanOf(scanResult(t, rd, "p", 2))}, []bool{false, false})
	require.NoError(t, err, "one directory's units may hold one key")
}
