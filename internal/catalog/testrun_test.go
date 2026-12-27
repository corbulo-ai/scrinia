package catalog

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

func TestTestChoice_names(t *testing.T) {
	t.Parallel()
	all := []string{"TestOne", "TestOneMore", "TestTwo", "TestMain", "FuzzOne", "ExampleOne", "BenchmarkOne"}
	role := map[byte]model.CallableRole{'T': model.RoleTestEntry, 'F': model.RoleFuzz, 'E': model.RoleExample, 'B': model.RoleBenchmark}
	for _, c := range []struct {
		names, skips, benchmarks string
		want                     []string
	}{
		{"", "", "", all[:6]},
		{"^TestOne$", "", "", []string{"TestOne", "TestMain"}},
		{"One", "", "", []string{"TestOne", "TestOneMore", "TestMain", "FuzzOne", "ExampleOne"}},
		{"TestOne$/sub|TestTwo", "", "", []string{"TestOne", "TestTwo", "TestMain"}},
		{"Test(One|Two)$", "", "", []string{"TestOne", "TestTwo", "TestMain"}},
		{"Test[|/T]wo", "", "", []string{"TestTwo", "TestMain"}},
		{"", "TestOne", "", []string{"TestTwo", "TestMain", "FuzzOne", "ExampleOne"}},
		{"", "TestOne/sub", "", all[:6]},
		{NoTest, "", ".", []string{"TestMain", "BenchmarkOne"}},
	} {
		choice, err := NewTestChoice(c.names, c.skips, c.benchmarks, nil, nil)
		require.NoError(t, err)
		var got []string
		for _, n := range all {
			if runs, output := choice.Runs("example.com/m/a."+n, role[n[0]]); runs {
				require.Equal(t, n[0] == 'E', output)
				got = append(got, n)
			}
		}
		require.Equal(t, c.want, got, "%+v", c)
	}
	_, err := NewTestChoice("Test(", "", "", nil, nil)
	require.Error(t, err)
}

func TestTestChoice_built(t *testing.T) {
	t.Parallel()
	is := func(n string) BuildCondition { return BuildCondition{Op: model.CondAtom, Name: n} }
	not := func(b BuildCondition) BuildCondition {
		return BuildCondition{Op: model.CondNot, Of: []BuildCondition{b}}
	}
	and := func(of ...BuildCondition) BuildCondition { return BuildCondition{Op: model.CondAnd, Of: of} }
	or := func(of ...BuildCondition) BuildCondition { return BuildCondition{Op: model.CondOr, Of: of} }
	host := []string{"system", "tool1.*"}
	c, err := NewTestChoice("", "", "", []string{"ledger"}, host)
	require.NoError(t, err)
	for i, row := range []struct {
		when BuildCondition
		want string
	}{
		{is("ledger"), "yes"}, {not(is("ledger")), "no"}, {is("other"), "no"}, {not(is("other")), "yes"}, {is("system"), "open"}, {not(is("system")), "open"},
		{and(not(is("system")), is("other")), "no"}, {or(is("system"), is("ledger")), "yes"}, {and(is("system"), is("ledger")), "open"},
		{or(is("system"), is("other")), "open"}, {and(is("tool1.21"), not(is("ledger"))), "no"}, {is("tool1.21"), "open"},
		{and(is("ledger"), not(is("mock"))), "yes"}, {or(is("a"), is("b")), "no"}, {BuildCondition{Op: model.CondTrue}, "yes"}, {BuildCondition{}, "open"},
	} {
		built, known := c.Built(&row.when)
		require.Equal(t, row.want, map[[2]bool]string{{true, true}: "yes", {false, true}: "no", {false, false}: "open"}[[2]bool{built, known}], "%d", i)
	}
	c, err = NewTestChoice("", "", "", []string{"ledger", OpenTag}, host)
	require.NoError(t, err)
	other := is("other")
	_, known := c.Built(&other)
	require.False(t, known, "a variable may set it")
}

func TestPackageTestForm_matches(t *testing.T) {
	t.Parallel()
	f := &PackageTestForm{Wildcard: "...", Left: []string{"testdata", "vendor"}}
	dirs := []string{".", "a", "a/b", "a/testdata/x", "ab", "vendor/x", "_c", ".d", "x/a"}
	for pattern, want := range map[string][]string{
		"...": {".", "a", "a/b", "ab", "x/a"}, "a/...": {"a", "a/b"}, "a...": {"a", "a/b", "ab"}, "a": {"a"}, ".": {"."},
		"a/testdata/x": {"a/testdata/x"}, "a/testdata/...": {"a/testdata/x"}, ".../a": {"x/a"}, "vendor/...": {"vendor/x"},
	} {
		_, is := f.Matches(pattern)
		require.Equal(t, want, slices.DeleteFunc(slices.Clone(dirs), func(d string) bool { return !is(d) }), pattern)
	}
}
