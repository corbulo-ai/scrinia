package gql

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/ast"
)

// countFields is the number of field names in spec ("a b { c d }" has 4).
func countFields(spec string) int {
	n := 0
	for _, tok := range strings.Fields(strings.NewReplacer("{", " { ", "}", " } ").Replace(spec)) {
		if tok != "{" && tok != "}" {
			n++
		}
	}
	return n
}

func countSelected(fs []*ast.Field) int {
	n := len(fs)
	for _, f := range fs {
		for _, s := range f.SelectionSet {
			n += countSelected([]*ast.Field{s.(*ast.Field)})
		}
	}
	return n
}

// TestTextDefaults_nameDeclaredFields: every spec of textDefaults names only fields its type declares, so none is
// dropped as undeclared.
func TestTextDefaults_nameDeclaredFields(t *testing.T) {
	t.Parallel()
	schema, err := loadSchema()
	require.NoError(t, err)
	e := &Engine{schema: schema}
	for name, spec := range textDefaults {
		def := schema.Types[name]
		require.NotNil(t, def, "textDefaults names type %s, which the schema does not declare", name)
		require.Equal(t, countFields(spec), countSelected(e.defaultFields(spec, def)), "%s: %q", name, spec)
	}
}

// TestPageDefaults_everyList: every type named …List takes the page defaults it declares, without failing on the
// ones it does not (PathStepList has total and rows only; asking a path's rows in text crashed the reader).
func TestPageDefaults_everyList(t *testing.T) {
	t.Parallel()
	schema, err := loadSchema()
	require.NoError(t, err)
	e := &Engine{schema: schema}
	for name, def := range schema.Types {
		if !strings.HasSuffix(name, "List") || def.Kind != ast.Object {
			continue
		}
		for _, f := range e.defaultFields(pageDefaults, def) {
			require.NotNil(t, f.Definition, "%s.%s", name, f.Name)
		}
	}
	got := e.defaultFields(pageDefaults, schema.Types["PathStepList"])
	require.Len(t, got, 1)
	require.Equal(t, "total", got[0].Name)
}
