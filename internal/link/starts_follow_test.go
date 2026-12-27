package link

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestFollow_eachWayOnce: n programs copied one by one through m stages. Each stage asks the one before for each program
// and for the names beside it, so the ways followed grow by the stages and the pairs of programs, not by every choice of
// steps through them: at twice the stages, no more than about twice the ways.
func TestFollow_eachWayOnce(t *testing.T) {
	t.Parallel()
	const n = 12
	ways := func(m int) int {
		x := newFollower(&tree{files: map[string]bool{}, dirs: map[string]bool{".": true}}, &startFiles{}, "", ".", nil)
		image := func(name string) map[model.KeyRole]startWord {
			return map[model.KeyRole]startWord{model.KeyRunImage: {text: name, exact: true}}
		}
		first := &startScope{name: "s0", said: image("base"), steps: []startStep{{key: "/src/", value: "."}}}
		for p := range n {
			x.tree.dirs[fmt.Sprintf("cmd/p%d", p)] = true
			first.steps = append(first.steps, startStep{makes: true, key: fmt.Sprintf("/bin/p%d", p), value: fmt.Sprintf("/src/cmd/p%d", p)})
		}
		x.stages = append(x.stages, first)
		for s := 1; s < m; s++ {
			st := &startScope{name: fmt.Sprintf("s%d", s), said: image("scratch")}
			for p := range n {
				st.steps = append(st.steps, startStep{key: "/bin/", value: fmt.Sprintf("/bin/p%d", p), hasFrom: true, from: fmt.Sprintf("s%d", s-1)})
			}
			x.stages = append(x.stages, st)
		}
		for p := range n {
			w := x.follow(m-1, fmt.Sprintf("/bin/p%d", p), -1, true)
			require.True(t, w.found)
			require.Equal(t, fmt.Sprintf("cmd/p%d", p), w.source)
			require.Len(t, w.places, m+1)
		}
		return len(x.ways)
	}
	four, eight := ways(4), ways(8)
	require.Less(t, eight, 3*four, "%d ways of 4 stages, %d of 8", four, eight)
}
