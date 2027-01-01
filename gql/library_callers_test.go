package gql_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestLibraryCallers: a method that a library or the language itself calls is never one that nobody calls: its class extends a library's, its
// object is given to code that is not read, or the language calls it by its name. Its callers are not all known, for that reason, and it is
// not unreached. A method that neither can call keeps the certain answer.
func TestLibraryCallers(t *testing.T) {
	t.Parallel()
	files := map[string]string{"package.json": `{"name": "zero", "version": "1.0.0"}`, "tsconfig.json": objectFunctionsConfig,
		"forms.ts": `import { Transform, Readable, Writable } from "node:stream";
import { EventEmitter } from "node:events";
import { Base, register } from "not-installed";

class Upper extends Transform {
  _transform(chunk: any, enc: string, done: () => void) { this.push(chunk); done(); } // called: outside
  _flush(done: () => void) { done(); } // called: outside
}
class Source extends Readable {
  _read() { this.push(null); } // called: outside
}
class Sink extends Writable {
  _write(chunk: any, enc: string, done: () => void) { done(); } // called: outside
}
class Bus extends EventEmitter {
  emit(name: string, ...args: any[]) { return super.emit(name, ...args); } // called: outside
  unused() { return 1; } // called: never
}
class Plugin extends Base {
  onStart() { return 1; } // called: outside
  private hidden() { return 3; } // called: never
  static fromError() { return 4; } // called: outside
}
class List {
  constructor(private items: number[]) {}
  toJSON() { return this.items; } // called: outside
  toString() { return "list"; } // called: outside
  valueOf() { return this.items.length; } // called: outside
  [Symbol.toPrimitive]() { return 1; } // called: outside
  unused() { return 0; } // called: never
}
class Thenable {
  then(resolve: (n: number) => void) { resolve(1); } // called: outside
}
class Listener {
  handleEvent(e: any) { return e; } // called: outside
  unused() { return 0; } // called: never
}
class Given {
  handle(req: any) { return req; } // called: outside
}
class Proxied {
  get(target: any, key: string) { return 1; } // called: outside
  unused() { return 0; } // called: never
}
class Kept {
  handle(req: any) { return req; } // called: never
}
export async function main() {
  process.stdin.pipe(new Upper()).pipe(new Sink());
  new Source().pipe(process.stdout);
  new Bus().on("x", () => {});
  register(new Plugin());
  register(new Given());
  const list = new List([1]);
  console.log(JSON.stringify(list), String(list));
  new EventTarget().addEventListener("x", new Listener());
  new Proxy({}, new Proxied());
  new Kept();
  return await new Thenable();
}
main();
`}
	h := heldfixture.Hold(t, files)
	require.Empty(t, h.Failed, "every part is read")
	var v struct {
		Functions struct {
			Rows []struct {
				Name    string
				Place   string
				Reached *bool
				Callers struct {
					Total    int
					Complete bool
					Gaps     []struct{ Reason string }
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t),
		`{ functions(in: "forms.ts") { rows(first: 100) { name place reached callers { total complete gaps { reason } } } } }`, &v)
	seen := 0
	for _, f := range v.Functions.Rows {
		_, want, marked := strings.Cut(lineOf(t, files, f.Place), "// called: ")
		if !marked {
			continue
		}
		seen++
		assert.Equal(t, 0, f.Callers.Total, f.Name)
		assert.Equal(t, want == "never", f.Callers.Complete, "%s: whether nobody else calls it", f.Name)
		if want == "never" {
			continue
		}
		if f.Reached != nil {
			assert.True(t, *f.Reached, "%s is not unreached", f.Name)
		}
		if assert.NotEmpty(t, f.Callers.Gaps, "%s says why", f.Name) {
			assert.Equal(t, "OutsideCode", f.Callers.Gaps[0].Reason, f.Name)
		}
	}
	require.Equal(t, strings.Count(files["forms.ts"], "// called: "), seen, "every marked method is in the answer")
}
