package gql_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// A function that a module with "use server" exports, and one that has it at the top of its body, is called by whoever sends a request, with
// arguments of their own. That the program calls it with a constant says nothing of these: its callers are not all known, and what it is given
// comes from outside too. What the module keeps to itself is called by the program alone.
func TestServerFunctions(t *testing.T) {
	files := map[string]string{
		"package.json": `{"name":"m","private":true,"dependencies":{"next":"16.0.0"}}`,
		"app/actions.ts": `"use server";
import fs from "node:fs";
import { guard } from "./guard";
export async function remove(name: string) { fs.unlinkSync(name); }
export const arrow = async (name: string) => { fs.unlinkSync(name); };
export const wrapped = guard(async (name: string) => { fs.unlinkSync(name); });
async function kept(name: string) { fs.unlinkSync(name); }
export async function keeps() { await kept("x"); }
export default async function (name: string) { fs.unlinkSync(name); }
`,
		"app/guard.ts": "export function guard(h: (name: string) => Promise<void>) { return async (name: string) => h(name); }\n",
		"app/passes.ts": `"use server";
export { passed } from "./plain";
`,
		// A file of the program imports passes.ts. Without one, passes.ts is a file that no file of the repository imports, and what such a
		// file passes on is called by whoever loads it (findUnimported): passed would have callers not all known in the control half too,
		// for a reason that is not the directive's.
		"app/uses.ts": "import { passed } from \"./passes\";\n",
		"app/plain.ts": `import fs from "node:fs";
export async function passed(name: string) { fs.unlinkSync(name); }
export async function plain(name: string) { fs.unlinkSync(name); }
`,
		"app/page.tsx": `import fs from "node:fs";
import other, { arrow, remove, wrapped } from "./actions";
import { passed, plain } from "./plain";
export default function Page() {
  async function inline(name: string) {
    "use server";
    fs.unlinkSync(name);
  }
  const held = async (name: string) => { 'use server'; fs.unlinkSync(name); };
  async function notOne(name: string) {
    fs.unlinkSync(name);
    "use server";
  }
  remove("x"); arrow("x"); wrapped("x"); other("x"); passed("x"); plain("x"); inline("x"); held("x"); notOne("x");
  return null;
}
`,
	}
	type answer struct {
		open    bool // some caller is not known
		outside bool // what reaches the call of unlinkSync in it may be from outside
	}
	ask := func(files map[string]string) map[string]answer {
		var v struct {
			Ops struct {
				Rows []struct {
					Place string
					Owner struct {
						Callers struct{ Complete bool }
						Reached *bool
					}
					Operands []struct {
						Role string
						Op   struct {
							Origins struct {
								Complete bool
								Rows     []struct{ Kind string }
							}
						}
					}
				}
			}
		}
		h := heldfixture.Hold(t, files)
		require.Empty(t, h.Failed)
		askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(callee: ["fs.unlinkSync"], match: Contains) { rows(first: 50) { place owner { reached callers { complete } } operands { role op { origins { complete rows { kind } } } } } } }`, &v)
		out := map[string]answer{}
		for _, r := range v.Ops.Rows {
			file, line, _ := strings.Cut(r.Place, ":")
			a := answer{open: !r.Owner.Callers.Complete}
			if a.open {
				require.True(t, r.Owner.Reached == nil || *r.Owner.Reached, r.Place)
			}
			for _, o := range r.Operands {
				if o.Role != "RoleArg" {
					continue
				}
				a.outside = a.outside || !o.Op.Origins.Complete
				for _, k := range o.Op.Origins.Rows {
					a.outside = a.outside || k.Kind == "EntryInput"
				}
			}
			out[file+":"+line] = a
		}
		return out
	}
	outside, known := answer{true, true}, answer{}
	require.Equal(t, map[string]answer{
		"app/actions.ts:4": outside, "app/actions.ts:5": outside, "app/actions.ts:6": {open: false, outside: true}, "app/actions.ts:7": known, "app/actions.ts:9": outside,
		"app/plain.ts:2": outside, "app/plain.ts:3": known,
		"app/page.tsx:7": outside, "app/page.tsx:9": outside, "app/page.tsx:11": known,
	}, ask(files))

	// without the directive the program's own calls are all
	for name, text := range files {
		files[name] = strings.NewReplacer("\"use server\";", "", "'use server';", "").Replace(text)
	}
	for place, a := range ask(files) {
		require.Equal(t, known, a, place)
	}
}
