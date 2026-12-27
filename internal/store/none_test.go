package store

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// renamed is ownNames with the leaf line of set (its type, "store.ProjectManifestRecord") starting with line
// ("c Repos.Commit ") renamed: the writer stored a leaf of that shape under another name, so the reader's leaf of
// that name is absent and the stored bytes stay valid.
func renamed(t *testing.T, set, line string) string {
	t.Helper()
	s := string(ownNames)
	at := strings.Index(s, "\nset "+set+" ")
	require.GreaterOrEqual(t, at, 0)
	i := strings.Index(s[at:], "\n"+line)
	require.GreaterOrEqual(t, i, 0)
	cut := at + i + 1 + len(line) - 1
	return s[:cut] + "Gone" + s[cut:]
}

// TestAbsentIndexColumnReadsNone: a project manifest written by a layout that stores no Repos.Commit reads each
// repository's commit as model.NoStr, never string 0 (the project's name); its other columns are read as written.
func TestAbsentIndexColumnReadsNone(t *testing.T) {
	pm := &ProjectManifestRecord{}
	in := model.NewInterner(&pm.Strings)
	pm.Head.Project = in.Intern("proj")
	for _, r := range []string{"api", "web"} {
		pm.Repos.Repository = append(pm.Repos.Repository, in.Intern(r))
		pm.Repos.Commit = append(pm.Repos.Commit, in.Intern("c-"+r))
		pm.Repos.Generation = append(pm.Repos.Generation, 1)
		pm.Repos.Manifest = append(pm.Repos.Manifest, Addr{})
	}
	b := NewBuilder(KindProjectManifest, NewStamps(0))
	require.NoError(t, b.Add(SecProjectManifest, 0, 0, pm))
	data, err := b.Bytes()
	require.NoError(t, err)
	blob, err := Parse(data)
	require.NoError(t, err)
	n, err := parseNames([]byte(renamed(t, "store.ProjectManifestRecord", "c Repos.Commit ")))
	require.NoError(t, err)
	blob.names, blob.bound = n, true

	var got ProjectManifestRecord
	require.NoError(t, blob.View(0, SecProjectManifest, &got))
	require.Equal(t, []model.StrIx{model.NoStr, model.NoStr}, got.Repos.Commit, "an absent string column reads NoStr")
	require.Equal(t, pm.Repos.Repository, got.Repos.Repository)
	require.Equal(t, "proj", got.Strings.At(got.Head.Project))
	require.NoError(t, checkProject(&got))
}

// TestAbsentIndexScalarReadsNone: a generation whose layout stores no Head.Commit reads it as model.NoStr, never
// string 0 (the project's name).
func TestAbsentIndexScalarReadsNone(t *testing.T) {
	ctx := context.Background()
	d := otherStore(t)
	publishOther(t, d, "c1", FormatVersion+3, func(string) string {
		return renamed(t, "store.ManifestRecord", "s Head.Commit ")
	})
	g, err := d.OpenReader(ctx, "p", "r", 0)
	require.NoError(t, err)
	defer func() { require.NoError(t, g.Close()) }()
	require.Equal(t, model.NoStr, g.Manifest.Head.Commit)
	require.Equal(t, "p", g.Manifest.Strings.At(g.Manifest.Head.Project))
	require.Equal(t, uint32(41), g.Manifest.Head.Indexed)
	require.False(t, manifestStores(t, g, "ManifestRecord.Head.Commit"))
}

// TestAbsentTaggedIndexColumnReadsNoIndex: a plain uint32 column declared an index (none:"index": 0 is a real row,
// model.NoIndex is none) that a project manifest's layout does not store reads NoIndex on every row, never row 0 (a
// real repository); its sibling columns read as written.
func TestAbsentTaggedIndexColumnReadsNoIndex(t *testing.T) {
	pm := &ProjectManifestRecord{}
	in := model.NewInterner(&pm.Strings)
	pm.Head.Project = in.Intern("proj")
	for _, m := range []string{"a", "b"} {
		pm.Modules.Ecosystem = append(pm.Modules.Ecosystem, in.Intern("eco"))
		pm.Modules.Name = append(pm.Modules.Name, in.Intern(m))
		pm.Modules.Provider = append(pm.Modules.Provider, 0)
		pm.Modules.ProvFirst = append(pm.Modules.ProvFirst, 0)
		pm.Modules.ProvCount = append(pm.Modules.ProvCount, 1)
		pm.Modules.Compl = append(pm.Modules.Compl, model.CompletenessExact)
		pm.Modules.Reason = append(pm.Modules.Reason, model.ReasonInvalid)
	}
	b := NewBuilder(KindProjectManifest, NewStamps(0))
	require.NoError(t, b.Add(SecProjectManifest, 0, 0, pm))
	data, err := b.Bytes()
	require.NoError(t, err)
	blob, err := Parse(data)
	require.NoError(t, err)
	n, err := parseNames([]byte(renamed(t, "store.ProjectManifestRecord", "c Modules.Provider ")))
	require.NoError(t, err)
	blob.names, blob.bound = n, true

	var got ProjectManifestRecord
	require.NoError(t, blob.View(0, SecProjectManifest, &got))
	require.Equal(t, []uint32{model.NoIndex, model.NoIndex}, got.Modules.Provider, "an absent index column reads NoIndex")
	require.Equal(t, pm.Modules.ProvCount, got.Modules.ProvCount)
	require.Equal(t, "b", got.Strings.At(got.Modules.Name[1]))
}

// TestNoneTagIsOnUnsignedOnly: none:"index" declares an unsigned column an index; on anything else the plan refuses.
func TestNoneTagIsOnUnsignedOnly(t *testing.T) {
	type bad struct {
		X []int32 `none:"index"`
	}
	_, err := planOf(reflect.TypeOf(bad{}))
	require.ErrorContains(t, err, "not an unsigned integer")
	type unknown struct {
		X []uint32 `none:"row"`
	}
	_, err = planOf(reflect.TypeOf(unknown{}))
	require.ErrorContains(t, err, "not a none this store knows")
}
