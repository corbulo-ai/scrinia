package link

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestNominalLinearise: C3 over HierarchyBase rows in their order (the language's precedence, most specific first),
// as solc and Python compute it, with the cases that leave the answer open.
func TestNominalLinearise(t *testing.T) {
	k := func(s string) model.KeyHash { return digest([]byte(s)) }
	base := func(b string, order uint32, why model.Reason) hierPosting {
		return hierPosting{kind: model.HierarchyBase, sub: k(b), order: order, reason: why}
	}
	name := map[model.KeyHash]string{}
	for _, s := range []string{"O", "A", "B", "C", "D", "E", "X", "Y", "Z", "Lib"} {
		name[k(s)] = s
	}
	tests := []struct {
		name string
		rows map[string][]hierPosting
		of   string
		want []string
		why  model.Reason
	}{
		{name: "a diamond: D over B and C, B the most specific", of: "D",
			rows: map[string][]hierPosting{"D": {base("B", 0, 0), base("C", 1, 0)}, "B": {base("A", 0, 0)}, "C": {base("A", 0, 0)}, "A": nil},
			want: []string{"D", "B", "C", "A"}},
		{name: "rows read in any order keep their positions", of: "D",
			rows: map[string][]hierPosting{"D": {base("C", 1, 0), base("B", 0, 0)}, "B": {base("A", 0, 0)}, "C": {base("A", 0, 0)}, "A": nil},
			want: []string{"D", "B", "C", "A"}},
		{name: "Z(A, B, C), A(D, E), B(D), C(E), D(O), E(O)", of: "Z",
			rows: map[string][]hierPosting{
				"Z": {base("A", 0, 0), base("B", 1, 0), base("C", 2, 0)},
				"A": {base("D", 0, 0), base("E", 1, 0)}, "B": {base("D", 0, 0)}, "C": {base("E", 0, 0)},
				"D": {base("O", 0, 0)}, "E": {base("O", 0, 0)}, "O": nil},
			want: []string{"Z", "A", "B", "D", "C", "E", "O"}},
		{name: "bases in contradicting orders: no merge", of: "Z",
			rows: map[string][]hierPosting{"Z": {base("X", 0, 0), base("Y", 1, 0)}, "X": {base("A", 0, 0), base("B", 1, 0)},
				"Y": {base("B", 0, 0), base("A", 1, 0)}, "A": nil, "B": nil},
			want: []string{"Z"}, why: model.ReasonTypeCheckError}, // the language refuses Z: it stands alone
		{name: "a cycle of bases", of: "A",
			rows: map[string][]hierPosting{"A": {base("B", 0, 0)}, "B": {base("A", 0, 0)}},
			want: []string{"A"}, why: model.ReasonTypeCheckError},
		{name: "a base outside the repository stands alone and opens", of: "A",
			rows: map[string][]hierPosting{"A": {base("Lib", 0, model.ReasonOutsideCode)}},
			want: []string{"A", "Lib"}, why: model.ReasonOutsideCode},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var work int64
			r := &nominalReader{work: &work, rows: map[model.KeyHash][]hierPosting{}, lins: map[model.KeyHash][]model.KeyHash{},
				linWhy: map[model.KeyHash]model.Reason{}}
			for x, rs := range tt.rows {
				r.rows[k(x)] = rs
			}
			var got []string
			for _, x := range r.linearise(k(tt.of)) {
				got = append(got, name[x])
			}
			require.Equal(t, tt.want, got)
			require.Equal(t, tt.why, r.why)
		})
	}
}

// TestNominalOpenHidden: a unit whose code the index does not see (a HierarchyHidden row) opens a nominal type's
// answer only when it is of the language of a unit whose rows name the type; when no row names the type, or a unit's
// language is not known, every hidden unit opens it.
func TestNominalOpenHidden(t *testing.T) {
	const own, other model.LanguageID = 1, 2
	ou := unitID{path: "own/program", kind: model.LinkUnitRepo}
	xu := unitID{path: "other/program", kind: model.LinkUnitRepo}
	unlisted := unitID{path: "unlisted", kind: model.LinkUnitRepo}
	cls := digest([]byte("Shape"))
	hidden := func(id unitID, why model.Reason) hierPosting {
		return hierPosting{kind: model.HierarchyHidden, id: id, reason: why}
	}
	named := []hierPosting{{kind: model.HierarchyContract, id: ou, sub: cls}, {kind: model.HierarchySub, id: ou, sub: digest([]byte("Square"))}}
	langs := map[unitID]model.LanguageID{ou: own, xu: other}
	tests := []struct {
		name   string
		hidden []hierPosting
		named  []hierPosting
		langs  map[unitID]model.LanguageID
		why    model.Reason
	}{
		{name: "another language's gap leaves it closed", hidden: []hierPosting{hidden(xu, model.ReasonParseRecovery)}, named: named, langs: langs},
		{name: "its own language's gap opens it", hidden: []hierPosting{hidden(xu, model.ReasonParseRecovery), hidden(ou, model.ReasonNotBuilt)},
			named: named, langs: langs, why: model.ReasonNotBuilt},
		{name: "a gap of a unit of no known language opens it", hidden: []hierPosting{hidden(unlisted, model.ReasonParseRecovery)}, named: named,
			langs: langs, why: model.ReasonParseRecovery},
		{name: "a type no row names: every gap opens it", hidden: []hierPosting{hidden(xu, model.ReasonParseRecovery)}, langs: langs,
			why: model.ReasonParseRecovery},
		{name: "a type named by a unit of no known language: every gap opens it", hidden: []hierPosting{hidden(xu, model.ReasonParseRecovery)},
			named: []hierPosting{{kind: model.HierarchyContract, id: unlisted, sub: cls}}, langs: langs, why: model.ReasonParseRecovery},
		{name: "no language known: every gap opens it", hidden: []hierPosting{hidden(xu, model.ReasonParseRecovery)}, named: named,
			why: model.ReasonParseRecovery},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var work int64
			r := &nominalReader{work: &work, rows: map[model.KeyHash][]hierPosting{{}: tt.hidden, cls: tt.named},
				lins: map[model.KeyHash][]model.KeyHash{}, linWhy: map[model.KeyHash]model.Reason{}, langs: tt.langs}
			r.openHidden(cls)
			require.Equal(t, model.ReasonInvalid, r.why, "a hidden unit's reason ranks after the type's own")
			require.Equal(t, tt.why, r.reason())
		})
	}
}
