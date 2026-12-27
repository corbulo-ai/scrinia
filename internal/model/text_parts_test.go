package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestFormatPieces: the constant fragments around a format's value parts, each read from its syntax's grammar (Go's
// fmt verbs; the Rust Standard Library's std::fmt "Syntax"), and the places no part's place is stated.
func TestFormatPieces(t *testing.T) {
	for _, tc := range []struct {
		name   string
		role   EffectRole
		format string
		want   []string // nil: not plain
	}{
		{"verbs", EffectFormat, "%s/orders/%d", []string{"", "/orders/", ""}},
		{"verbs percent", EffectFormat, "100%% of %v", []string{"100% of ", ""}},
		{"verbs explicit index", EffectFormat, "%[2]d", nil},
		{"verbs star width", EffectFormat, "%*d", nil},
		{"verbs braces are text", EffectFormat, "{}/items", []string{"{}/items"}},
		{"braces implicit", EffectFormatBraces, "{}/items/{}", []string{"", "/items/", ""}},
		{"braces specs", EffectFormatBraces, "{:?} {0:>8} {name:#x} {:.3}", []string{"", " ", " ", " ", ""}},
		{"braces escaped", EffectFormatBraces, "{{literal}} {}", []string{"{literal} ", ""}},
		{"braces percent is text", EffectFormatBraces, "%s {}", []string{"%s ", ""}},
		{"braces no placeholder", EffectFormatBraces, "plain", []string{"plain"}},
		{"braces fill is no parameter", EffectFormatBraces, "{:*^9} {:$<4}", []string{"", " ", ""}},
		{"braces width from an argument", EffectFormatBraces, "{v:>w$}", nil},
		{"braces width from an index", EffectFormatBraces, "{:1$}", nil},
		{"braces precision from an argument", EffectFormatBraces, "{:.*}", nil},
		{"braces unmatched close", EffectFormatBraces, "a}b", nil},
		{"braces unclosed", EffectFormatBraces, "a{b", nil},
		{"braces bad argument", EffectFormatBraces, "{a-b}", nil},
		{"no format role", EffectURL, "{}", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := FormatPieces(tc.role, tc.format)
			if tc.want == nil {
				require.False(t, ok, "%q: %q", tc.format, got)
				return
			}
			require.True(t, ok)
			require.Equal(t, tc.want, got)
		})
	}
}

// TestBraceArguments: per placeholder its argument as written, the same parse as FormatPieces's.
func TestBraceArguments(t *testing.T) {
	args, ok := BraceArguments("{}-{1}-{ name }-{x:?}-{{}}")
	require.True(t, ok)
	require.Equal(t, []string{"", "1", "name", "x"}, args)
	_, ok = BraceArguments("{:w$}")
	require.False(t, ok)
	pieces, ok := FormatPieces(EffectFormatBraces, "{}-{1}-{ name }-{x:?}-{{}}")
	require.True(t, ok)
	require.Len(t, pieces, len(args)+1)
}

// TestFormatLead: the constant text every string a format makes starts with.
func TestFormatLead(t *testing.T) {
	for _, tc := range []struct {
		role   EffectRole
		format string
		want   string
		ok     bool
	}{
		{EffectFormat, "SELECT * FROM %s", "SELECT * FROM ", true},
		{EffectFormat, "no verbs", "no verbs", true},
		{EffectFormatBraces, "DELETE FROM {} WHERE", "DELETE FROM ", true},
		{EffectFormatBraces, "a {{b}}", "a ", true},
		{EffectURL, "x", "", false},
	} {
		got, ok := FormatLead(tc.role, tc.format)
		require.Equal(t, tc.ok, ok, tc.format)
		require.Equal(t, tc.want, got, tc.format)
	}
}
