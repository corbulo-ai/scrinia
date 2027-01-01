package typescript

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/require"
)

// The pieces kept are the ones the needs reach, stated here by the rule itself and worked out in rounds: a name an
// importer asks of a file, or every name the repository's files hold, is needed of the file; one the file does not
// declare is needed of the modules it re-exports whole. The order of the questions, and modules that re-export each
// other, change nothing.
func TestNeedsThroughReexports(t *testing.T) {
	const files, names = 6, 8
	name := func(i int) string { return fmt.Sprintf("n%d", i) }
	for seed := range uint64(400) {
		r := rand.New(rand.NewPCG(seed, 1))
		n := newLibNeeds(false)
		for i := range names - 2 { // two names no file of the repository holds
			n.selects[name(i)] = true
		}
		var declares, need [files]map[string]bool
		for f := range files {
			declares[f], need[f] = map[string]bool{}, map[string]bool{}
			var ps []*libPiece
			for i := range names {
				if r.IntN(3) == 0 {
					declares[f][name(i)] = true
					ps = append(ps, &libPiece{names: []string{name(i)}, file: f})
				}
			}
			n.add(f, ps)
		}
		var stars [][2]int
		for range 14 {
			f, u := r.IntN(files), r.IntN(files)
			switch r.IntN(5) {
			case 0:
				n.wantSelects(f)
				for x := range n.selects {
					need[f][x] = true
				}
			case 1:
				x := name(r.IntN(names))
				n.wantExport(f, x)
				need[f][x] = true
			default:
				n.star(f, u)
				stars = append(stars, [2]int{f, u})
			}
		}
		n.settle()
		for grown := true; grown; {
			grown = false
			for _, s := range stars {
				for x := range need[s[0]] {
					if !declares[s[0]][x] && !need[s[1]][x] {
						need[s[1]][x], grown = true, true
					}
				}
			}
		}
		for f := range files {
			for _, p := range n.pieces[f] {
				require.Equal(t, need[f][p.names[0]], p.kept, "seed %d: %s of file %d", seed, p.names[0], f)
			}
		}
	}
}

// Names of the repository that no library file declares cost its plan nothing: a repository holds a hundred thousand,
// and asking each of every library file its code can reach was most of the plan.
func TestLibraryNeedsOfUndeclaredNames(t *testing.T) {
	wants := func(more int) int64 {
		repo, libs := projectsSharingALibrary(4)
		text := "import * as lib from \"lib\";\nexport { lib };\n"
		for i := range more {
			text += fmt.Sprintf("export const other%d = %d;\n", i, i)
		}
		repo["packages/p0/src/b.ts"] = "export * from \"lib\";\n"
		repo["packages/p1/src/c.ts"] = text
		return planOf(t, repo, libs).needs.selectsAsked
	}
	require.Positive(t, wants(10))
	require.Equal(t, wants(10), wants(1000))
}
