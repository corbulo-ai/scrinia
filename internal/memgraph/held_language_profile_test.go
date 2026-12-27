package memgraph

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// profileGraph is a held graph of six file nodes over a hand-written manifest: a file of language L1; two of
// language L5, which declares the dialects one and two — the first written in dialect one, the second in neither;
// a file of the data format F64; a file no language claims; a module file of L1, which no unit publishes.
func profileGraph(t *testing.T) *Graph {
	t.Helper()
	g := &store.Generation{}
	m := &g.Manifest
	mi := model.NewInterner(&m.Strings)
	m.Languages.ID = []model.LanguageID{1, 5, 64}
	m.Languages.Name = []model.StrIx{mi.Intern("L1"), mi.Intern("L5"), mi.Intern("F64")}
	m.Languages.Format = []uint8{0, 0, 1}
	m.Languages.Profile = store.ProfileRows{
		WholeNumbers: []model.WholeNumbers{model.WholeNumbersWraps, 0, 0},
		Aliasing:     []model.Aliasing{model.AliasingFree, model.AliasingFree, 0},
	}
	m.Dialects.Lang = []model.LanguageID{5, 5}
	m.Dialects.Name = []model.StrIx{mi.Intern("one"), mi.Intern("two")}
	m.Dialects.Profile = store.ProfileRows{
		WholeNumbers: []model.WholeNumbers{0, 0},
		Release:      []model.Release{model.ReleaseOnlyExplicit, model.ReleaseEndOfScope},
		Aliasing:     []model.Aliasing{model.AliasingFree, model.AliasingFree},
	}
	m.Files.Lang = []model.LanguageID{1, 5, 5, 64, 0, 1}
	m.Files.Unit = []uint32{0, 1, 1, 2, model.NoIndex, model.NoIndex}
	m.Files.Dialect = []uint32{model.NoIndex, 0, model.NoIndex, model.NoIndex, model.NoIndex, model.NoIndex}
	return &Graph{g: g, Kinds: []Kind{KindFile, KindFile, KindFile, KindFile, KindFile, KindFile}}
}

// profileAttrsOf are the values file node n carries for the held attributes names, "" for one it carries none of.
func profileAttrsOf(t *testing.T, gr *Graph, n uint32, names ...string) []string {
	t.Helper()
	out := make([]string, 0, len(names))
	for _, name := range names {
		h := heldAttrs[name]
		require.NotNil(t, h, name)
		v := ""
		switch {
		case h.Key != nil:
			v, _ = h.Key(gr, n)
		default:
			h.Each(gr, n, func(x uint32) {
				for word, value := range h.Vocab() {
					if value == x {
						v = word
					}
				}
			})
		}
		out = append(out, v)
	}
	return out
}

// TestHeldLanguageProfile: a file carries the profile of the dialect its row names, else its language's, under
// that name; a row the profile does not state has no value; a format's file, an unclaimed one and a language's
// module file, which hold no code, carry nothing.
func TestHeldLanguageProfile(t *testing.T) {
	t.Parallel()
	gr := profileGraph(t)
	require.NoError(t, gr.holdLanguages())
	names := []string{"languageProfileName", "languageProfileRecorded", "languageProfileWholeNumbers",
		"languageProfileRelease", "languageProfileAliasing", "languageProfileTruth"}
	for n, want := range [][]string{
		{"L1", "yes", "Wraps", "", "Free", ""},
		{"one", "yes", "", "OnlyExplicit", "Free", ""},
		{"L5", "yes", "", "", "Free", ""},
		{"", "", "", "", "", ""},
		{"", "", "", "", "", ""},
		{"", "", "", "", "", ""},
	} {
		require.Equal(t, want, profileAttrsOf(t, gr, uint32(n), names...), "file %d", n)
	}
	as := make([]*heldAttr, 0, len(names))
	for _, name := range names {
		as = append(as, heldAttrs[name])
	}
	require.NoError(t, gr.checkAttrs(context.Background(), checkLimits(t, 1), as))
}

// TestHeldLanguageProfileNotRecorded: a generation written before profiles were recorded has no profile column,
// dialect table or file dialect column. Its files of code say so (recorded no) and carry no value.
func TestHeldLanguageProfileNotRecorded(t *testing.T) {
	t.Parallel()
	gr := profileGraph(t)
	m := &gr.g.Manifest
	m.Languages.Profile, m.Dialects, m.Files.Dialect = store.ProfileRows{}, store.DialectTable{}, nil
	require.NoError(t, gr.holdLanguages())
	names := []string{"languageProfileName", "languageProfileRecorded", "languageProfileWholeNumbers", "languageProfileAliasing"}
	require.Equal(t, []string{"L1", "no", "", ""}, profileAttrsOf(t, gr, 0, names...))
	require.Equal(t, []string{"L5", "no", "", ""}, profileAttrsOf(t, gr, 1, names...))
	require.Equal(t, []string{"", "", "", ""}, profileAttrsOf(t, gr, 3, names...))
}

// TestHeldLanguageProfileRefusals: a dialect table whose columns differ, a dialect naming a missing string and a
// file naming a dialect the table does not hold fail the load; a stored value the model does not define fails the
// load's check of stored values (lane rule 1), never read as "not stated".
func TestHeldLanguageProfileRefusals(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		damage func(m *store.ManifestRecord)
		want   string
	}{
		{"columns differ", func(m *store.ManifestRecord) { m.Dialects.Lang = m.Dialects.Lang[:1] }, "the dialect table's columns differ"},
		{"missing string", func(m *store.ManifestRecord) { m.Dialects.Name[1] = model.StrIx(m.Strings.Len()) }, "dialect 1 names a missing string"},
		{"missing dialect", func(m *store.ManifestRecord) { m.Files.Dialect[2] = 2 }, "file row 2 names dialect 2, which the dialect table does not hold"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			gr := profileGraph(t)
			tt.damage(&gr.g.Manifest)
			require.ErrorContains(t, gr.holdLanguages(), tt.want)
		})
	}

	gr := profileGraph(t)
	unknown := model.WholeNumbers(len(model.WholeNumbersValues()) + 1)
	gr.g.Manifest.Languages.Profile.WholeNumbers[0] = unknown
	require.NoError(t, gr.holdLanguages())
	err := gr.checkAttrs(context.Background(), checkLimits(t, 1), []*heldAttr{heldAttrs["languageProfileWholeNumbers"]})
	require.ErrorContains(t, err, "node 0 (file) holds languageProfileWholeNumbers value")
}
