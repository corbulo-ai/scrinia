package pflag

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// TestOracles: every type that states a value has an oracle line read from the library source, whether its default is
// one argument and since which version, and the catalogue assembles.
func TestOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/oracles.txt")
	require.NoError(t, err)
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 4)
		require.Len(t, f, 4, line)
		require.NotEmpty(t, f[3], "%s: an oracle line cites the library lines", f[0])
		want[f[0]] = f[1] + "|" + f[2]
	}
	got := map[string]string{}
	for _, ft := range types {
		def := "copy"
		if ft.bare {
			def = "none"
		}
		got[ft.name] = ft.since + "|" + def
	}
	require.Equal(t, want, got)
	_, err = c.New(Package)
	require.NoError(t, err)
}

// TestArguments: which argument is the name, the default and the last one, per form, from pflag@v1.0.10's signatures
// (int.go:40, 45, 69, 77; count.go:49, 55; time.go:82, 87).
func TestArguments(t *testing.T) {
	type form struct{ name, value, params int } // value -1: no default
	want := map[string]form{
		"Int": {0, 1, 3}, "IntP": {0, 2, 4}, "IntVar": {1, 2, 4}, "IntVarP": {1, 3, 5},
		"Count": {0, -1, 2}, "CountP": {0, -1, 3}, "CountVar": {1, -1, 3}, "CountVarP": {1, -1, 4},
		"Time": {0, 1, 4}, "TimeP": {0, 2, 5}, "TimeVar": {1, 2, 5}, "TimeVarP": {1, 3, 6},
	}
	seen := 0
	for _, e := range Package.Entries {
		w, ok := want[e.Callee.Name]
		if !ok {
			continue
		}
		seen++
		got := form{name: int(e.Wiring[0].Path.Index), value: -1, params: int(e.Summary.Params)}
		for _, f := range e.Summary.Flows {
			got.value = int(f.From.Index)
		}
		require.Equal(t, w, got, e.Callee.String())
	}
	require.Equal(t, 2*len(want), seen, "each as a function and as a FlagSet method")
}

// Every function that returns the address of the flag's variable states that the address is not nil (each allocates
// the variable: pflag@v1.0.10 int.go:82-84, duration.go:79-81, string.go:73-75), and no other states a fact.
func TestReturnedAddressIsNotNil(t *testing.T) {
	notNil := c.Fact{Of: c.Res(0), Measure: c.MeasureValue, Op: c.CompareNe, Lit: &c.Literal{Kind: c.LitNil}}
	returning := map[string]bool{}
	for _, e := range Package.Entries {
		if e.Summary == nil || e.Summary.NResults == 0 {
			if e.Summary != nil {
				require.Empty(t, e.Summary.Facts, e.Callee)
			}
			continue
		}
		require.Equal(t, []c.Fact{notNil}, e.Summary.Facts, e.Callee)
		returning[e.Callee.String()] = true
	}
	for _, name := range []string{"Duration", "IntP", "String"} {
		require.True(t, returning[c.Fn("github.com/spf13/pflag", name).String()], name)
	}
}
