package memgraph

import (
	"math/bits"
	"sort"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"
)

// TestFlagsDistinctBits: every node flag is one bit of the Flag type, and no two flags share it (two flags on one
// bit make a predicate testing one read the other).
func TestFlagsDistinctBits(t *testing.T) {
	t.Parallel()
	width := int(unsafe.Sizeof(Flag(0))) * 8
	owner := map[Flag]string{}
	var problems []string
	names := map[string]Flag{}
	for _, x := range flagTable {
		names["Flag"+x.Name] = x.Flag
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	require.Len(t, sorted, len(flagTable), "two flags of flagTable share a name")
	for _, n := range sorted {
		f := names[n]
		if bits.OnesCount64(uint64(f)) != 1 || bits.Len64(uint64(f)) > width {
			problems = append(problems, n+" is not one bit of the type")
			continue
		}
		if o, ok := owner[f]; ok {
			problems = append(problems, n+" shares its bit with "+o)
			continue
		}
		owner[f] = n
	}
	require.Empty(t, problems)
}

// TestFlagsCoverTheBlock: flagTable (schema.go) names every flag of the declaration block (the bits below flagLimit), and the
// block still fits the Flag type (flagLimit is a bit of it).
func TestFlagsCoverTheBlock(t *testing.T) {
	t.Parallel()
	width := int(unsafe.Sizeof(Flag(0))) * 8
	require.NotZero(t, flagLimit, "the flags no longer fit the %d-bit Flag type", width)
	require.LessOrEqual(t, bits.Len64(uint64(flagLimit)), width, "the flags no longer fit the %d-bit Flag type", width)
	var all Flag
	for _, x := range flagTable {
		all |= x.Flag
	}
	require.Equal(t, flagLimit-1, all, "flagTable does not name every flag of the block")
	require.Len(t, flagTable, bits.Len64(uint64(flagLimit))-1)
}
