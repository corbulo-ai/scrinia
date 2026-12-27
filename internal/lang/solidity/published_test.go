package solidity

import (
	"fmt"
	"path"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// remappedPlan is a plan of n Foundry projects p<i>, each with 5 source files, a library of 5 files that only its own remapping
// names forge-std, and a remapping to the one directory of 5 files that all share.
func remappedPlan(t *testing.T, n int) *plan {
	t.Helper()
	p := &plan{byPath: map[string]int{}}
	add := func(path string) {
		p.files = append(p.files, lang.File{Path: path, Role: lang.RoleSource})
		p.headers = append(p.headers, &header{Contracts: []contractFact{{Name: "C"}}})
	}
	units := []string{"StdAssertions", "StdCheats", "StdUtils", "Test", "Vm"}
	for i := range n { // in path order: p<i>/deps, p<i>/src, shared
		for _, u := range units {
			add(fmt.Sprintf("p%04d/deps/fstd/%s.sol", i, u))
		}
		for f := range units {
			add(fmt.Sprintf("p%04d/src/F%d.sol", i, f))
		}
		p.projects = append(p.projects, &project{root: fmt.Sprintf("p%04d", i), kind: projFoundry, remappings: []remapping{
			{prefix: "forge-std/", target: "deps/fstd/"}, {prefix: "ds/", target: "../shared/"}, {prefix: "forge-std/", target: "../shared/"},
			{prefix: "none/", target: "absent/"}, {prefix: "out/", target: "../../out/"}}})
	}
	for _, u := range units {
		add("shared/" + u + ".sol")
	}
	p.nReal = len(p.files)
	require.NoError(t, p.initStubs())
	return p
}

// The files below a remapping's target are found as a range of the sorted paths, and a target many projects share is read once:
// with twice the projects, and so twice the files, the remappings and files read at most double. Counted work, never time.
// By hand, of n projects: every library file is named, by its own project's remapping or by the shared one: 5n + 5.
func TestRemappedCopiesGrowLinearly(t *testing.T) {
	t.Parallel()
	work := func(n int) int {
		p := remappedPlan(t, n)
		units := map[int]string{}
		p.remappedCopies(units)
		require.Len(t, units, 5*n+5)
		for f, id := range units {
			require.Equal(t, "forge-std/src/"+path.Base(p.files[f].Path), id) // the package's unit name: an import leaves src/ out
			require.NotContains(t, p.files[f].Path, "/src/")
		}
		return p.copyReads
	}
	for _, n := range []int{16, 32, 64} {
		require.LessOrEqual(t, work(2*n), 2*work(n), "remappings and files read at %d vs %d projects", 2*n, n)
	}
}
