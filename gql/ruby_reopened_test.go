package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubyReopened: a library's class that the program opens to add methods keeps the library's, for the classes that
// derive from it too; a class of the program's own has none of a library's.
func TestRubyReopened(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"patch.rb": "class ActiveRecord::Base\n  def self.added = 1\nend\nclass String\n  def shout = upcase\nend\nclass Plain\nend\n",
		"use.rb": "class Item < ActiveRecord::Base\nend\ndef one = Item.where(id: 1)\ndef two = Item.added\ndef three = Plain.where(id: 1)\n" +
			"def four = ActiveRecord::Base.transaction { 1 }\n",
	})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Op     string
			Owner  struct{ Name string }
			Callee []struct{ Name string }
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(op: [Call, OpaqueCall]) { total rows { op owner { name } callee { name } } } }`, &got)
	calls := map[string][]string{}
	for _, o := range got.Ops.Rows {
		for _, c := range o.Callee {
			calls[o.Owner.Name] = append(calls[o.Owner.Name], o.Op+" "+c.Name)
		}
	}
	for owner, callee := range map[string]string{
		"Object#one":   "Call ruby.#<Class:ActiveRecord::Base>.where",
		"Object#two":   "Call ruby/program.#<Class:ActiveRecord::Base>.added",
		"Object#three": "OpaqueCall where",
		"Object#four":  "Call ruby.#<Class:ActiveRecord::Base>.transaction",
		"String.shout": "Call ruby.String.upcase",
	} {
		require.Equal(t, []string{callee}, calls["ruby/program."+owner], owner)
	}
}
