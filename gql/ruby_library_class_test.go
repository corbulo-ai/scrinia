package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubyLibraryClass: in a class of a library's superclass raise ends the way and loop is a loop, as anywhere, unless
// the program defines a method of that name; and a method that one of two library classes gives is not said to be the
// first one's.
func TestRubyLibraryClass(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"a.rb": `module Mark
  def self.a = 1
  def self.b = 1
end
def written = 1
class Page < Outside::Base
  def guarded(q)
    raise Outside::Denied if q
    Mark.a
    raise Outside::Denied
    Mark.b
  end
  def rounds(q)
    loop do
      Mark.a
      next if q
      Mark.b
    end
  end
end
class Own < Outside::Base
  def raise(*) = 1
  def goes_on
    Mark.a
    raise "x"
    Mark.b
  end
end
class One < Outside::Base
  def asks = given
  def runs(x) = system(x)
  def unsure = written
end
class Two < Outside::Base
  include Outside::Mixin
  def asks = given
end
`,
	})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Owner  struct{ Name string }
			Callee []struct{ Name string }
			B, A   struct{ Result string }
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(callee: ["#<Class:Mark>.a", "#<Class:Mark>.b", "given", "system", "written", "Own.raise"]) { total rows { owner { name } callee { name }
		b: then(callee: ["#<Class:Mark>.b"], claim: SomePath, assume: [OutsideReturns]) { result }
		a: then(callee: ["#<Class:Mark>.a"], claim: SomePath, assume: [OutsideReturns]) { result } } } }`, &got)
	after := map[string][2]string{}
	for _, o := range got.Ops.Rows {
		after[o.Owner.Name[len("ruby/program."):]+" "+o.Callee[0].Name] = [2]string{o.A.Result, o.B.Result}
	}
	const a, b = " ruby/program.#<Class:Mark>.a", " ruby/program.#<Class:Mark>.b"
	require.Equal(t, "Refuted", after["Page.guarded"+a][1], "%v", after)
	require.Equal(t, [2]string{"Holds", "Holds"}, after["Page.rounds"+a])
	require.Equal(t, "Holds", after["Page.rounds"+b][0])
	// its own raise returns; that a class outside may override it leaves the way open, never closed
	require.NotEqual(t, "Refuted", after["Own.goes_on"+a][1])
	require.Contains(t, after, "Own.goes_on ruby/program.Own.raise")
	require.Contains(t, after, "One.asks ruby.Outside::Base.given")
	require.Contains(t, after, "Two.asks given")
	require.Contains(t, after, "One.runs ruby.Kernel.system")
	require.Contains(t, after, "One.unsure written")
}
