package gql

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// querySetPlace is what a document of the set writes where a place of the generation asked goes (file:line): the
// place of the first function the first document answers.
const querySetPlace = "__PLACE__"

// The fixed query set (queryset/*.graphql) is the corpus check's documents: one question per root of the interface
// with the overview, the two roots that need a place of the generation, and the hops of the first calls and
// functions. Every document validates against the schema (a place stands in for the placeholder), and together they
// ask every root field of Query.
func TestQuerySet_validatesAndAsksEveryRoot(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("queryset", "*.graphql"))
	require.NoError(t, err)
	sort.Strings(paths)
	require.Len(t, paths, 3, "the set is three documents")
	schema, err := loadSchema()
	require.NoError(t, err)
	asked := map[string]bool{}
	for _, p := range paths {
		text, err := os.ReadFile(p)
		require.NoError(t, err)
		doc, errs := gqlparser.LoadQuery(schema, strings.ReplaceAll(string(text), querySetPlace, "m.go:1"))
		require.Empty(t, errs, "%s does not validate", p)
		require.Len(t, doc.Operations, 1, p)
		require.Equal(t, ast.Query, doc.Operations[0].Operation, p)
		for _, s := range doc.Operations[0].SelectionSet {
			f, ok := s.(*ast.Field)
			require.True(t, ok, "%s: a root selection is a field", p)
			asked[f.Name] = true
		}
	}
	var missing []string
	for _, f := range schema.Query.Fields {
		if !strings.HasPrefix(f.Name, "__") && !asked[f.Name] {
			missing = append(missing, f.Name)
		}
	}
	require.Empty(t, missing, "roots of Query no document of the set asks")
}
