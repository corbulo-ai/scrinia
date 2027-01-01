package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestLibraryValueOfAClassBelow: what a library hands back as a class of the program may be of any class below it: a call on it may run
// the method of each, and no answer of one of them is whole. Of a class that nothing derives from it is the method of that class. Where the
// language has no classes below a type (a struct of Go, which another only embeds), it is of that type alone.
func TestLibraryValueOfAClassBelow(t *testing.T) {
	t.Parallel()
	both, team, space := []string{"Space.all", "Team.all"}, []string{"Team.all"}, []string{"Space.all"}
	for _, p := range []struct {
		name  string
		hold  func(testing.TB, map[string]string) *heldfixture.Held
		files map[string]string
		want  map[string][]string
	}{
		{"ruby", heldfixture.HoldRuby, map[string]string{"x.gemspec": "1\n", "a.rb": `class Space < ActiveRecord::Base
  def all = 1
end
class Team < Space
  def all = 2
end
def a(i) = Space.find(i).all
def b(i) = Team.find(i).all
`}, map[string][]string{"a.rb:7": both, "a.rb:8": team}},
		{"java", heldfixture.HoldJava, map[string]string{
			"p/Space.java": "package p;\npublic class Space { public int all() { return 1; } }\n",
			"p/Team.java":  "package p;\npublic class Team extends Space { public int all() { return 2; } }\n",
			"p/A.java": `package p;
import java.util.Map;
public class A {
  public int a(Map<String, Space> m) {
    return m.get("x").all();
  }
  public int b(Map<String, Team> m) {
    return m.get("x").all();
  }
}
`}, map[string][]string{"p/A.java:5": both, "p/A.java:8": team}},
		{"java, below a class that isn't held", heldfixture.HoldJava, map[string]string{
			"p/Space.java": "package p;\npublic class Space extends org.vendor.Base { public int all() { return 1; } }\n",
			"p/Team.java":  "package p;\npublic class Team extends Space { public int all() { return 2; } }\n",
			"p/A.java": `package p;
import java.util.Map;
public class A {
  public int a(Map<String, Space> m) {
    return m.get("x").all();
  }
}
`}, map[string][]string{"p/A.java:5": both}},
		{"typescript", heldfixture.Hold, map[string]string{"package.json": `{"name": "x", "version": "1.0.0"}`, "tsconfig.json": `{"compilerOptions": {"target": "es2022", "strict": true}}`, "a.ts": `export class Space { all(): number { return 1 } }
export class Team extends Space { all(): number { return 2 } }
export function a(m: Map<string, Space>) {
  return m.get("x")!.all()
}
export function b(m: Map<string, Team>) {
  return m.get("x")!.all()
}
`}, map[string][]string{"a.ts:4": both, "a.ts:7": team}},
		{"python", heldfixture.Hold, map[string]string{"pyproject.toml": "[project]\nname = \"x\"\nversion = \"1\"\n", "a.py": `class Space:
    def all(self) -> int:
        return 1

class Team(Space):
    def all(self) -> int:
        return 2

def a(m: dict[str, Space]) -> int:
    x: Space = m.pop("x")
    return x.all()

def b(m: dict[str, Team]) -> int:
    x: Team = m.pop("x")
    return x.all()
`}, map[string][]string{"a.py:11": both, "a.py:15": team}},
		{"c++", heldfixture.Hold, map[string]string{"a.cpp": `struct Space { virtual int all() { return 1; } };
struct Team : Space { int all() override { return 2; } };
extern Space *find(int i);
extern Team *team(int i);
int a(int i) { return find(i)->all(); }
int b(int i) { return team(i)->all(); }
`}, map[string][]string{"a.cpp:5": both, "a.cpp:6": team}},
		{"go", heldfixture.Hold, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "a.go": `package m

import "cmp"

type Aller interface{ All() int }

type Space struct{ n int }

func (s Space) All() int { return s.n }

type Team struct{ Space }

func (t Team) All() int { return 2 }

func a() int {
	var x Aller = cmp.Or[Space]()
	return x.All()
}

func b() int {
	var x Aller = cmp.Or[Team]()
	return x.All()
}

func c() int {
	x := cmp.Or[Aller]()
	return x.All()
}
`}, map[string][]string{"a.go:17": space, "a.go:22": team, "a.go:27": both}},
	} {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			h := p.hold(t, p.files)
			require.Empty(t, h.Failed)
			var got struct {
				Ops gqlRows[struct {
					Place          string
					Callee         []struct{ Name string }
					CalleeComplete bool
				}]
			}
			askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(op: [Call, OpaqueCall]) { total rows(first: 300) { place callee { name } calleeComplete } } }`, &got)
			calls := map[string][]string{}
			for _, o := range got.Ops.Rows {
				for _, c := range o.Callee {
					n, _, _ := strings.Cut(strings.ReplaceAll(c.Name, "::", "."), "(")
					if parts := strings.FieldsFunc(n, func(r rune) bool { return r == '.' || r == '/' }); len(parts) > 1 && strings.EqualFold(parts[len(parts)-1], "all") {
						calls[o.Place] = append(calls[o.Place], parts[len(parts)-2]+".all")
					}
				}
				slices.Sort(calls[o.Place])
				t.Log(o.Place, calls[o.Place], o.CalleeComplete)
			}
			for at, want := range p.want {
				assert.Equal(t, want, calls[at], at)
			}
		})
	}
}
