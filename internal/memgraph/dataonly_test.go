package memgraph

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// A failed unit holds no code only when every file it stands for is a data format's, as the generation records
// (store.LanguageTable.Format). A generation that does not record it (written before the column) knows of no format:
// every absence may hold code, as before. Nodes 0-2 are file rows 0-2 (a .env file, a source file, a SQL file); node 3
// is unit 0, owning the .env and SQL files; node 4 is unit 1, owning the source file.
func TestDataOnly(t *testing.T) {
	t.Parallel()
	const codeID, envID, sqlID model.LanguageID = 1, 64, 65
	g := &store.Generation{}
	g.Manifest.Files.Lang = []model.LanguageID{envID, codeID, sqlID}
	g.Manifest.Files.Unit = []uint32{0, 1, 0}
	graph := func(formats map[model.LanguageID]bool) *Graph {
		return &Graph{g: g, Kinds: []Kind{KindFile, KindFile, KindFile, KindUnit, KindUnit}, fileBase: 0, unitBase: 3, langFormat: formats}
	}
	recorded := map[model.LanguageID]bool{codeID: false, envID: true, sqlID: true}
	tests := []struct {
		name    string
		formats map[model.LanguageID]bool
		a       unitAbsence
		want    bool
	}{
		{"a failed .env file", recorded, unitAbsence{node: 0}, true},
		{"a failed code file", recorded, unitAbsence{node: 1}, false},
		{"a unit of data files only", recorded, unitAbsence{node: 3}, true},
		{"a unit absent through its .env file", recorded, unitAbsence{node: 3, files: []uint32{0}}, true},
		{"a unit of code", recorded, unitAbsence{node: 4}, false},
		{"a generation that does not record formats: a .env file may hold code", nil, unitAbsence{node: 0}, false},
		{"a generation that does not record formats: a data unit may hold code", nil, unitAbsence{node: 3}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, graph(tt.formats).dataOnly(tt.a))
		})
	}
}

// A failed unit is data only when every file and every published unit it names is: one of a mixed kind, one naming a file no row
// holds, one of the whole generation and any of a generation that does not record formats may hold code.
func TestFailedDataOnly(t *testing.T) {
	t.Parallel()
	const codeID, envID model.LanguageID = 1, 64
	g := &store.Generation{}
	mi := model.NewInterner(&g.Manifest.Files.Strings)
	g.Manifest.Files.Path = []model.StrIx{mi.Intern("a.env"), mi.Intern("a.src")}
	g.Manifest.Files.Lang = []model.LanguageID{envID, codeID}
	g.Manifest.Files.Unit = []uint32{0, 1}
	g.Manifest.Files.File = []uint32{0, 0}
	recorded := map[model.LanguageID]bool{codeID: false, envID: true}
	for _, tt := range []struct {
		name    string
		formats map[model.LanguageID]bool
		f       store.FailureRow
		want    bool
	}{
		{"a data file", recorded, store.FailureRow{Files: []string{"a.env"}}, true},
		{"a published unit of data files", recorded, store.FailureRow{Units: []uint32{0}}, true},
		{"a code file", recorded, store.FailureRow{Files: []string{"a.src"}}, false},
		{"a data file and a code file", recorded, store.FailureRow{Files: []string{"a.env", "a.src"}}, false},
		{"a data file and a unit of code", recorded, store.FailureRow{Files: []string{"a.env"}, Units: []uint32{1}}, false},
		{"a file no row holds", recorded, store.FailureRow{Files: []string{"b.env"}}, false},
		{"a unit of the whole generation", recorded, store.FailureRow{Unit: "nodes"}, false},
		{"formats not recorded", nil, store.FailureRow{Files: []string{"a.env"}}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			gr := &Graph{g: g, Kinds: []Kind{KindFile, KindFile, KindUnit, KindUnit}, fileBase: 0, unitBase: 2, langFormat: tt.formats}
			assert.Equal(t, tt.want, gr.failedDataOnly(tt.f))
		})
	}
}

// A code family's edges run between code nodes only; a family touching a data kind is not one. A find is over code
// when it names kinds, none a data kind.
func TestCodeFamiliesAndFinds(t *testing.T) {
	t.Parallel()
	assert.True(t, codeFamily(familyDecl(graphaccess.FamCall)))
	assert.True(t, codeFamily(familyDecl(graphaccess.FamOperand)))
	assert.False(t, codeFamily(familyDecl(graphaccess.FamWiring)), "wiring reads configuration")
	assert.True(t, codeFind([]Kind{KindValue}))
	assert.True(t, codeFind([]Kind{KindCallable, KindDecl}))
	assert.False(t, codeFind([]Kind{KindFile}), "a file's own listing reads every file")
	assert.False(t, codeFind([]Kind{KindCollection}), "persisted data")
	assert.False(t, codeFind(nil), "a find of any kind")
}
