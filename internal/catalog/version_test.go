package catalog

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// versionedRule is a summary rule of example.com/lib#F read from versions min..max of module (none when min is "").
func versionedRule(module, lo, hi string, results uint8) Entry {
	e := Entry{Callee: Fn("example.com/lib", "F"), Source: "lib source " + lo, Summary: &Summary{NResults: results}}
	if lo != "" {
		e.Module, e.Versions = module, Versions{Min: lo, Max: hi}
	}
	return e
}

// derivedRule is a summary of example.com/lib#F derived from the library code a run read, at version ver of module.
func derivedRule(module, ver string, results uint8) Entry {
	e := versionedRule(module, ver, ver, results)
	e.Basis = model.BasisDerived
	return e
}

// A callee may have several rule sets for different version ranges: a lookup takes the set whose range holds the
// version the repository requires. A version no set covers takes the nearest set of its major line, said in the
// answer (Assumed); with no set of that major line it is a typed miss, as it is when sets of several modules hold
// the version. A lookup that states no version takes the callee's one set, assumed, and cannot choose between
// several.
func TestLookupAtVersion(t *testing.T) {
	t.Parallel()
	const mod = "example.com/lib"
	label := Entry{Callee: Fn("example.com/lib", "F"), Source: "hand", Labels: []model.LabelKind{model.LabelLog}}
	two := []Entry{versionedRule(mod, "v1.0.0", "v1.4.2", 1), versionedRule(mod, "v2.0.0", "v2.3.0", 2), label}
	one := []Entry{versionedRule(mod, "v1.0.0", "v1.4.2", 1), label}
	// a fork published under the same package path: its own module's set overlaps the library's
	twoModules := []Entry{versionedRule(mod, "v1.0.0", "v1.4.2", 1), versionedRule("example.com/fork", "v1.2.0", "v1.5.0", 2), label}
	// two ranges of one major line: what both say of the versions between them is taken, what one says alone is not
	gap := []Entry{versionedRule(mod, "v1.0.0", "v1.4.2", 1), versionedRule(mod, "v1.8.0", "v1.9.0", 1), label}
	apart := []Entry{versionedRule(mod, "v1.0.0", "v1.4.2", 1), versionedRule(mod, "v1.8.0", "v1.9.0", 2), label}
	tests := []struct {
		name     string
		rules    []Entry
		required string
		results  []uint8    // NResults of the summaries returned, in order
		labels   int        // rules stating no version returned
		missing  []Versions // the miss's sets; nil: no miss
		assumed  *AssumedSet
	}{
		{name: "the first set's first version", rules: two, required: "v1.0.0", results: []uint8{1}, labels: 1},
		{name: "inside the first set", rules: two, required: "v1.3.9", results: []uint8{1}, labels: 1},
		{name: "the second set's last version", rules: two, required: "v2.3.0", results: []uint8{2}, labels: 1},
		{name: "between the sets: the nearest set of its major line, assumed", rules: two, required: "v1.9.0", results: []uint8{1}, labels: 1,
			assumed: &AssumedSet{Read: Versions{"v1.0.0", "v1.4.2"}, Required: "v1.9.0"}},
		{name: "between two sets of its major line that say the same: assumed", rules: gap, required: "v1.6.0", results: []uint8{1}, labels: 1,
			assumed: &AssumedSet{Read: Versions{"v1.0.0", "v1.4.2"}, Required: "v1.6.0"}},
		{name: "between two sets of its major line that differ: a miss", rules: apart, required: "v1.6.0", labels: 1,
			missing: []Versions{{"v1.0.0", "v1.4.2"}, {"v1.8.0", "v1.9.0"}}},
		{name: "above two sets of its major line that differ: the nearest, assumed", rules: apart, required: "v1.9.5", results: []uint8{2}, labels: 1,
			assumed: &AssumedSet{Read: Versions{"v1.8.0", "v1.9.0"}, Required: "v1.9.5"}},
		{name: "below a set of its major line: that set, assumed", rules: []Entry{versionedRule(mod, "v2.1.0", "v2.3.0", 2), label}, required: "v2.0.5",
			results: []uint8{2}, labels: 1, assumed: &AssumedSet{Read: Versions{"v2.1.0", "v2.3.0"}, Required: "v2.0.5"}},
		{name: "above every set", rules: two, required: "v3.0.0", labels: 1, missing: []Versions{{"v1.0.0", "v1.4.2"}, {"v2.0.0", "v2.3.0"}}},
		{name: "a version of another prefix asked of the sets", rules: two, required: "r1.25.7", labels: 1,
			missing: []Versions{{"v1.0.0", "v1.4.2"}, {"v2.0.0", "v2.3.0"}}},
		{name: "no version stated, two sets: cannot choose", rules: two, labels: 1, missing: []Versions{{"v1.0.0", "v1.4.2"}, {"v2.0.0", "v2.3.0"}}},
		{name: "no version stated, one set: that set, assumed", rules: one, results: []uint8{1}, labels: 1,
			assumed: &AssumedSet{Read: Versions{"v1.0.0", "v1.4.2"}}},
		{name: "no version stated, one standard library set: the toolchain's, not assumed",
			rules: []Entry{versionedRule(StandardModule, "go1.25.7", "go1.25.7", 1), label}, results: []uint8{1}, labels: 1},
		{name: "no version stated, one set of summaries derived from the code read: not assumed",
			rules: []Entry{derivedRule("checkout", "9f3a", 1), label}, results: []uint8{1}, labels: 1},
		{name: "sets of two modules hold the version: cannot choose", rules: twoModules, required: "v1.3.0", labels: 1,
			missing: []Versions{{"v1.2.0", "v1.5.0"}, {"v1.0.0", "v1.4.2"}}},
		{name: "sets of two modules, one holds the version: that set", rules: twoModules, required: "v1.1.0", results: []uint8{1}, labels: 1},
		{name: "one set, a version of its major line outside it: assumed", rules: one, required: "v1.5.0", results: []uint8{1}, labels: 1,
			assumed: &AssumedSet{Read: Versions{"v1.0.0", "v1.4.2"}, Required: "v1.5.0"}},
		{name: "one set, another major line", rules: one, required: "v2.0.0", labels: 1, missing: []Versions{{"v1.0.0", "v1.4.2"}}},
		{name: "rules that state no version hold for every version", rules: []Entry{versionedRule("", "", "", 3)}, required: "v9.9.9",
			results: []uint8{3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			kind := PackageHand
			for _, e := range tt.rules {
				if e.Basis == model.BasisDerived {
					kind = PackageSummary // a library summary's rules are of a summary package
				}
			}
			c, err := New(&Package{ID: 7, Name: "lib", Kind: kind, Entries: append([]Entry(nil), tt.rules...)})
			require.NoError(t, err)
			got := c.LookupAt(Fn("example.com/lib", "F"), tt.required)
			var results []uint8
			labels := 0
			for _, e := range got.Entries {
				if e.Summary != nil {
					results = append(results, e.Summary.NResults)
				} else {
					labels++
				}
			}
			require.Equal(t, tt.results, results)
			require.Equal(t, tt.labels, labels)
			require.Equal(t, tt.assumed, got.Assumed)
			if tt.missing == nil {
				require.Nil(t, got.Missing)
				return
			}
			require.NotNil(t, got.Missing)
			require.Equal(t, NoRuleSet{Callee: Fn("example.com/lib", "F"), Required: tt.required, Sets: tt.missing}, *got.Missing)
			if tt.required == "" {
				require.Equal(t, got.Entries, c.Lookup(Fn("example.com/lib", "F")), "Lookup is the lookup that states no version")
			}
		})
	}
}

// Versions order by their numbers, a pre-release before its release; a version of another prefix is not held.
func TestVersionOrder(t *testing.T) {
	t.Parallel()
	ascending := []string{"v0.0.0-20190104112650-6373f11b6efe", "v0.38.23", "v1.0.0-alpha", "v1.0.0-alpha.1", "v1.0.0-beta.2", "v1.0.0-beta.11",
		"v1.0.0-rc.1", "v1.0.0", "v1.2.0", "v1.10.0", "v2.0.0-beta.8", "v2.9.2-0.20260331174317-a78e92ec038e", "v2.9.2"}
	for i := range ascending {
		for j := range ascending {
			order, ok := CompareVersions(ascending[i], ascending[j])
			require.True(t, ok)
			want := 0
			if i != j {
				want = cmp(i < j)
			}
			require.Equal(t, want, order, "%s against %s", ascending[i], ascending[j])
		}
	}
	for a, b := range map[string]string{"v1.2": "v1.2.0", "v1.2.0+incompatible": "v1.2.0", "r1.21rc2": "r1.21-rc2"} {
		order, ok := CompareVersions(a, b)
		require.True(t, ok && order == 0, "%s and %s are one version", a, b)
	}
	order, ok := CompareVersions("r1.21rc2", "r1.21")
	require.True(t, ok && order < 0, "a pre-release written without a dash is before its release")
	for _, bad := range []string{"", "v", "1..2", "v1.", "v1.2-", "v1.2 ", "v1.2.x"} {
		require.False(t, ValidVersion(bad), "%q", bad)
	}
	_, ok = CompareVersions("v1.2.0", "r1.2.0")
	require.False(t, ok, "versions of different prefixes are not ordered")
	require.False(t, Versions{Min: "v1.0.0", Max: "v2.0.0"}.Holds("r1.5"))
}

// Two rule sets of one callee and one module must not share a version; sets of different modules, and one set
// stated by several rules, are fine. A rule that states no version overrides a ported versioned one as before.
func TestRuleSetsMustNotOverlap(t *testing.T) {
	t.Parallel()
	const mod = "example.com/lib"
	tests := []struct {
		name  string
		rules []Entry
		want  error
	}{
		{name: "disjoint", rules: []Entry{versionedRule(mod, "v1.0.0", "v1.4.2", 1), versionedRule(mod, "v1.4.3", "v2.0.0", 2)}},
		{name: "sharing an end", rules: []Entry{versionedRule(mod, "v1.0.0", "v1.4.2", 1), versionedRule(mod, "v1.4.2", "v2.0.0", 2)}, want: ErrOverlap},
		{name: "one inside the other", rules: []Entry{versionedRule(mod, "v1.0.0", "v3.0.0", 1), versionedRule(mod, "v1.4.2", "v2.0.0", 2)}, want: ErrOverlap},
		{name: "the same range of another module", rules: []Entry{versionedRule(mod, "v1.0.0", "v1.4.2", 1), versionedRule(mod+"/v2", "v1.0.0", "v1.4.2", 2)}},
		{name: "one set stating its summary twice", rules: []Entry{versionedRule(mod, "v1.0.0", "v1.4.2", 1), versionedRule(mod, "v1.0.0", "v1.4.2", 2)},
			want: ErrDuplicate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := New(&Package{ID: 7, Name: "lib", Entries: tt.rules})
			if tt.want == nil {
				require.NoError(t, err)
				return
			}
			require.True(t, errors.Is(err, tt.want), "%v", err)
		})
	}
	// A hand rule stating no version keeps its summary over a ported versioned one, recorded as a conflict.
	hand := &Package{ID: 7, Name: "hand", Entries: []Entry{versionedRule("", "", "", 9)}}
	ported := &Package{ID: 8, Name: "ported", Kind: PackagePorted, Entries: []Entry{versionedRule(mod, "v1.0.0", "v1.4.2", 1)}}
	c, err := New(ported, hand)
	require.NoError(t, err)
	require.Len(t, c.Conflicts, 1)
	var kept []uint8
	for _, e := range c.Lookup(Fn("example.com/lib", "F")) {
		if e.Summary != nil {
			kept = append(kept, e.Summary.NResults)
		}
	}
	require.Equal(t, []uint8{9}, kept)
}

// A rule's version range is part of its content: a changed range changes the callee's digest.
func TestDigestCoversVersions(t *testing.T) {
	t.Parallel()
	digest := func(hi string) model.KeyHash {
		c, err := New(&Package{ID: 7, Name: "lib", Entries: []Entry{versionedRule("example.com/lib", "v1.0.0", hi, 1)}})
		require.NoError(t, err)
		return c.Digest(Key("example.com/lib#F"))
	}
	require.NotEqual(t, digest("v1.4.2"), digest("v1.4.3"))
}

// TestVersion_commit: a commit is a version equal to itself, and in no order with another version.
func TestVersion_commit(t *testing.T) {
	const a, b = "cab19933c33c2ad1d4c7a84864a3601dddfd16f3", "1111111111111111111111111111111111111111"
	require.True(t, ValidVersion(a))
	order, ok := CompareVersions(a, a)
	require.True(t, ok)
	require.Zero(t, order)
	for _, other := range []string{b, "1.2.3"} {
		_, ok = CompareVersions(a, other)
		require.False(t, ok, other)
		_, ok = CompareVersions(other, a)
		require.False(t, ok, other)
	}
}
