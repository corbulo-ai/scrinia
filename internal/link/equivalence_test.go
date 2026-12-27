package link

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// genScan builds the scan of unit i of the generated program (equivalenceProgram).
type genScan struct {
	sc *model.LinkScan
	in *model.Interner
}

func newGenScan(path string) *genScan {
	sc := &model.LinkScan{}
	g := &genScan{sc: sc, in: model.NewInterner(&sc.Strings)}
	sc.Head = model.ScanHead{Path: g.in.Intern(path)}
	return g
}

func (g *genScan) export(pkg, recv, name string) {
	ex := &g.sc.Exports
	ex.Recv, ex.Name, ex.Ord = append(ex.Recv, g.in.Intern(recv)), append(ex.Name, g.in.Intern(name)), append(ex.Ord, 0)
	ex.Key, ex.Kind, ex.Sub = append(ex.Key, model.StableKey{Package: pkg, Receiver: recv, Name: name}.Hash()), append(ex.Kind, model.DeclCallable), append(ex.Sub, 0)
	ex.Params, ex.Results, ex.Flags = append(ex.Params, 0), append(ex.Results, 0), append(ex.Flags, model.ExportExported)
}

// genMethod is one method-set row: match key, signature, declaration (package, receiver, name).
type genMethod struct {
	match           string
	sig             model.KeyHash
	pkg, recv, name string
}

func (g *genScan) named(pkg, name string, flags model.SurfaceFlags, value, ptr []genMethod) {
	ms := &g.sc.Methods
	add := func(rows []genMethod) (uint32, uint32) {
		first := uint32(len(ms.Match))
		for _, m := range rows {
			ms.Match, ms.Sig = append(ms.Match, g.in.Intern(m.match)), append(ms.Sig, m.sig)
			ms.Shape, ms.Tree = append(ms.Shape, 0), append(ms.Tree, model.NoStr)
			ms.DeclPkg, ms.DeclRecv, ms.DeclName = append(ms.DeclPkg, g.in.Intern(m.pkg)), append(ms.DeclRecv, g.in.Intern(m.recv)), append(ms.DeclName, g.in.Intern(m.name))
		}
		return first, uint32(len(ms.Match)) - first
	}
	vf, vc := add(value)
	pf, pc := add(ptr)
	ms.Pkg, ms.Name, ms.Flags = append(ms.Pkg, g.in.Intern(pkg)), append(ms.Name, g.in.Intern(name)), append(ms.Flags, flags)
	ms.TypeKey = append(ms.TypeKey, digest([]byte(pkg+"."+name)))
	ms.Decl = append(ms.Decl, externalKey(pkg, "", name))
	ms.ValueFirst, ms.ValueCount, ms.PtrFirst, ms.PtrCount = append(ms.ValueFirst, vf), append(ms.ValueCount, vc), append(ms.PtrFirst, pf), append(ms.PtrCount, pc)
}

func (g *genScan) value(sig model.KeyHash, pkg, name string) {
	v := &g.sc.Values
	v.Sig, v.Pkg, v.Recv, v.Name, v.Ord = append(v.Sig, sig), append(v.Pkg, g.in.Intern(pkg)), append(v.Recv, g.in.Intern("")), append(v.Name, g.in.Intern(name)), append(v.Ord, 0)
	v.Method = append(v.Method, 0)
}

func (g *genScan) touch(paths ...string) {
	for _, p := range paths {
		for _, x := range g.sc.Refs.Touches {
			if g.sc.Strings.At(x) == p {
				return
			}
		}
		g.sc.Refs.Touches = append(g.sc.Refs.Touches, g.in.Intern(p))
	}
}

// equivalenceProgram is a generated program of n units: unit i declares a sealed interface I (M, and its own
// unexported u), an open interface E (M), a type T implementing both through a pointer and V implementing E; every
// third unit a type W promoting the previous unit's T methods (so implementing that unit's I); every tenth unit
// mentions a library type io.X implementing E and the library interface io.R; every unit takes its F as a value, and
// every fifth also the previous unit's.
func equivalenceProgram(n int) ([]store.Unit, []*model.LinkScan) {
	sigA, sigB := digest([]byte("func() int")), digest([]byte("func() string"))
	var units []store.Unit
	var scans []*model.LinkScan
	for i := 0; i < n; i++ {
		pkg := fmt.Sprintf("ex/p%03d", i)
		g := newGenScan(pkg)
		g.touch(pkg)
		for _, e := range [][2]string{{"I", "M"}, {"I", "u"}, {"E", "M"}, {"T", "M"}, {"T", "u"}, {"V", "M"}, {"", "F"}} {
			g.export(pkg, e[0], e[1])
		}
		u := pkg + ".u"
		g.named(pkg, "I", model.SurfaceInterface|model.SurfaceSealed, []genMethod{{"M", sigA, pkg, "I", "M"}, {u, sigB, pkg, "I", "u"}}, nil)
		g.named(pkg, "E", model.SurfaceInterface, []genMethod{{"M", sigA, pkg, "E", "M"}}, nil)
		g.named(pkg, "T", 0, []genMethod{{"M", sigA, pkg, "T", "M"}}, []genMethod{{"M", sigA, pkg, "T", "M"}, {u, sigB, pkg, "T", "u"}})
		g.named(pkg, "V", 0, []genMethod{{"M", sigA, pkg, "V", "M"}}, nil)
		g.value(digest([]byte(fmt.Sprint("sig", i%7))), pkg, "F")
		if i > 0 && i%3 == 0 {
			prev := fmt.Sprintf("ex/p%03d", i-1)
			g.named(pkg, "W", 0, []genMethod{{"M", sigA, prev, "T", "M"}, {prev + ".u", sigB, prev, "T", "u"}}, nil)
			g.touch(prev)
		}
		if i > 0 && i%5 == 0 {
			prev := fmt.Sprintf("ex/p%03d", i-1)
			g.value(digest([]byte(fmt.Sprint("sig", (i-1)%7))), prev, "F")
			g.touch(prev)
		}
		if i%10 == 0 {
			g.named("io", "X", model.SurfaceForeign, []genMethod{{"M", sigA, "io", "X", "M"}}, nil)
			g.named("io", "R", model.SurfaceInterface|model.SurfaceForeign, []genMethod{{"M", sigA, "io", "R", "M"}}, nil)
			g.touch("io")
		}
		ts := g.sc.Refs.Touches
		sort.Slice(ts, func(a, b int) bool { return g.sc.Strings.At(ts[a]) < g.sc.Strings.At(ts[b]) })
		units, scans = append(units, syntheticUnit(pkg)), append(scans, g.sc)
	}
	return units, scans
}

// equivalenceAnswers are the generated program's true answers (equivalenceProgram's construction read off, not a
// second join): per node its candidates, in the order the nodes units store them, and its completeness.
type equivalenceAnswers struct {
	n    int
	sigA model.KeyHash
}

func (a equivalenceAnswers) pkg(j int) string { return fmt.Sprintf("ex/p%03d", j) }
func (a equivalenceAnswers) unit(j int) unitID {
	return unitID{path: a.pkg(j), config: "c", variant: "v", dir: a.pkg(j), kind: model.LinkUnitRepo}
}
func (a equivalenceAnswers) decl(j int, recv, name string) model.KeyHash {
	return model.StableKey{Package: a.pkg(j), Receiver: recv, Name: name}.Hash()
}

// impl is the type key the generated scans give type typ of package pkg.
func impl(pkg, typ string) model.KeyHash { return digest([]byte(pkg + "." + typ)) }

// candText is a candidate as the test compares it: a repository candidate's names are its unit's, not stored; the
// implementer's type key is.
func candText(id unitID, key model.KeyHash, ptr uint8, recv, name string, im model.KeyHash) string {
	if id.kind == model.LinkUnitRepo {
		recv, name = "", ""
	}
	return fmt.Sprintf("%v %x %d %s %s %x", id, key, ptr, recv, name, im[:4])
}

// sealed are the candidates of unit i's sealed I's method name (M or u): its only declaration is T's, a candidate
// for T (which implements I through its pointer: u is in T's pointer set only) and, when the next unit has a W, for
// W, which promotes T's methods by value: one candidate per implementer, in implementer order.
func (a equivalenceAnswers) sealed(i int, name string) []string {
	out := []string{candText(a.unit(i), a.decl(i, "T", name), 1, "", "", impl(a.pkg(i), "T"))}
	if i+1 < a.n && (i+1)%3 == 0 {
		out = append(out, candText(a.unit(i), a.decl(i, "T", name), 0, "", "", impl(a.pkg(i+1), "W")))
	}
	return out
}

// open are the candidates of an open interface with M: every unit's T.M and V.M by value and, in a unit with a W,
// the previous unit's T.M for W, in unit then type order, then the library type io.X's M.
func (a equivalenceAnswers) open() []string {
	var out []string
	for j := 0; j < a.n; j++ {
		out = append(out, candText(a.unit(j), a.decl(j, "T", "M"), 0, "", "", impl(a.pkg(j), "T")),
			candText(a.unit(j), a.decl(j, "V", "M"), 0, "", "", impl(a.pkg(j), "V")))
		if j > 0 && j%3 == 0 {
			out = append(out, candText(a.unit(j-1), a.decl(j-1, "T", "M"), 0, "", "", impl(a.pkg(j), "W")))
		}
	}
	lib := unitID{path: "io", kind: model.LinkUnitLibrary}
	return append(out, candText(lib, externalKey("io", "X", "M"), 0, "X", "M", impl("io", "X")))
}

// structural are the candidates of the structural node (M, sigA): every repository method with that key, per
// implementer, by declaration in canonical (unit, key) order (a W's, the previous unit's T.M, after T's).
func (a equivalenceAnswers) structural() []string {
	var out []string
	for j := 0; j < a.n; j++ {
		type c struct {
			key model.KeyHash
			im  []model.KeyHash
		}
		tm := c{a.decl(j, "T", "M"), []model.KeyHash{impl(a.pkg(j), "T")}}
		if j+1 < a.n && (j+1)%3 == 0 {
			tm.im = append(tm.im, impl(a.pkg(j+1), "W"))
		}
		cs := []c{tm, {a.decl(j, "V", "M"), []model.KeyHash{impl(a.pkg(j), "V")}}}
		sort.Slice(cs, func(x, y int) bool { return bytes.Compare(cs[x].key[:], cs[y].key[:]) < 0 })
		for _, x := range cs {
			for _, im := range x.im {
				out = append(out, candText(a.unit(j), x.key, 0, "", "", im))
			}
		}
	}
	return out
}

// signature are signature k's candidates: every unit j with j%7 == k takes its F as a value (and every fifth unit
// the previous unit's F, of that unit's signature), in canonical unit order.
func (a equivalenceAnswers) signature(k int) []string {
	var out []string
	for j := 0; j < a.n; j++ {
		if j%7 == k {
			out = append(out, fmt.Sprintf("%v %x", a.unit(j), a.decl(j, "", "F")))
		}
	}
	return out
}

// TestPortionMergeEquivalence: on a generated 200-unit program, the nodes built from the merged method and value
// postings (each link unit writing its portions from the record of the units it touches; merged into many key-range
// parts) have exactly the program's candidates, in order, and completeness (equivalenceAnswers): every interface
// method's node, the library interface's, a structural node's and every signature's.
func TestPortionMergeEquivalence(t *testing.T) {
	t.Parallel()
	const n = 200
	units, scans := equivalenceProgram(n)
	want := equivalenceAnswers{n: n, sigA: digest([]byte("func() int"))}
	newCands := func(b builtNode) []string {
		var out []string
		for _, c := range b.cands {
			out = append(out, candText(c.id, c.key, c.ptr, c.recv, c.name, c.impl))
		}
		return out
	}
	// The per-unit portions, from each unit's own record.
	byPath := map[string][]int{}
	for i := range units {
		p, _, _, _ := units[i].Identity()
		byPath[p] = append(byPath[p], i)
	}
	rd := testReader(t)
	results := make([]run.Result, len(scans))
	for i, sc := range scans {
		results[i] = storedScan(t, rd, units[i].Name, sc)
	}
	views := make([]*portionView, len(units))
	for i := range units {
		v, err := touchedOf(context.Background(), rd, units, results, byPath, i, true, nil)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, v.close()) })
		rec, err := newRecord(v.units, v.scans, make([]bool, len(v.units)))
		require.NoError(t, err)
		l := &linker{lk: unitLookup(rec, v.paths), self: uint32(v.self)}
		values, _ := l.valuePostings(scans[i])
		views[i] = &portionView{methods: l.methodPostings(scans[i]), values: values}
		require.NoError(t, l.lk.touchErr(units[i].Name))
	}
	// Merged into parts at a bound small enough for many ranges.
	parts := [structCount][]*portionView{}
	ranges := [structCount][]store.KeyRange{}
	for _, s := range []structure{structMethods, structValues} {
		keys := make([][]model.KeyHash, len(views))
		for i, v := range views {
			keys[i] = portionKeys(v, s)
		}
		rs, _ := store.Partition(keys, rowBytes[s], 64*rowBytes[s], nil)
		require.Greater(t, len(rs), 4)
		ranges[s] = rs
		for _, r := range rs {
			if s == structMethods {
				parts[s] = append(parts[s], &portionView{methods: mergeMethods(views, keys, r)})
			} else {
				parts[s] = append(parts[s], &portionView{values: mergeValues(views, keys, r)})
			}
		}
	}
	m := &Merged{Ranges: ranges}
	methodRun := func(k model.KeyHash) postingRun {
		i := m.part(structMethods, k)
		if i < 0 {
			return postingRun{}
		}
		p := parts[structMethods][i].methods
		lo, hi := store.KeyRange{Prefix: k, Depth: 128}.Rows(p.Key)
		return postingRun{p: p, lo: lo, hi: hi}
	}
	var work int64
	nodes := 0
	for i := range units {
		for _, d := range scanIfaces(scans[i], false) {
			runs := make([]postingRun, len(d.methods))
			for k, me := range d.methods {
				runs[k] = methodRun(postingKey(me.match, me.sig))
			}
			compl, reason := model.CompletenessOpen, model.ReasonOutsideCode
			if d.sealed {
				compl, reason = model.CompletenessClosedSet, model.ReasonInvalid
			}
			bs, err := ifaceNodes(d.pkg, d.typ, nil, d.methods, runs, compl, reason, make([]bool, len(d.methods)), make([]bool, len(d.methods)), &work)
			require.NoError(t, err)
			for _, b := range bs {
				switch d.typ {
				case "I":
					require.Equal(t, want.sealed(i, b.ref.name), newCands(b), "%s.I.%s", d.pkg, b.ref.match)
					require.True(t, d.sealed, "%s.I is sealed", d.pkg)
				case "E":
					require.Equal(t, want.open(), newCands(b), "%s.E.M", d.pkg)
					require.False(t, d.sealed, "%s.E is open", d.pkg)
				default:
					t.Fatalf("%s.%s: the program declares no such interface", d.pkg, d.typ)
				}
				nodes++
			}
		}
	}
	require.Equal(t, 3*n, nodes, "I.M, I.u and E.M of every unit")
	lib, err := ifaceNodes("io", "R", nil, []ifaceMethod{{name: "M", match: "M", sig: want.sigA}}, []postingRun{methodRun(postingKey("M", want.sigA))},
		model.CompletenessOpen, model.ReasonOutsideCode, []bool{true}, []bool{false}, &work)
	require.NoError(t, err)
	require.Equal(t, want.open(), newCands(lib[0]))
	require.Len(t, lib[0].cands, n*2+(n-1)/3+1, "every T and V, every W (its promoted T.M), and io.X")
	st := structuralNode(nodeRef{kind: model.DispatchStructural, match: "M", sig: want.sigA}, methodRun(postingKey("M", want.sigA)), &work)
	require.Equal(t, want.structural(), newCands(st))
	for k := 0; k < 7; k++ {
		sig := digest([]byte(fmt.Sprint("sig", k)))
		var got []string
		if i := m.part(structValues, sig); i >= 0 {
			p := parts[structValues][i].values
			lo, hi := store.KeyRange{Prefix: sig, Depth: 128}.Rows(p.Sig)
			for x := lo; x < hi; x++ {
				got = append(got, fmt.Sprintf("%v %x", unitAt(&p.Units, &p.Strings, p.Unit[x]), p.Key[x]))
			}
		}
		require.Equal(t, want.signature(k), got, "signature %d", k)
		require.NotEmpty(t, got)
	}
}
