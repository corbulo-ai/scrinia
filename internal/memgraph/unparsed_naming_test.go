package memgraph_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
)

// Which unparsed places can name a node is kept by what decides it. Every node has the same places read from what the others
// left as asked alone: an exported name and one of its file, of two packages and a test, a type and what is called, beside
// files with a part that no parser understands: of code, of a test and of declarations alone.
func TestUnparsedNaming_isEachNodesOwn(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{
		"go.mod":        "module example.com/m\n\ngo 1.22\n",
		"a/a.ts":        "export class Box { open(): number { return hidden() } }\nfunction hidden(): number { return 1 }\nexport const size = 3\n",
		"a/broken.ts":   "import { Box } from './a'\nexport function f(): number { return new Box().open() }\nexport function g() { let = = 3 ( }\n",
		"b/b.ts":        "import { Box } from '../a/a'\nexport function use(b: Box): number { return b.open() }\nfunction own() { return use(new Box()) }\n",
		"b/b.test.ts":   "import { use } from './b'\nit('x', () => { use( = })\n",
		"a/shape.d.ts":  "export interface Shape { side: number }\nexport class Gone { a: ( ; let = = }\n",
		"b/shape.ts":    "import { Shape } from '../a/shape'\nexport function side(s: Shape): number { return s.side }\n",
		"tsconfig.json": "{}\n",
	})
	differ, named, held := memgraph.UnparsedNaming(h.Graph)
	require.Empty(t, differ)
	require.Positive(t, named, "no place hides code: the program tests nothing")
	require.Greater(t, held, 2, "the nodes differ in what can name them")
}
