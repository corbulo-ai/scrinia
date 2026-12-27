package rust

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Cargo's requirement rules (Cargo book, "Specifying Dependencies"), each case from the book's tables: caret
// (the default), tilde, wildcard, exact, comparison and multiple requirements; a prerelease only where a comparator
// names one of its triple.
func TestRequirementMatches(t *testing.T) {
	tests := []struct {
		req     string
		yes, no []string
	}{
		{"1.2.3", []string{"1.2.3", "1.9.0"}, []string{"1.2.2", "2.0.0"}},
		{"^1.2", []string{"1.2.0", "1.99.99"}, []string{"1.1.9", "2.0.0"}},
		{"^1", []string{"1.0.0", "1.9.9"}, []string{"0.9.9", "2.0.0"}},
		{"0.2.3", []string{"0.2.3", "0.2.9"}, []string{"0.3.0", "0.2.2"}},
		{"0.3", []string{"0.3.0", "0.3.1"}, []string{"0.4.0", "0.2.9"}},
		{"^0.0.3", []string{"0.0.3"}, []string{"0.0.4", "0.0.2"}},
		{"^0.0", []string{"0.0.0", "0.0.9"}, []string{"0.1.0"}},
		{"^0", []string{"0.0.0", "0.9.9"}, []string{"1.0.0"}},
		{"~1.2.3", []string{"1.2.3", "1.2.9"}, []string{"1.3.0", "1.2.2"}},
		{"~1.2", []string{"1.2.0", "1.2.9"}, []string{"1.3.0"}},
		{"~1", []string{"1.0.0", "1.9.9"}, []string{"2.0.0"}},
		{"*", []string{"0.0.1", "9.9.9"}, nil},
		{"", []string{"0.0.1", "9.9.9"}, nil},
		{"1.*", []string{"1.0.0", "1.9.0"}, []string{"2.0.0", "0.9.0"}},
		{"1.2.*", []string{"1.2.0", "1.2.9"}, []string{"1.3.0"}},
		{"=1.2.3", []string{"1.2.3"}, []string{"1.2.4"}},
		{"=1.2", []string{"1.2.0", "1.2.7"}, []string{"1.3.0"}},
		{">1.2", []string{"1.3.0"}, []string{"1.2.9"}},
		{">1.2.3", []string{"1.2.4"}, []string{"1.2.3"}},
		{">=1.2.0, <1.5", []string{"1.2.0", "1.4.9"}, []string{"1.5.0", "1.1.0"}},
		{"<=1.2", []string{"1.2.9"}, []string{"1.3.0"}},
		{"<1.2.3", []string{"1.2.2"}, []string{"1.2.3"}},
		{"1.2.3", nil, []string{"1.2.4-alpha"}},
		{">=1.2.3-alpha", []string{"1.2.3-beta", "1.2.3", "1.3.0"}, []string{"1.3.0-alpha", "1.2.3-0"}},
	}
	for _, tt := range tests {
		r, err := parseRequirement(tt.req)
		require.NoError(t, err, tt.req)
		for _, s := range tt.yes {
			v, err := parseSemVersion(s)
			require.NoError(t, err)
			require.True(t, r.matches(v), "%q should admit %s", tt.req, s)
		}
		for _, s := range tt.no {
			v, err := parseSemVersion(s)
			require.NoError(t, err)
			require.False(t, r.matches(v), "%q should not admit %s", tt.req, s)
		}
	}
}

// A requirement Cargo refuses does not read: a fourth part, a word, a number after a wildcard.
func TestRequirementRefused(t *testing.T) {
	for _, s := range []string{"1.2.3.4", "abc", "1.*.3", ">1.*"} {
		_, err := parseRequirement(s)
		require.Error(t, err, s)
	}
}
