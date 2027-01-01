package gql_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const expressPackage = `{"name":"m","dependencies":{"express":"^4.18.0"}}`

// TestOriginKeys_everyName: a value taken out of a body seven names deep says all seven, a name that follows itself is said twice, and where a
// loop takes names out without end, the key says so.
func TestOriginKeys_everyName(t *testing.T) {
	t.Parallel()
	got := keysOf(t, "typescript", map[string]string{"package.json": expressPackage, "m.ts": `import express from "express";
function sink(x: unknown) {}
const app = express();
app.post("/a", (req, res) => {
  sink(req.body.a.b.c.d.e);
  sink(req.body.a.b.c.d.e.f.g);
  sink(req.body.a.a);
  let node = req.body.tree;
  while (node.more) { node = node.child; }
  sink(node.id);
});
`})
	require.Equal(t, map[string][]string{
		"sink(req.body.a.b.c.d.e);":     {"a.b.c.d.e"},
		"sink(req.body.a.b.c.d.e.f.g);": {"a.b.c.d.e.f.g"},
		"sink(req.body.a.a);":           {"a.a"},
		"sink(node.id);":                {"tree.child.id", "tree.child.….id", "tree.id"},
	}, got)
}

// TestLookedUpTwice_howeverFar: a name is followed through a hundred locals, and through ten helpers that hand it back; and what a function looks
// up is known through ten functions that hand the name on.
func TestLookedUpTwice_howeverFar(t *testing.T) {
	t.Parallel()
	const far = 100
	var locals, back, on strings.Builder
	for i := 1; i <= far; i++ {
		fmt.Fprintf(&locals, "  const v%d = v%d + \"\";\n", i, i-1)
	}
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&back, "  def part%d\n    part%d\n  end\n", i, i-1)
		fmt.Fprintf(&on, "function pass%d(x: unknown) { return pass%d(x); }\n", i, i-1)
	}
	for name, tt := range map[string]struct{ src, row string }{
		"locals": {`app.get("/a/:id", (req, res) => {
  const v0 = req.query.other as string;
` + locals.String() + fmt.Sprintf("  findProject(v%d);\n", far) + `  res.json(findProject(req.params.id));
});
`, fmt.Sprintf("findProject(v%d); [other] in front 0 of 1: res.json(findProject(req.params.id)); [id]", far)},
		"functions that hand it on": {"function pass0(x: unknown) { return findProject(x); }\n" + on.String() + `app.get("/a/:id", (req, res) => {
  pass10(req.query.other);
  res.json(findProject(req.params.id));
});
`, "pass10(req.query.other); [other] in front 0 of 1: res.json(findProject(req.params.id)); [id]"},
		"functions that call each other": {`function even(x: unknown, n: number): unknown { return n > 9 ? findProject(x) : odd(x, n + 1); }
function odd(x: unknown, n: number): unknown { return even(x, n + 1); }
app.get("/a/:id", (req, res) => {
  odd(req.query.other, 0);
  res.json(findProject(req.params.id));
});
`, "odd(req.query.other, 0); [other] in front 0 of 1: res.json(findProject(req.params.id)); [id]"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rows, _ := twiceIn(t, "typescript", map[string]string{"package.json": expressPackage, "m.ts": `import express from "express";
function findProject(id: unknown) { return { id }; }
const app = express();
` + tt.src})
			require.Equal(t, []string{tt.row}, rows)
		})
	}
	t.Run("helpers that hand it back", func(t *testing.T) {
		t.Parallel()
		rows, _ := twiceIn(t, "ruby", map[string]string{
			"Gemfile":      "source 'https://rubygems.org'\ngem 'grape'\n",
			"Gemfile.lock": "GEM\n  remote: https://rubygems.org/\n  specs:\n    grape (2.0.0)\n\nPLATFORMS\n  ruby\n\nDEPENDENCIES\n  grape\n",
			"api.rb": "module Helpers\n  def find_group(id)\n    Groups.named(id)\n  end\n  def part0\n    params\n  end\n" + back.String() + `end
class Files < Grape::API
  helpers Helpers
  get ":id/file" do
    find_group(part10[:other])
    find_group(params[:id]).file
  end
end
`})
		require.Equal(t, []string{"find_group(part10[:other]) [other] in front 0 of 1: find_group(params[:id]).file [id]"}, rows)
	})
}
