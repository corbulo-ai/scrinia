package gql_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestClassValue: a class that is handed on as a value may be constructed where the value goes, so its constructor is not one that nobody
// calls. A class that is only constructed by its name, tested for or asked for a static member has all its callers known.
func TestClassValue(t *testing.T) {
	t.Parallel()
	files := map[string]string{"package.json": `{"name": "a"}`,
		"tsconfig.json": `{"compilerOptions": {"strict": true, "target": "es2022", "module": "esnext", "moduleResolution": "node", "jsx": "react-jsx"}, "include": ["**/*.ts", "**/*.tsx"]}`,
		"c.ts": `
export class Chosen { constructor(readonly n: number) {} } // callers: open
export class Other { constructor(readonly n: number) {} } // callers: open
export class Named { constructor(readonly n: number) {} } // callers: whole
export class Unused {
  constructor() { console.log("x"); } // callers: whole
  static make() { return 1; }
}
`, "main.tsx": `import { Component } from "react";
import { Chosen, Other, Named, Unused } from "./c";
class Boundary extends Component<any> {
  constructor(props: any) { super(props); } // callers: open
  render() { return this.props.children; }
}
export function main(dev: boolean, x: unknown) {
  const P = dev ? Chosen : Other;
  new P(1);
  new Named(2);
  Unused.make();
  if (x instanceof Unused) return null;
  return <Boundary><i /></Boundary>;
}
main(true, 1);
`}
	h := heldfixture.Hold(t, files)
	require.Empty(t, h.Failed, "every part is read")
	var v struct {
		Functions struct {
			Rows []struct {
				Name    string
				Place   string
				Reached *bool
				Callers struct{ Complete bool }
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ functions { rows(first: 100) { name place reached callers { complete } } } }`, &v)
	seen := 0
	for _, f := range v.Functions.Rows {
		line := lineOf(t, files, f.Place)
		if _, says, marked := strings.Cut(line, "// callers: "); marked && strings.HasSuffix(f.Name, ".constructor") {
			seen++
			assert.Equal(t, says == "whole", f.Callers.Complete, line)
			if says == "open" && f.Reached != nil {
				assert.True(t, *f.Reached, "not unreached: %s", line)
			}
		}
	}
	require.Equal(t, strings.Count(files["c.ts"]+files["main.tsx"], "// callers: "), seen, "every marked constructor is in the answer")
}
