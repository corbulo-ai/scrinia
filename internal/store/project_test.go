package store

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

func projectNumbers(t *testing.T, d Dir) []int {
	t.Helper()
	ps, err := d.ProjectPointers(context.Background(), "p")
	require.NoError(t, err)
	var out []int
	for _, p := range ps {
		out = append(out, p.Number)
	}
	return out
}

// A project manifest is published once per distinct manifest: linking an unchanged project publishes nothing and
// returns the latest pointer; linking after a new generation publishes the next number, naming that generation.
func TestLinkProjectPublishesOncePerManifest(t *testing.T) {
	ctx := context.Background()
	d, _ := writeGens(t, 1)
	pins, err := d.OpenPins("p")
	require.NoError(t, err)
	d.Pins = pins
	defer func() { require.NoError(t, pins.Close()) }()
	first, err := d.LinkProject(ctx, "p")
	require.NoError(t, err)
	require.True(t, first.Published)
	require.Equal(t, 1, first.Pointer.Number)
	again, err := d.LinkProject(ctx, "p")
	require.NoError(t, err)
	require.False(t, again.Published)
	require.Equal(t, first.Pointer, again.Pointer)
	publishGen(t, d, "c2")
	next, err := d.LinkProject(ctx, "p")
	require.NoError(t, err)
	require.True(t, next.Published)
	require.Equal(t, 2, next.Pointer.Number)
	pr, err := d.OpenProject(ctx, "p", 0)
	require.NoError(t, err)
	defer func() { require.NoError(t, pr.Close()) }()
	require.Equal(t, 2, pr.Pointer.Number)
	require.Equal(t, []uint32{2}, pr.Manifest.Repos.Generation)
	require.Equal(t, "c2", pr.GenerationPointer(0).Commit)
	_, err = d.OpenProject(ctx, "p", 3)
	require.ErrorIs(t, err, ErrNotFound)
}

// A project with no published repository has no manifest: the build fails, naming the project.
func TestLinkProjectWithoutRepositoriesFails(t *testing.T) {
	d := Dir{Root: t.TempDir()}
	_, err := d.BuildProject(context.Background(), "p")
	require.ErrorContains(t, err, "project p has no published repository")
}

// Retention keeps the newest keep project manifests and every generation they name, its pointer and its blobs,
// whatever the generation's age; a project manifest under a reader lease stays too. With keep 2: project 1 pins
// generation 1, project 2 generation 5; generations 2 and 3 go, 1 stays. After project 3, project 1's pointer goes
// and generation 1 with it, unless a reader holds project 1.
func TestGCKeepsProjectManifestsAndTheirGenerations(t *testing.T) {
	ctx := context.Background()
	d := Dir{Root: t.TempDir()}
	pins, err := d.OpenPins("p")
	require.NoError(t, err)
	d.Pins = pins
	_, part1 := publishGen(t, d, "c1")
	_, err = d.LinkProject(ctx, "p")
	require.NoError(t, err)
	for i := 2; i <= 5; i++ {
		publishGen(t, d, fmt.Sprintf("c%d", i))
	}
	_, err = d.LinkProject(ctx, "p")
	require.NoError(t, err)
	require.NoError(t, pins.Close())
	c := Dir{Root: d.Root}
	res, err := c.GC(ctx, "p", 2, 1<<40)
	require.NoError(t, err)
	require.Equal(t, []int{1, 4, 5}, generations(t, c))
	require.Equal(t, []int{1, 2}, projectNumbers(t, c))
	require.True(t, blobExists(c, part1))
	require.Zero(t, res.ProjectPointers)

	held, err := c.OpenProject(ctx, "p", 1)
	require.NoError(t, err)
	pins, err = c.OpenPins("p")
	require.NoError(t, err)
	w := Dir{Root: d.Root, Pins: pins}
	publishGen(t, w, "c6")
	_, err = w.LinkProject(ctx, "p")
	require.NoError(t, err)
	require.NoError(t, pins.Close())
	_, err = c.GC(ctx, "p", 2, 1<<40)
	require.NoError(t, err)
	require.Equal(t, []int{1, 2, 3}, projectNumbers(t, c), "project 1 is held by a reader")
	require.Equal(t, []int{1, 5, 6}, generations(t, c))
	require.True(t, blobExists(c, part1))
	require.NoError(t, held.Close())

	res, err = c.GC(ctx, "p", 2, 1<<40)
	require.NoError(t, err)
	require.Equal(t, []int{2, 3}, projectNumbers(t, c))
	require.Equal(t, []int{1}, res.DroppedProjects)
	require.Equal(t, []int{5, 6}, generations(t, c))
	require.False(t, blobExists(c, part1))
}

// A stored project manifest whose module is both provided and ambiguous, or whose provider run leaves its table, is
// corrupt: the reader refuses it.
func TestCheckProjectRefusesInconsistentManifests(t *testing.T) {
	ok := func() *ProjectManifestRecord {
		pm := &ProjectManifestRecord{}
		in := model.NewInterner(&pm.Strings)
		pm.Repos = ProjectRepoTable{Repository: []model.StrIx{in.Intern("a"), in.Intern("b")}, Commit: []model.StrIx{in.Intern("c"), in.Intern("c")},
			Generation: []uint32{1, 1}, Manifest: []Addr{{1}, {2}}}
		pm.Modules = ProjectModuleTable{Ecosystem: []model.StrIx{in.Intern("eco")}, Name: []model.StrIx{in.Intern("m")},
			Provider: []uint32{model.NoIndex}, ProvFirst: []uint32{0}, ProvCount: []uint32{2},
			Compl: []model.Completeness{model.CompletenessOpen}, Reason: []model.Reason{model.ReasonProviderAmbiguous}}
		pm.Providers = ProjectProviderTable{Repo: []uint32{0, 1}, Module: []uint32{0, 0}}
		return pm
	}
	require.NoError(t, checkProject(ok()))
	tests := []struct {
		name  string
		spoil func(*ProjectManifestRecord)
	}{
		{"ambiguous with a provider", func(pm *ProjectManifestRecord) { pm.Modules.Provider[0] = 0 }},
		{"exact without a provider", func(pm *ProjectManifestRecord) {
			pm.Modules.Compl[0], pm.Modules.Reason[0] = model.CompletenessExact, model.ReasonInvalid
		}},
		{"providers past the table", func(pm *ProjectManifestRecord) { pm.Modules.ProvCount[0] = 3 }},
		{"a provider of no repository", func(pm *ProjectManifestRecord) { pm.Providers.Repo[1] = 2 }},
		{"a requirement of no module", func(pm *ProjectManifestRecord) {
			pm.Requirements = ProjectRequirementTable{Repo: []uint32{0}, Requirement: []uint32{0}, Module: []uint32{1},
				Requested: []model.StrIx{model.NoStr}, Form: []model.RequireForm{model.FormExact}}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pm := ok()
			tt.spoil(pm)
			require.ErrorIs(t, checkProject(pm), ErrCorrupt)
		})
	}
}

// A project pointer takes the number after the latest one listed (the link that creates it fails on an existing name,
// as a generation pointer's does: linkPointer).
func TestPublishProjectNumbersAfterTheLatest(t *testing.T) {
	ctx := context.Background()
	d := Dir{Root: t.TempDir()}
	pins, err := d.OpenPins("p")
	require.NoError(t, err)
	d.Pins = pins
	defer func() { require.NoError(t, pins.Close()) }()
	require.NoError(t, os.MkdirAll(d.projectDir("p"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(d.projectDir("p"), "1.ptr"), []byte(`{"project":"p","number":1,"manifest":"00"}`), 0o644))
	p, published, err := d.PublishProject(ctx, NewProjectPointer("p", Addr{7}))
	require.NoError(t, err)
	require.True(t, published)
	require.Equal(t, 2, p.Number)
}

// TestOpenProjectOfAnotherVersion: a project manifest another format and model wrote, under names in which one
// column is called otherwise, opens by those names: the column
// the reader knows by its own name is absent, the rest is what was written, and the pointer keeps the versions.
func TestOpenProjectOfAnotherVersion(t *testing.T) {
	ctx := context.Background()
	d, _ := writeGens(t, 1)
	pins, err := d.OpenPins("p")
	require.NoError(t, err)
	d.Pins = pins
	defer func() { require.NoError(t, pins.Close()) }()
	linked, err := d.LinkProject(ctx, "p")
	require.NoError(t, err)

	// rewrite the manifest blob with its names stating Repos.Commit as Repos.Revision, and its pointer as another
	// format and model wrote it
	a, err := ParseAddr(linked.Pointer.Manifest)
	require.NoError(t, err)
	m, err := d.Open(ctx, "p", a)
	require.NoError(t, err)
	b := NewBuilder(m.Kind, m.Stamps)
	for i, e := range m.Entries() {
		sec, err := m.Section(i)
		require.NoError(t, err)
		if e.Kind == SecNames {
			at := strings.Index(string(sec), "set store.ProjectManifestRecord ")
			require.GreaterOrEqual(t, at, 0)
			renamed := string(sec[:at]) + strings.Replace(string(sec[at:]), "\nc Repos.Commit ", "\nc Repos.Revision ", 1)
			require.NotEqual(t, string(sec), renamed)
			sec = []byte(renamed)
		}
		b.AddRaw(Entry{Kind: e.Kind, File: e.File, Key: e.Key, CRC: crc32.Checksum(sec, castagnoli)}, append([]byte(nil), sec...))
	}
	require.NoError(t, m.Close())
	data, err := b.Bytes()
	require.NoError(t, err)
	other := putRaw(t, d, data)
	path := filepath.Join(d.projectDir("p"), "1.ptr")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var p ProjectPointer
	require.NoError(t, json.Unmarshal(raw, &p))
	p.Manifest, p.Format, p.Model = other.String(), FormatVersion+3, 9999
	raw, err = json.Marshal(p)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0o644))

	pr, err := d.OpenProject(ctx, "p", 1)
	require.NoError(t, err)
	defer func() { require.NoError(t, pr.Close()) }()
	require.Equal(t, FormatVersion+3, pr.Pointer.Format)
	require.Equal(t, 9999, pr.Pointer.Model)
	require.Equal(t, []uint32{1}, pr.Manifest.Repos.Generation, "a column both name alike reads as written")
	require.Equal(t, []model.StrIx{model.NoStr}, pr.Manifest.Repos.Commit, "Repos.Commit is not stored under that name: absent, a NoStr row per repository (never string 0)")
	require.Equal(t, "r", pr.Manifest.Strings.At(pr.Manifest.Repos.Repository[0]))
}
