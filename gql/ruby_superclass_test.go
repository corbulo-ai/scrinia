package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubyComputedSuperclass: a class may name its superclass by any expression. self is the class whose body it is
// written in, so an inherited method is found there; of any other computed value nothing is guessed; and no file is lost.
func TestRubyComputedSuperclass(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"self.rb": "class Base\n  def helper = 1\n  class Below < self\n    def one = helper\n  end\nend\n",
		"local.rb": "parent = defined?(Known) ? Known : Object\nclass Child < parent\n  def two = other\nend\nclass Child2 < pick(:x)\n  def three = other\nend\n" +
			"class Child3 < Known[7.1]\n  def four = other\nend\n",
		"in_def.rb": "class Outer\n  class << self\n    class Inner < self\n      def five = helper\n    end\n  end\nend\n",
	})
	require.Empty(t, h.Failed)
	var got struct {
		Functions gqlRows[struct {
			Name  string
			Calls gqlRows[struct {
				Callee []struct{ Name string }
			}]
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ functions(synthetic: false) { total rows(first: 100) { name calls: ops(op: [Call]) { total rows { callee { name } } } } } }`, &got)
	calls := map[string][]string{}
	for _, f := range got.Functions.Rows {
		calls[f.Name] = []string{}
		for _, c := range f.Calls.Rows {
			for _, to := range c.Callee {
				calls[f.Name] = append(calls[f.Name], to.Name)
			}
		}
	}
	require.Contains(t, calls, "ruby/program.Child.two")
	require.Contains(t, calls, "ruby/program.Child2.three")
	require.Contains(t, calls, "ruby/program.Child3.four")
	require.Equal(t, []string{"ruby/program.Base.helper"}, calls["ruby/program.Base::Below.one"], "%v", calls)
	require.Empty(t, calls["ruby/program.Child.two"])
	require.Empty(t, calls["ruby/program.Child2.three"])
	require.Empty(t, calls["ruby/program.Child3.four"])
	require.NotContains(t, calls["ruby/program.Outer::Inner.five"], "ruby/program.Base.helper")
}
