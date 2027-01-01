package main

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/verification"
)

// rulesByCallRole are the rules that choose their places by what a library call is to security. This program has no table
// of that, so the graph refuses them (docs/verification/running.md).
var rulesByCallRole = []int{9, 16, 24, 28, 40, 61, 62, 65, 67, 74, 82, 88, 89, 94, 228}

// TestRuleDocuments_areOfTheSchema: every rule file is a document of the schema, and those that need the table of call
// roles are the ones that are said to.
func TestRuleDocuments_areOfTheSchema(t *testing.T) {
	schema, err := gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: gql.SchemaText()})
	require.NoError(t, err)
	rules, err := verification.RuleFiles()
	require.NoError(t, err)
	var byRole []int
	for _, r := range rules {
		doc, errs := gqlparser.LoadQuery(schema, r.Document)
		if len(errs) > 0 {
			t.Errorf("rule %d: %v", r.Number, errs)
			continue
		}
		if usesCallRole(doc) {
			byRole = append(byRole, r.Number)
		}
	}
	slices.Sort(byRole)
	require.Equal(t, rulesByCallRole, byRole)
}

func usesCallRole(doc *ast.QueryDocument) bool {
	var in func(ast.SelectionSet) bool
	in = func(set ast.SelectionSet) bool {
		return slices.ContainsFunc(set, func(s ast.Selection) bool {
			switch s := s.(type) {
			case *ast.Field:
				return s.Name == "callRoles" || s.Arguments.ForName("callRole") != nil || in(s.SelectionSet)
			case *ast.InlineFragment:
				return in(s.SelectionSet)
			}
			return false // the selections of a named fragment are looked at where it is defined
		})
	}
	return slices.ContainsFunc(doc.Operations, func(o *ast.OperationDefinition) bool { return in(o.SelectionSet) }) ||
		slices.ContainsFunc(doc.Fragments, func(f *ast.FragmentDefinition) bool { return in(f.SelectionSet) })
}
