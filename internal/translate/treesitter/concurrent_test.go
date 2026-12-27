package treesitter

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// parseAll parses every input through the index's fan-out at width and returns each tree's node stream and gaps in
// input order. Each Close checks that the tree freed exactly what its parse retained, which fails if one thread's
// accounting saw another's allocations. The byte counts themselves are not compared: they are the C allocator's
// usable sizes, which depend on its per-thread heap state (measured: within 0.3% between widths).
func parseAll(t *testing.T, width int, inputs []sample) []string {
	t.Helper()
	lim, err := capacity.Effective(capacity.MinClaimBytes(), width)
	require.NoError(t, err)
	units := make([]capacity.Unit, len(inputs))
	for i := range inputs {
		units[i] = capacity.Unit{Name: fmt.Sprint(i)}
	}
	out := make([]string, len(inputs))
	err = capacity.Ordered(context.Background(), lim, capacity.ResolveMemory, "parse", units, nil,
		func(ctx context.Context, i int) (string, error) {
			tr, err := Parse(ctx, grammar(t, inputs[i].label), []byte(inputs[i].src))
			if err != nil {
				return "", err
			}
			if tr.Memory().Retained <= 0 {
				return "", fmt.Errorf("input %d: no C memory measured", i)
			}
			s := fmt.Sprintf("%v %v", stream(t, tr), tr.Gaps())
			return s, tr.Close()
		},
		func(i int, s string) error { out[i] = s; return nil })
	require.NoError(t, err)
	return out
}

// TestParse_concurrent: parses running at once on different threads produce the same trees and gaps as one at a
// time, and each one's C memory accounting stays its own (run under -race).
func TestParse_concurrent(t *testing.T) {
	var inputs []sample
	for r := 1; r <= 6; r++ {
		for _, s := range samples {
			s.src = strings.Repeat(s.src, r*20) + "\n)(\n"
			inputs = append(inputs, s)
		}
	}
	one := parseAll(t, 1, inputs)
	many := parseAll(t, 8, inputs)
	require.Equal(t, one, many)
}
