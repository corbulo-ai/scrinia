package golang

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The first op of every select arm's block is the arm's communication op (model.Validate's rule), whatever the arm
// receives into: an element, a dereference or a map entry is evaluated after the receive, as the language does.
func TestSelectArmStartsWithItsCommunication(t *testing.T) {
	t.Parallel()
	tr := translateAll(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.25\n",
		"p/p.go": `package p

func f(ch chan int, a []int, i int, p *int, m map[string]int, idx func() int) {
	select {
	case a[idx()] = <-ch:
	case *p = <-ch:
	case m["k"], _ = <-ch:
	case v := <-ch:
		_ = v
	case ch <- a[i]:
	default:
	}
}
`})
	require.Empty(t, tr.errs)
	b := tr.bodies["f"]
	require.NotNil(t, b)
	require.NoError(t, model.Validate(b))
	arms := 0
	for blk, e := range b.Blocks.Exit {
		if e != model.ExitSelect {
			continue
		}
		sp := b.Blocks.Succs[blk]
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			if b.Succs.Kind[j] != model.EdgeCSelectArm {
				continue
			}
			arms++
			first := b.Ops.Kind[b.Blocks.Ops[b.Succs.To[j]].Off]
			require.Contains(t, []model.OpKind{model.OpChanSend, model.OpChanRecv}, first)
		}
	}
	require.Equal(t, 5, arms)
}
