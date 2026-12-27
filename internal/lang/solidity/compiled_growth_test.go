package solidity

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestCompiledWith_growth: the rows and the work (allocations) of a project's build follow what its files state: twice the project is
// about twice of both, not four times. A file is compiled as each input that imports it, once per way, so the rows of a
// project of one way are its files, however they import each other, and a profile that compiles as one before it is one.
func TestCompiledWith_growth(t *testing.T) {
	chain := func(n, back int) map[string]string {
		fs := map[string]string{"foundry.toml": "[profile.default]\nsolc = \"0.8.28\"\n"}
		for i := range n {
			next := i + 1
			if next == n {
				next = back
			}
			text := "pragma solidity ^0.8.0;\n"
			if next >= 0 {
				text += fmt.Sprintf("import {C%d} from \"./F%d.sol\";\n", next, next)
			}
			fs[fmt.Sprintf("src/F%d.sol", i)] = text + fmt.Sprintf("contract C%d {}\n", i)
		}
		return fs
	}
	cases := []struct {
		name  string
		files func(n int) map[string]string
		small int
		rows  func(n int) int
	}{
		{"profiles", func(n int) map[string]string {
			b := strings.Builder{}
			b.WriteString("[profile.default]\nsolc = \"0.8.28\"\n")
			for i := range n {
				fmt.Fprintf(&b, "[profile.p%d]\noptimizer_runs = %d\n", i, i+1)
			}
			fs := chain(20, -1)
			fs["foundry.toml"] = b.String()
			return fs
		}, 100, func(n int) int { return 20 + n }}, // the versions and machines are the default profile's: a row each
		{"profiles that compile each file otherwise", func(n int) map[string]string {
			b := strings.Builder{}
			b.WriteString("[profile.default]\nsolc = \"0.8.28\"\n")
			for i := range n {
				fmt.Fprintf(&b, "[profile.p%d]\nsolc = \"0.8.%d\"\n", i, i%28)
			}
			fs := chain(20, -1)
			fs["foundry.toml"] = b.String()
			return fs
		}, 100, nil},
		{"restrictions", func(n int) map[string]string {
			b := strings.Builder{}
			b.WriteString("[profile.default]\nsolc = \"0.8.28\"\nadditional_compiler_profiles = [{ name = \"ir\", via_ir = true }]\ncompilation_restrictions = [\n")
			fs := map[string]string{}
			for i := range n {
				fmt.Fprintf(&b, "  { paths = \"src/F%d.sol\", via_ir = true },\n", i)
				fs[fmt.Sprintf("src/F%d.sol", i)] = fmt.Sprintf("contract C%d {}\n", i)
			}
			fs["foundry.toml"] = b.String() + "]\n"
			return fs
		}, 2500, func(n int) int { return n }},
		{"import chain", func(n int) map[string]string { return chain(n, -1) }, 1000, func(n int) int { return n }},
		{"import cycle", func(n int) map[string]string { return chain(n, 0) }, 1000, func(n int) int { return n }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			measure := func(n int) (rows int, allocs float64) {
				st, _ := planned(t, c.files(n))
				allocs = testing.AllocsPerRun(1, func() {
					facts, err := st.Modules()
					require.NoError(t, err)
					rows = len(facts.Compiled.File)
				})
				return rows, allocs
			}
			small, workSmall := measure(c.small)
			large, workLarge := measure(2 * c.small)
			t.Logf("%d: %d rows, %.0f allocations; %d: %d rows, %.0f allocations", c.small, small, workSmall, 2*c.small, large, workLarge)
			if c.rows != nil {
				require.Equal(t, c.rows(c.small), small)
				require.Equal(t, c.rows(2*c.small), large)
			}
			require.Less(t, workLarge, 5*workSmall/2, "twice the project takes more than about twice the work")
		})
	}
}
