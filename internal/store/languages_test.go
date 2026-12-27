package store

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestLanguageTable: the table names every language and format of the run, sorted by id; a unit row's language the
// run does not name, a language named twice and an empty name are refused.
func TestLanguageTable(t *testing.T) {
	langs := []LanguageName{{ID: 2, Name: "L2"}, {ID: 1, Name: "L1"}, {ID: 3, Name: "L3"}, {ID: 64, Name: "F64"}}
	manifest := func() *ManifestRecord {
		m := &ManifestRecord{}
		m.Units.Lang = []uint16{2, 1, 2}
		m.Files.Lang = []model.LanguageID{0, 64, 1}
		return m
	}
	m := manifest()
	require.NoError(t, languageTable(langs, m, model.NewInterner(&m.Strings)))
	require.Equal(t, []model.LanguageID{1, 2, 3, 64}, m.Languages.ID)
	var names []string
	for _, x := range m.Languages.Name {
		names = append(names, m.Strings.At(x))
	}
	require.Equal(t, []string{"L1", "L2", "L3", "F64"}, names)

	for _, tt := range []struct {
		name  string
		langs []LanguageName
		want  string
	}{
		{"a unit's language unnamed", langs[1:], "a unit of language 2, which no language"},
		{"a language named twice", append(append([]LanguageName{}, langs...), LanguageName{ID: 1, Name: "L1b"}), "named twice"},
		{"an empty name", append(append([]LanguageName{}, langs...), LanguageName{ID: 9}), "has no name"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := manifest()
			require.ErrorContains(t, languageTable(tt.langs, m, model.NewInterner(&m.Strings)), tt.want)
		})
	}
}

// TestLanguageAndDialectProfiles: the language table holds each language's profile in its row, and the dialect
// table one row per dialect a language declares, by language id and then in the language's order, each with its
// profile. A dialect without a name and one declared twice are refused.
func TestLanguageAndDialectProfiles(t *testing.T) {
	wraps := model.Profile{WholeNumbers: model.WholeNumbersWraps, CharacterWidth: model.CharacterWidthBits8}
	one := model.Profile{Release: model.ReleaseOnlyExplicit}
	two := model.Profile{Release: model.ReleaseEndOfScope, Failure: model.FailureTravelsRaised}
	langs := []LanguageName{
		{ID: 5, Name: "L5", Profile: model.Profile{Aliasing: model.AliasingFree}, Dialects: []DialectName{{Name: "one", Profile: one}, {Name: "two", Profile: two}}},
		{ID: 1, Name: "L1", Profile: wraps},
		{ID: 64, Name: "F64", Format: true},
	}
	m := &ManifestRecord{}
	mi := model.NewInterner(&m.Strings)
	rows, err := dialectTable(langs, m, mi)
	require.NoError(t, err)
	require.NoError(t, languageTable(langs, m, mi))

	require.Equal(t, []model.LanguageID{1, 5, 64}, m.Languages.ID)
	require.True(t, m.Languages.Profile.Recorded(len(m.Languages.ID)))
	require.Equal(t, wraps, m.Languages.Profile.At(0))
	require.Equal(t, model.Profile{Aliasing: model.AliasingFree}, m.Languages.Profile.At(1))
	require.Equal(t, model.Profile{}, m.Languages.Profile.At(2), "a format states no row")

	require.Equal(t, map[dialectKey]uint32{{lang: 5, name: "one"}: 0, {lang: 5, name: "two"}: 1}, rows)
	require.Equal(t, []model.LanguageID{5, 5}, m.Dialects.Lang)
	require.Equal(t, "one", m.Strings.At(m.Dialects.Name[0]))
	require.Equal(t, "two", m.Strings.At(m.Dialects.Name[1]))
	require.Equal(t, one, m.Dialects.Profile.At(0))
	require.Equal(t, two, m.Dialects.Profile.At(1))

	// a generation written before profiles were recorded holds no column: no row is recorded, and each reads not stated
	var before ProfileRows
	require.False(t, before.Recorded(3))
	require.Equal(t, model.Profile{}, before.At(1))

	for _, tt := range []struct {
		name     string
		dialects []DialectName
		want     string
	}{
		{"a dialect without a name", []DialectName{{Profile: one}}, "a dialect without a name"},
		{"a dialect declared twice", []DialectName{{Name: "one"}, {Name: "one"}}, "declares dialect one twice"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := &ManifestRecord{}
			_, err := dialectTable([]LanguageName{{ID: 5, Name: "L5", Dialects: tt.dialects}}, m, model.NewInterner(&m.Strings))
			require.ErrorContains(t, err, tt.want)
		})
	}
}

// TestFileTableNamesDialects: a file row names the dialect table's row of the dialect its census row states, and
// none (NoIndex) where it states none; a dialect its language does not declare is refused, never dropped.
func TestFileTableNamesDialects(t *testing.T) {
	dialects := map[dialectKey]uint32{{lang: 5, name: "one"}: 0, {lang: 5, name: "two"}: 1}
	census := []CensusFile{
		{Path: "a.one", Lang: 5, Dialect: "one"},
		{Path: "b.two", Lang: 5, Dialect: "two"},
		{Path: "c.shared", Lang: 5},
		{Path: "d.other", Lang: 1},
	}
	var files FileTable
	require.NoError(t, fileTable(nil, nil, census, dialects, &files))
	require.Equal(t, []uint32{0, 1, model.NoIndex, model.NoIndex}, files.Dialect)

	var refused FileTable
	err := fileTable(nil, nil, []CensusFile{{Path: "e.three", Lang: 5, Dialect: "three"}}, dialects, &refused)
	require.ErrorContains(t, err, "e.three is of dialect three, which language 5 does not declare")
}

// TestProfileRowsHoldEveryRow: the stored columns hold every row of model.Profile, under the row's name, and a
// profile reads back as it was written — so a row added to the profile is stored too.
func TestProfileRowsHoldEveryRow(t *testing.T) {
	pt, rt := reflect.TypeOf(model.Profile{}), reflect.TypeOf(ProfileRows{})
	require.Equal(t, pt.NumField(), rt.NumField())
	var p model.Profile
	for i := range pt.NumField() {
		require.Equal(t, pt.Field(i).Name, rt.Field(i).Name)
		require.Equal(t, pt.Field(i).Type, rt.Field(i).Type.Elem(), pt.Field(i).Name)
		reflect.ValueOf(&p).Elem().Field(i).SetUint(uint64(i%2 + 1))
	}
	var rows ProfileRows
	rows.add(model.Profile{})
	rows.add(p)
	require.Equal(t, model.Profile{}, rows.At(0))
	require.Equal(t, p, rows.At(1))
}

// TestFileTableNamesContentStatedDialects: a published file whose unit states a dialect from the file's content
// (FileRows.Dialect) names that dialect's row; one whose unit states none takes the dialect its census row's path
// states, and none where neither does. A unit record written before dialects were recorded has no column and takes
// the census row's. A dialect the unit's language does not declare is refused.
func TestFileTableNamesContentStatedDialects(t *testing.T) {
	dialects := map[dialectKey]uint32{{lang: 5, name: "one"}: 0, {lang: 5, name: "two"}: 1}
	census := []CensusFile{
		{Path: "a.x", Lang: 5},
		{Path: "b.x", Lang: 5, Dialect: "one"},
		{Path: "c.x", Lang: 5},
	}
	unit := func(stated ...string) published {
		var u published
		in := model.NewInterner(&u.Rec.Strings)
		u.Rec.Head.Lang, u.Rec.Head.Origin = 5, model.CodeOriginRepository
		f := &u.Rec.Files
		for _, p := range []string{"a.x", "b.x", "c.x"} {
			f.Path, f.Part, f.Class = append(f.Path, in.Intern(p)), append(f.Part, 0), append(f.Class, model.CodeClassSource)
			f.Size, f.Content = append(f.Size, 1), append(f.Content, model.Hash{})
			f.Lines, f.NonBlank = append(f.Lines, 1), append(f.NonBlank, 1)
		}
		for _, d := range stated {
			f.Dialect = append(f.Dialect, in.Intern(d))
		}
		return u
	}

	var files FileTable
	require.NoError(t, fileTable([]published{unit("two", "", "")}, []uint32{0}, census, dialects, &files))
	require.Equal(t, []uint32{1, 0, model.NoIndex}, files.Dialect)

	var before FileTable
	require.NoError(t, fileTable([]published{unit()}, []uint32{0}, census, dialects, &before))
	require.Equal(t, []uint32{model.NoIndex, 0, model.NoIndex}, before.Dialect)

	var refused FileTable
	err := fileTable([]published{unit("", "", "three")}, []uint32{0}, census, dialects, &refused)
	require.ErrorContains(t, err, "c.x is of dialect three, which language 5 does not declare")
}
