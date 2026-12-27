package datadoc

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestActionRefs: what a workflow's text names, and whether it is one name and nothing else. A name in a text of the
// expression, and a member called env of something else, name nothing; the end of an expression inside such a text ends none.
func TestActionRefs(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]struct {
		names       []string
		whole, open bool
	}{
		"plain":                              {},
		"${{ env.A }}":                       {names: []string{"A"}, whole: true},
		"${{ secrets['A-B'] }}":              {names: []string{"secrets/A-B"}, whole: true},
		"${{ env.A }}/${{ secrets.B }}":      {names: []string{"A", "secrets/B"}},
		"${{ env.A }}-${{ github.sha }}":     {names: []string{"A"}, open: true},
		"${{ secrets.A || secrets.B }}":      {names: []string{"secrets/A", "secrets/B"}, open: true},
		"${{ format('{0}', secrets.A) }}":    {names: []string{"secrets/A"}, open: true},
		"${{ 'secrets.A' }}":                 {open: true},
		"${{ '}}' }}${{ env.A }}":            {names: []string{"A"}, open: true},
		"${{ github.event.env.A }}":          {open: true},
		"${{ matrix.env.A }}":                {open: true},
		"${{ toJSON(secrets) }}":             {open: true},
		"${{ secrets.A == 'x' && env.B }}":   {names: []string{"secrets/A", "B"}, open: true},
		"${{ secrets.A":                      {open: true},
		"${{ env.A }} ${{ inputs.a.b['c']}}": {names: []string{"A"}, open: true},
	} {
		refs, whole, open := actionRefs(text, 0)
		var names []string
		for _, r := range refs {
			names = append(names, r.Name)
		}
		require.Equal(t, want.names, names, text)
		require.Equal(t, [2]bool{want.whole, want.open}, [2]bool{whole, open}, text)
	}
}

// TestCondition: only a false, with its marks or without, is a value; everything else is open, with what it names.
func TestCondition(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]model.DataValue{"false": model.ValueLiteral, "${{ false }}": model.ValueLiteral, "true": model.ValueOpen,
		"${{ false }} || x": model.ValueOpen, "always()": model.ValueOpen, "env.A == 'false'": model.ValueOpen} {
		_, got, refs := condition(text, 0)
		require.Equal(t, want, got, text)
		require.Equal(t, text == "env.A == 'false'", len(refs) == 1, text)
	}
}

// TestNamesIn: the variables a text that is not stored refers to, HOST alone being one its file sets. What stands behind a dollar without
// braces may be the end of a password, and a brace that names nothing or does not end is a part of the text: neither is a name.
func TestNamesIn(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]struct {
		names []string
		whole bool
	}{
		"plain":              {},
		"$OTHER":             {names: []string{"OTHER"}, whole: true},
		"${OTHER}":           {names: []string{"OTHER"}, whole: true},
		"pa$sword":           {},
		"$pa$sword":          {},
		"x$HOST/y":           {names: []string{"HOST"}},
		"${A}${B}":           {names: []string{"A", "B"}},
		"${A:-a default}":    {names: []string{"A"}},
		"${A?no}/$HOST":      {names: []string{"A", "HOST"}},
		"$$A":                {},
		"pa${sword":          {},
		"${pa ss}":           {},
		"${}$":               {},
		"$1${HOST}":          {names: []string{"HOST"}},
		"$HOST-${secret{A}}": {names: []string{"HOST"}},
	} {
		names, whole := namesIn(text, func(name string) bool { return name == "HOST" })
		require.Equal(t, want.names, names, text)
		require.Equal(t, want.whole, whole, text)
	}
}
