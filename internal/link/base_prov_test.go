package link

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// baseProvLinker is a linker over one repository unit "p" declaring nominal types A, B and C, and the file
// fragment of A's declarations: A extends B, implements C, and an implementation (a base row naming A by Recv) of
// C — each base row stated with provenance stated.
func baseProvLinker(t *testing.T, stated model.Provenance) (*linker, *model.FileFragment, map[string]model.KeyHash) {
	t.Helper()
	keys := map[string]model.KeyHash{"A": digest([]byte("A")), "B": digest([]byte("B")), "C": digest([]byte("C")),
		"impl": digest([]byte("impl"))}
	rec := &store.RepoRecord{}
	in := model.NewInterner(&rec.Strings)
	rec.Units = model.LinkUnits{Path: []model.StrIx{in.Intern("p")}, Config: []model.StrIx{in.Intern("")},
		Variant: []model.StrIx{in.Intern("")}, Dir: []model.StrIx{in.Intern("")}, Kind: []model.LinkUnitKind{model.LinkUnitRepo}}
	for _, n := range []string{"A", "B", "C"} { // sorted by (path, recv, name)
		x := &rec.Exports
		x.Path, x.Recv, x.Name, x.Ord = append(x.Path, in.Intern("p")), append(x.Recv, in.Intern("")), append(x.Name, in.Intern(n)), append(x.Ord, 0)
		x.Unit, x.Key, x.Kind, x.Sub = append(x.Unit, 0), append(x.Key, keys[n]), append(x.Kind, model.DeclTypeDecl), append(x.Sub, uint8(model.TypeDeclClass))
		x.Params, x.Results, x.Flags = append(x.Params, 0), append(x.Results, 0), append(x.Flags, model.ExportNominal)
	}
	fb := model.NewFileBuilder(model.FileHeader{Path: model.NoStr, Package: model.NoStr, Cond: model.NoCond, Access: model.DeclaredAccessStated}, nil)
	exact := model.Prov(model.BasisSyntax, model.CompletenessExact)
	named := func(n string) model.TypeIx {
		s := fb.AddSym(model.SymType, fb.String("p"), fb.String(n), model.NoStr, 0, model.NoStr, model.NoStr, model.NoStr, 0)
		return fb.AddType(model.TypeSpec{Kind: model.TypeNamed, Sym: s, Elem: model.NoType, Key: model.NoType})
	}
	a := fb.AddDecl(model.DeclSpec{Kind: model.DeclTypeDecl, Sub: uint8(model.TypeDeclClass), Parent: model.NoDecl, Name: fb.String("A"),
		Recv: model.NoStr, Key: keys["A"], Type: model.NoType, Cond: model.NoCond, Flags: model.DeclNominal, Value: model.NoLit, Target: model.NoSym, Prov: exact})
	base := func(sub model.BaseKind, parent model.DeclIx, recv model.StrIx, key model.KeyHash, to string) {
		fb.AddDecl(model.DeclSpec{Kind: model.DeclBase, Sub: uint8(sub), Parent: parent, Name: model.NoStr, Recv: recv, Key: key, Type: named(to),
			Cond: model.NoCond, Value: model.NoLit, Target: model.NoSym, Prov: stated})
	}
	base(model.BaseExtends, a, model.NoStr, digest([]byte("A^B")), "B")
	base(model.BaseImplements, a, model.NoStr, digest([]byte("A^C")), "C")
	base(model.BaseImplements, model.NoDecl, fb.String("A"), keys["impl"], "C")
	l := &linker{lk: newLookup(rec), self: 0, out: &model.LinkOutputTables{}, rows: map[unitID]uint32{}, names: map[[2]any]declName{},
		counts: run.Counts{}, tiers: map[[2]any]uint8{}, lookups: map[model.KeyHash]model.KeyHash{}, bases: map[string]classBase{},
		virtual: map[model.KeyHash]virtualNode{}, nominal: map[model.KeyHash]nominalNode{}}
	l.in = model.NewInterner(&l.out.Strings)
	l.unitRow(l.lk.unitID(0)) // row 0 is the unit itself
	return l, fb.Fragment(), keys
}

// TestBaseProvenanceIsTheWeakerOfStatedAndResolved: a base the language states as a name guess (NameHeuristic,
// Open, OutsideCode) is stored so — the type relation rows Open NameHeuristic OutsideCode, the hierarchy rows it feeds
// carrying the reason — never Exact from its resolved target; a base stated Exact keeps the resolution's provenance
// (Resolved, Exact), as every Go and TypeScript base does.
func TestBaseProvenanceIsTheWeakerOfStatedAndResolved(t *testing.T) {
	for _, tt := range []struct {
		name   string
		stated model.Provenance
		want   model.Provenance
		reason model.Reason
	}{
		{"a name guess", model.ProvOpen(model.BasisNameHeuristic, model.ReasonOutsideCode), model.ProvOpen(model.BasisNameHeuristic, model.ReasonInvalid), model.ReasonOutsideCode},
		{"stated exact", model.Prov(model.BasisSyntax, model.CompletenessExact), model.Prov(model.BasisResolved, model.CompletenessExact), model.ReasonInvalid},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l, fr, keys := baseProvLinker(t, tt.stated)
			l.fileTypeRelations(fr)
			l.nominalRelations(fr)
			rels := map[model.EdgeKind]int{}
			for _, e := range l.edges {
				if e.kind != model.EdgeTInherits && e.kind != model.EdgeTImplements {
					continue
				}
				rels[e.kind]++
				require.Equal(t, tt.want.Basis, e.prov.Basis, "%v", e.kind)
				require.Equal(t, tt.want.Compl, e.prov.Compl, "%v", e.kind)
				require.Equal(t, tt.reason, e.reason, "%v", e.kind)
			}
			require.Equal(t, map[model.EdgeKind]int{model.EdgeTInherits: 1, model.EdgeTImplements: 1}, rels)
			hier := map[model.HierarchyKind]model.Reason{}
			for _, r := range l.hier {
				switch r.kind {
				case model.HierarchySub:
					require.Equal(t, keys["B"], r.key)
				case model.HierarchyBase:
					require.Equal(t, keys["A"], r.key)
				case model.HierarchyImpl:
					require.Equal(t, keys["C"], r.key)
					require.Equal(t, keys["impl"], r.sub)
				case model.HierarchyInvalid, model.HierarchyContract, model.HierarchyMethod, model.HierarchyOverride, model.HierarchyComputed,
					model.HierarchyMember, model.HierarchySlot, model.HierarchyHidden:
					continue
				}
				hier[r.kind] = r.reason
			}
			want := map[model.HierarchyKind]model.Reason{model.HierarchySub: tt.reason, model.HierarchyBase: tt.reason, model.HierarchyImpl: tt.reason}
			require.Equal(t, want, hier)
		})
	}
}

// TestNominalNodeOpenOnAnUnestablishedRelation: a subtype or an implementation row with a reason (its base row stated
// Open) opens the node built over it, with that reason; the same rows without one leave it closed.
func TestNominalNodeOpenOnAnUnestablishedRelation(t *testing.T) {
	k := func(s string) model.KeyHash { return digest([]byte(s)) }
	member := func(of string) hierPosting {
		return hierPosting{kind: model.HierarchyMember, sub: memberMatch("m", model.KeyHash{}), owner: k(of)}
	}
	for _, tt := range []struct {
		name string
		rows map[model.KeyHash][]hierPosting
	}{
		{"a subtype not established", map[model.KeyHash][]hierPosting{
			k("I"): {{kind: model.HierarchySub, sub: k("X"), reason: model.ReasonOutsideCode}}}},
		{"an implementation not established", map[model.KeyHash][]hierPosting{
			k("I"): {{kind: model.HierarchyImpl, sub: k("impl"), reason: model.ReasonOutsideCode}}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var work int64
			r := &nominalReader{work: &work, rows: tt.rows, lins: map[model.KeyHash][]model.KeyHash{}, linWhy: map[model.KeyHash]model.Reason{}}
			for _, sub := range r.rows[k("I")] {
				r.rows[sub.sub] = nil
			}
			r.rows[k("I.m")] = []hierPosting{member("I")}
			r.rows[model.KeyHash{}] = nil
			r.rows[slotKey(k("I"), memberMatch("m", model.KeyHash{}))] = []hierPosting{{kind: model.HierarchySlot, sub: k("I.m")}}
			r.rows[slotKey(k("X"), memberMatch("m", model.KeyHash{}))] = nil
			r.rows[slotKey(k("impl"), memberMatch("m", model.KeyHash{}))] = nil
			b, err := buildNominal(r, nodeRef{name: "m"}, false, k("I"), k("I.m"))
			require.NoError(t, err)
			require.Equal(t, model.CompletenessOpen, b.ref.compl)
			require.Equal(t, model.ReasonOutsideCode, b.ref.reason)
		})
	}
}

// TestNominalNodeStatedSlotThroughRepositoryClass: a node over repository class C whose target no member row
// declares (a library method a catalogued callback names) finds C's member by the slot the language states
// ("run()", link nominalCallback, its target statedTarget) and is closed; a node whose target is a member key with
// no row (nominalCall) is open with MissingType, as before.
func TestNominalNodeStatedSlotThroughRepositoryClass(t *testing.T) {
	k := func(s string) model.KeyHash { return digest([]byte(s)) }
	for _, tt := range []struct {
		match string
		want  []model.KeyHash
		compl model.Completeness
	}{
		{"run()", []model.KeyHash{k("C.run")}, model.CompletenessClosedSet},
		{"run", nil, model.CompletenessOpen},
	} {
		t.Run(tt.match, func(t *testing.T) {
			var work int64
			r := &nominalReader{work: &work, lins: map[model.KeyHash][]model.KeyHash{}, linWhy: map[model.KeyHash]model.Reason{},
				rows: map[model.KeyHash][]hierPosting{
					k("C"):                                {{kind: model.HierarchyContract, tkey: k("C")}},
					statedTarget("run()"):                 nil,
					k("C.m"):                              nil,
					model.KeyHash{}:                       nil,
					slotKey(k("C"), statedMatch("run()")): {{kind: model.HierarchySlot, sub: k("C.run"), owner: k("C")}},
				}}
			target := statedTarget(tt.match) // a callback's node (nominalCallback)
			if tt.match == "run" {
				target = k("C.m") // a call's node naming a member whose row is absent (nominalCall)
			}
			b, err := buildNominal(r, nodeRef{name: "run", match: tt.match}, false, k("C"), target)
			require.NoError(t, err)
			var got []model.KeyHash
			for _, c := range b.cands {
				got = append(got, c.key)
			}
			require.Equal(t, tt.want, got)
			require.Equal(t, tt.compl, b.ref.compl)
		})
	}
}
