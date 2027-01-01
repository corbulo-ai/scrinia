package gql_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestLoadedModules: what a module loaded where it is needed gives, by import() or require, is its exports: a call of one runs the function
// that the module declares, or passes on from another. A module named at run time gives nothing known.
func TestLoadedModules(t *testing.T) {
	t.Parallel()
	files := map[string]string{"package.json": `{"name": "a"}`, "tsconfig.json": objectFunctionsConfig,
		"b.ts": `export class After {
  constructor(private name: string) {}
  run() { return this.name; }
  static make() { return new After("made"); }
}
export function plain() { return 1; }
export const arrow = (n: number) => n;
export default function main() { return 2; }
`,
		"c.ts": "export { plain as again } from \"./b\";\nexport * from \"./b\";\n",
		"d.ts": "const held = () => 3;\nexport default held;\n",
		"imports.ts": `export async function names() {
  const { plain, arrow: other, After } = await import("./b");
  plain(); // runs: plain
  other(1); // runs: arrow
  After.make(); // runs: After.make
  new After("x").run(); // runs: After.constructor, After.run
  const later = () => plain(); // runs: plain
  return later;
}
export async function whole() {
  const b = await import("./b");
  b.plain(); // runs: plain
  b.default(); // runs: main
  new b.After("x"); // runs: After.constructor
  const { default: main } = b;
  main(); // runs: main
}
export async function inPlace() {
  (await import("./b")).plain(); // runs: import, plain
  new (await import("./b")).After("x"); // runs: After.constructor, import
  const one = (await import("./b")).plain;
  one(); // runs: plain
}
export async function passedOn() {
  const { again, plain } = await import("./c");
  again(); // runs: plain
  plain(); // runs: plain
  const { default: held } = await import("./d");
  held(); // runs: held
}
export async function then() {
  await import("./b").then((m) => m.plain()); // runs: import, plain
  await import("./b").then(({ arrow }) => arrow(2)); // runs: arrow, import
  await import("./b").then(function (m) { return m.default(); }); // runs: import, main
  const plain = await import("./b").then((m) => m.plain);
  plain(); // runs: plain
}
export async function kept() {
  const loading = import("./b");
  const { plain } = await loading;
  plain(); // runs: plain
  const [{ arrow }, d, , last] = await Promise.all([import("./b"), import("./d"), 1, import("./c")]);
  arrow(1); // runs: arrow
  d.default(); // runs: held
  last.again(); // runs: plain
}
export async function unknown(name: string, other: any) {
  const { plain } = await import(name);
  plain(); // runs:
  let b = await import("./b");
  b = other;
  b.plain(); // runs:
}
`,
		"shadowed.ts": `import main from "./b";
export async function other() {
  const { default: main } = await import("./d");
  main(); // runs: held
  const main2 = await import("./d");
  main2.default(); // runs: held
}
export function outer() {
  main(); // runs: main
}
`,
		"ordinary.ts": `import * as b from "./b";
import * as d from "./d";
export function members() {
  b.plain(); // runs: plain
  b.arrow(1); // runs: arrow
  d.default(); // runs: held
}
`,
		"requires.ts": `const top = require("./b") as typeof import("./b");
const { plain: first } = require("./b") as typeof import("./b");
export function atTop() {
  top.plain(); // runs: plain
  first(); // runs: plain
}
export function names() {
  const { After, plain } = require("./b") as typeof import("./b");
  plain(); // runs: plain
  return new After("x"); // runs: After.constructor
}
export function bare() {
  const { plain } = require("./b");
  plain(); // runs: plain
}
export function inPlace() {
  (require("./b") as typeof import("./b")).plain(); // runs: plain, require
  const run = (require("./b") as typeof import("./b")).default;
  run(); // runs: main
}
let late: typeof import("./b") | undefined;
export function once() {
  if (!late) late = require("./b") as typeof import("./b");
  late.plain(); // runs: plain
}
export function unknown(name: string) {
  const { plain } = require(name);
  plain(); // runs:
}
`}
	h := heldfixture.Hold(t, files)
	assert.Empty(t, h.Failed, "every part is read")
	for _, file := range []string{"imports.ts", "requires.ts", "shadowed.ts", "ordinary.ts"} {
		for i, line := range strings.Split(files[file], "\n") {
			_, want, marked := strings.Cut(line, "// runs:")
			if !marked {
				continue
			}
			place := file + ":" + strconv.Itoa(i+1)
			var v struct {
				At struct {
					Rows []struct {
						Callee         []struct{ Name string }
						CalleeComplete bool
					}
				}
			}
			askGQL(context.Background(), t, h.Reader, newSession(t), `{ at(place: "`+place+`", op: [Call]) { rows { callee { name } calleeComplete } } }`, &v)
			var got []string
			complete := true
			for _, r := range v.At.Rows {
				complete = complete && r.CalleeComplete
				for _, c := range r.Callee {
					name := shortName(c.Name)
					if n := strings.LastIndex(name, "."); strings.HasPrefix(c.Name, "globalThis") && n >= 0 {
						name = name[n+1:]
					}
					got = append(got, name)
				}
			}
			slices.Sort(got)
			assert.Equal(t, strings.TrimSpace(want), strings.Join(got, ", "), "what runs at %s: %s", place, line)
			if strings.TrimSpace(want) == "" {
				assert.False(t, complete, "%s is open", place)
			}
		}
	}
}
