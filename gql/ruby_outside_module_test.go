package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubyModuleOutside: a class written below a module that no file defines is the program's, and a constant below a
// module that the program only opens is the library's by its path, unless a library ancestor may give it.
func TestRubyModuleOutside(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"worker.rb": "class Deep::Worker\n  def self.go = 1\nend\n",
		"patch.rb":  "module ActiveRecord\n  module Patch\n  end\nend\n",
		"model.rb":  "class Item < ActiveRecord::Base\nend\nclass Sub < Outside\nend\n",
		"use.rb":    "def one = Deep::Worker.go\ndef two = Item.find_by(id: 1)\ndef three = Sub::Part.make\n",
	})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Op     string
			Owner  struct{ Name string }
			Callee []struct{ Name string }
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(in: "use.rb", op: [Call, OpaqueCall]) { total rows { op owner { name } callee { name } } } }`, &got)
	calls := map[string][]string{}
	for _, o := range got.Ops.Rows {
		for _, c := range o.Callee {
			calls[o.Owner.Name] = append(calls[o.Owner.Name], o.Op+" "+c.Name)
		}
	}
	require.Equal(t, map[string][]string{
		"ruby/program.Object#one":   {"Call ruby/program.#<Class:Deep::Worker>.go"},
		"ruby/program.Object#two":   {"Call ruby.#<Class:ActiveRecord::Base>.find_by"},
		"ruby/program.Object#three": {"OpaqueCall make"},
	}, calls)
}
