package link

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// TestLibraryCallSitesOfVersionsNotSummarised: a call is a site of the summary of the version it means: the version
// declaring the callee it names, or, for a call by name, the version its unit's module requires. A version the run
// summarised the callee at no version of is an open summary of its own (InternalFailure), never a failed record and
// never another version's summary — the production record failed repository-wide on a call by name whose module
// built with a version the demand had missed ("require#False is summarised at 3 versions; the call in
// github.com/CosmWasm/wasmvm/v3 names none of them"), and a call by name took the only demanded version even
// when its module required another.
func TestLibraryCallSitesOfVersionsNotSummarised(t *testing.T) {
	const testify = "github.com/stretchr/testify"
	man := &store.ManifestRecord{}
	in := model.NewInterner(&man.Strings)
	mods := &man.Modules
	addModule := func(name, ver string) uint32 {
		mods.Name = append(mods.Name, in.Intern(name))
		v := model.NoStr
		if ver != "" {
			v = in.Intern(ver)
		}
		mods.Version = append(mods.Version, v)
		return uint32(len(mods.Name) - 1)
	}
	root, vm, bare := addModule("example.com/m", ""), addModule("example.com/vm", ""), addModule("example.com/bare", "")
	require11, require8 := addModule(testify, "v1.11.1"), addModule(testify, "v1.8.1")
	man.Requirements.From = []uint32{root, vm}
	man.Requirements.To = []uint32{require11, require8}
	// units 0, 1, 2: of root, vm, and a module requiring testify at no version
	man.Units.Module = []uint32{root, vm, bare}

	callee := catalog.Callee{Pkg: testify + "/require", Name: "False"}
	summary := func(ver string) *lang.LibrarySummary {
		return &lang.LibrarySummary{Callable: lang.LibraryCallable{Library: lang.Library{Ecosystem: "eco", Module: testify, Version: ver},
			Pkg: callee.Pkg, Name: callee.Name}}
	}
	sums := []*lang.LibrarySummary{summary("v1.11.1")}
	declared := &libraryVersion{Module: testify, Version: "v1.12.1"}
	raw := []rawSite{
		{unit: 0, callee: callee},                     // by name, root requires v1.11.1: summarised
		{unit: 1, callee: callee},                     // by name, vm requires v1.8.1: not summarised
		{unit: 0, callee: callee, declared: declared}, // names its declaration at v1.12.1: not summarised
	}
	req := requirementVersions(man, &LibraryCallWork{})
	opens := openVersions(man, req, sums, raw)
	require.Len(t, opens, 2)
	got := map[string]string{}
	for _, o := range opens {
		require.Len(t, o.Open, 1)
		require.Equal(t, model.ReasonInternalFailure, o.Open[0].Reason)
		got[o.Callable.Library.Version] = o.Open[0].About
	}
	require.Equal(t, map[string]string{
		"v1.8.1":  callee.String() + " is summarised at " + testify + "@v1.11.1 only; the call's module builds with " + testify + "@v1.8.1",
		"v1.12.1": callee.String() + " is summarised at " + testify + "@v1.11.1 only; the call names its declaration at " + testify + "@v1.12.1",
	}, got)

	all := append(append([]*lang.LibrarySummary(nil), sums...), opens...)
	cands := []int{0, 1, 2}
	demanded := []bool{true, false, false}
	for i, want := range []string{"v1.11.1", "v1.8.1", "v1.12.1"} {
		mod, ver, meant := meantVersion(man, req, calleeModules(all), raw[i])
		require.True(t, meant)
		s, ok := siteSummary(all, cands, demanded, mod, ver, meant)
		require.True(t, ok, "site %d", i)
		require.Equal(t, want, all[s].Callable.Library.Version, "site %d", i)
	}

	// a call by name whose module requires the callee's module at no version is a site of the only demanded summary
	mod, ver, meant := meantVersion(man, req, calleeModules(all), rawSite{unit: 2, callee: callee})
	require.False(t, meant)
	s, ok := siteSummary(all, cands, demanded, mod, ver, meant)
	require.True(t, ok)
	require.Equal(t, "v1.11.1", all[s].Callable.Library.Version)
}

// TestLibraryCallVersionsReadRequirementsOnce: the version a call by name means is looked up in one table of the
// generation's requirement rows, read once, never per site (sites × requirement rows; 2-patterns #11).
func TestLibraryCallVersionsReadRequirementsOnce(t *testing.T) {
	const lib = "example.com/lib"
	man := &store.ManifestRecord{}
	in := model.NewInterner(&man.Strings)
	mods := &man.Modules
	addModule := func(name, ver string) uint32 {
		mods.Name = append(mods.Name, in.Intern(name))
		v := model.NoStr
		if ver != "" {
			v = in.Intern(ver)
		}
		mods.Version = append(mods.Version, v)
		return uint32(len(mods.Name) - 1)
	}
	const repoModules = 8
	for i := 0; i < repoModules; i++ {
		m := addModule(fmt.Sprintf("example.com/m%d", i), "")
		man.Requirements.From = append(man.Requirements.From, m)
		man.Requirements.To = append(man.Requirements.To, addModule(lib, fmt.Sprintf("v1.%d.0", i)))
		man.Units.Module = append(man.Units.Module, m)
	}
	callee := catalog.Callee{Pkg: lib, Name: "F"}
	sums := []*lang.LibrarySummary{{Callable: lang.LibraryCallable{Library: lang.Library{Ecosystem: "eco", Module: lib, Version: "v1.0.0"},
		Pkg: callee.Pkg, Name: callee.Name}}}
	var raw []rawSite
	for s := 0; s < 64; s++ {
		raw = append(raw, rawSite{unit: uint32(s % repoModules), op: model.OpIx(s), callee: callee})
	}
	var work LibraryCallWork
	opens := openVersions(man, requirementVersions(man, &work), sums, raw)
	require.Len(t, opens, repoModules-1, "one open summary per version a module requires and the run did not summarise")
	require.Equal(t, int64(len(man.Requirements.From)), work.RequirementRowsRead)
}
