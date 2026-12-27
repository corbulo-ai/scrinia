package pipeline

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// projectFiles indexes n projects p<i> of one ecosystem (and the repository root's) and asks the nearest project of a
// file in each: the directories nearest looks up (its work) for the n files.
func projectFiles(n int) int64 {
	x := &projectIndex{}
	x.add(&project{dir: ".", ecosystem: "e1"})
	for i := 0; i < n; i++ {
		x.add(&project{dir: fmt.Sprintf("p%d", i), ecosystem: "e1"})
	}
	for i := 0; i < n; i++ {
		x.nearest(fmt.Sprintf("p%d/app/api/route.ts", i), "e1")
	}
	return x.steps
}

// A file's nearest project is found by the directories holding it, never by visiting every project of the
// repository (GROW): n projects with a file each cost work linear in n.
func TestNearestProjectGrowsLinearly(t *testing.T) {
	t.Parallel()
	var steps []int64
	for _, n := range []int{64, 128, 256} {
		steps = append(steps, projectFiles(n))
	}
	for k := 1; k < len(steps); k++ {
		require.LessOrEqual(t, float64(steps[k])/float64(steps[k-1]), 2.3, "steps %v grow faster than the projects", steps)
	}
}

// The nearest project is the one of the file's ecosystem whose directory holds it most deeply; the root's holds every
// file; of two projects of one directory, the first added wins, at the root the last.
func TestNearestProject(t *testing.T) {
	t.Parallel()
	root1, root2 := &project{dir: ".", ecosystem: "e1"}, &project{dir: ".", ecosystem: "e1"}
	a, a2, ab := &project{dir: "a", ecosystem: "e1"}, &project{dir: "a", ecosystem: "e1"}, &project{dir: "a/b", ecosystem: "e1"}
	other := &project{dir: "a/b/c", ecosystem: "e2"}
	x := &projectIndex{}
	for _, p := range []*project{root1, a, ab, root2, a2, other} {
		x.add(p)
	}
	require.Same(t, ab, x.nearest("a/b/c/d.ts", "e1"))
	require.Same(t, a, x.nearest("a/x.ts", "e1"))
	require.Same(t, a, x.nearest("a/bb/x.ts", "e1"), "a/bb is no directory of a/b")
	require.Same(t, root2, x.nearest("z.ts", "e1"))
	require.Same(t, root2, x.nearest("ab/x.ts", "e1"))
	require.Same(t, other, x.nearest("a/b/c/d.py", "e2"))
	require.Nil(t, x.nearest("a/b/x.py", "e2"))
	require.Nil(t, x.nearest("x.rs", "e3"))
}
