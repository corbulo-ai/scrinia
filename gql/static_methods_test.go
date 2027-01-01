package gql_test

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestStaticMethods: a call of a class's static method runs that method: by the class's name, by a class that extends it, by this in
// another static, and by a class handed on as a value. A method of the instances with the same name is another function. What a call passes
// arrives, and what the method returns comes back.
func TestStaticMethods(t *testing.T) {
	files := map[string]string{"package.json": `{"name": "a"}`, "tsconfig.json": objectFunctionsConfig,
		"base.ts": `export class Base {
  static create(text: string) {
    return text;
  }
  create(text: string) { return text; }
  static twice(text: string) {
    return this.create(text); // runs: Base.create
  }
  static made = 0;
}
`, "a.ts": `import { Base } from "./base";
class Sub extends Base {
  static own() {
    return Sub.create("own"); // runs: Base.create
  }
}
class Alone {
  static here(text: string) { return text; }
  static there() {
    return Alone.here("there"); // runs: Alone.here
  }
}
function by(type: typeof Base) {
  return type.create("value"); // runs: Base.create
}
export function main() {
  const a = Base.create("class"); // runs: Base.create
  const b = Sub.create("sub"); // runs: Base.create
  Base.twice("twice"); // runs: Base.twice
  Sub.own(); // runs: Sub.own
  Alone.there(); // runs: Alone.there
  by(Base); // runs: by
  by(Sub); // runs: by
  const i = new Base();
  i.create("instance"); // runs: Base.create#2
  return [a, b];
}
main(); // runs: main
`}
	h := heldfixture.Hold(t, files)
	var v struct {
		Ops struct {
			Rows []struct {
				Place  string
				Callee []struct{ Name, Place string }
			}
		}
		Functions struct {
			Rows []struct {
				Name    string
				Callers struct {
					Complete bool
					Rows     []struct{ Place string }
				}
			}
		}
		Params struct {
			Rows []struct {
				Place   string
				Owner   struct{ Name string }
				Origins struct {
					Rows []struct{ At struct{ Literal *string } }
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(op: [Call]) { rows(first: 200) { place callee { name place } } }
		functions { rows(first: 200) { name callers { complete rows { place } } } }
		params: ops(op: [Param]) { rows(first: 200) { place owner { name } origins { rows { at { literal } } } } } }`, &v)
	got := map[string][]string{}
	for _, r := range v.Ops.Rows {
		for _, c := range r.Callee {
			if c.Place != "" && shortName(c.Name) != "Base.constructor" {
				got[r.Place] = append(got[r.Place], shortName(c.Name))
			}
		}
	}
	require.Equal(t, marked(files), got)
	callers := map[string][]string{}
	for _, f := range v.Functions.Rows {
		for _, c := range f.Callers.Rows {
			callers[shortName(f.Name)] = append(callers[shortName(f.Name)], c.Place)
		}
		slices.Sort(callers[shortName(f.Name)])
	}
	require.Equal(t, []string{"a.ts:14", "a.ts:17", "a.ts:18", "a.ts:4", "base.ts:7"}, callers["Base.create"])
	require.Equal(t, []string{"a.ts:25"}, callers["Base.create#2"])
	var texts []string
	for _, r := range v.Params.Rows {
		if shortName(r.Owner.Name) == "Base.create" {
			for _, o := range r.Origins.Rows {
				if o.At.Literal != nil {
					texts = append(texts, *o.At.Literal)
				}
			}
		}
	}
	slices.Sort(texts)
	require.Equal(t, []string{"class", "own", "sub", "twice", "value"}, slices.Compact(texts))
}
