package store

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The generation's demand list is the units' lists merged by key, sites summed; two units stating different reasons
// for one key is an error.
func TestFoldDemand(t *testing.T) {
	copyAt := func(v string, r model.Reason, sites uint64) DemandEntry {
		return DemandEntry{Ecosystem: "eco", Module: "example.com/lib", Version: v, Pkg: "example.com/lib", Name: "Copy", Reason: r, Sites: sites}
	}
	hash := DemandEntry{Ecosystem: "eco", Module: "example.com/lib", Version: "v1.2.0", Pkg: "example.com/lib", Name: "Hash", Sites: 1}
	var pool model.Strings
	d, err := foldDemand([][]DemandEntry{{copyAt("v1.2.0", model.ReasonInvalid, 2), hash}, {}, {copyAt("v1.2.0", model.ReasonInvalid, 3)},
		{copyAt("", model.ReasonUnpinned, 1)}}, model.NewInterner(&pool))
	require.NoError(t, err)
	got, err := demandEntries(&d, &pool)
	require.NoError(t, err)
	require.Equal(t, []DemandEntry{copyAt("", model.ReasonUnpinned, 1), copyAt("v1.2.0", model.ReasonInvalid, 5), hash}, got)

	_, err = foldDemand([][]DemandEntry{{copyAt("v1.2.0", model.ReasonInvalid, 1)}, {copyAt("v1.2.0", model.ReasonOutsideCode, 1)}},
		model.NewInterner(&model.Strings{}))
	require.ErrorContains(t, err, "units state reasons")
}

func TestDemandEntriesRefused(t *testing.T) {
	var pool model.Strings
	in := model.NewInterner(&pool)
	row := func(version string, r model.Reason) model.Demand {
		return model.Demand{Ecosystem: []model.StrIx{in.Intern("eco")}, Module: []model.StrIx{in.Intern("m")}, Version: []model.StrIx{in.Intern(version)},
			Pkg: []model.StrIx{in.Intern("m")}, Recv: []model.StrIx{in.Intern("")}, Name: []model.StrIx{in.Intern("F")}, Reason: []model.Reason{r}, Sites: []uint64{1}}
	}
	ok := row("v1.0.0", model.ReasonInvalid)
	_, err := demandEntries(&ok, &pool)
	require.NoError(t, err)
	for _, bad := range []model.Demand{row("", model.ReasonInvalid), row("v1.0.0", model.ReasonUnpinned)} {
		_, err := demandEntries(&bad, &pool)
		require.ErrorContains(t, err, "Unpinned")
	}
	short := ok
	short.Sites = nil
	_, err = demandEntries(&short, &pool)
	require.ErrorContains(t, err, "columns differ")
}
