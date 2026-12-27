package solidity

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// The names a contract's bodies resolve (a contract by name, the functions of an owner's name, a member type) read
// the file's header index, built once per file: the header facts read grow linearly with the file, where each name
// scanned every contract, function or type of the file (counted work, never time).
func TestHeaderLookupsGrowLinearly(t *testing.T) {
	t.Parallel()
	work := func(n int) int {
		h := &header{}
		for i := range n {
			c := fmt.Sprintf("C%d", i)
			h.Contracts = append(h.Contracts, contractFact{Name: c})
			h.Funcs = append(h.Funcs, funcFact{Owner: c, Name: "f"}, funcFact{Owner: c, Name: "f"}, funcFact{Owner: c, Name: "g"})
			h.Types = append(h.Types, typeFact{Owner: c, Name: "S"})
		}
		p := &plan{headers: []*header{h}}
		for i := range n {
			c := fmt.Sprintf("C%d", i)
			require.Equal(t, &h.Contracts[i], p.contractOf(ckey{0, c}))
			fs := p.funcsOf(0, c, "f")
			require.Len(t, fs, 2)
			require.Same(t, &h.Funcs[3*i], fs[0])
			require.Same(t, &h.Types[i], p.typeOfName(0, c, "S"))
			require.Nil(t, p.typeOfName(0, c, "absent"))
		}
		require.Nil(t, p.contractOf(ckey{0, "absent"}))
		return int(p.headerReads.Load())
	}
	for _, n := range []int{32, 64} {
		require.LessOrEqual(t, float64(work(2*n)), 2.2*float64(work(n)), "header facts read at %d vs %d contracts", 2*n, n)
	}
}
