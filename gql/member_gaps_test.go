package gql_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestMemberGaps: a member of a value whose type is not known may be the field asked. The answer says where,
// and does not say it is complete.
func TestMemberGaps(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "typescript", withFiles(map[string]string{"use.ts": `import { endpoint } from "not-installed";
export const one = endpoint("/one", async (ctx) => {
  return ctx.context.store.take("a");
});
`}))
	type list struct {
		Total    int
		Complete bool
		Gaps     []struct{ Reason, Place string }
	}
	var res struct{ Store, Method, Absent list }
	askGQL(context.Background(), t, rd, newSession(t), `{ store: ops(field: ["Context.store"], in: "use.ts") { total complete gaps { reason place } }
		method: ops(field: ["put"]) { total complete gaps { reason place } }
		absent: ops(field: ["Context.nothing"]) { total complete gaps { reason place } } }`, &res)
	require.Zero(t, res.Store.Total)
	require.False(t, res.Store.Complete, "the store read at use.ts:3 may be Context's")
	require.Equal(t, []struct{ Reason, Place string }{{"MissingType", "use.ts:3"}}, res.Store.Gaps)
	require.True(t, res.Absent.Complete)
	require.True(t, res.Method.Complete, "the objects of make.ts are Stores: their put is Store's method, no field")
}

// TestMemberCallGaps: a call of a member of a value of no known type may run the function of its name. The function's callers and
// the calls of it say where, in the text answer too; a call the graph knows a callee of is a caller or is none, and no gap.
func TestMemberCallGaps(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "typescript", withFiles(map[string]string{"use.ts": `import { endpoint } from "not-installed";
import type { Context } from "./types";
export const one = endpoint("/one", async (ctx) => ctx.context.store.put("a"));
export function two(ctx: any) {
  return ctx.store.put("b");
}
export function known(ctx: Context) {
  return ctx.store.put("c");
}
`}))
	type list struct {
		Total int
		Gaps  []struct{ Reason, Place string }
	}
	var res struct {
		Functions struct{ Rows []struct{ Callers list } }
		All, Two  list
	}
	askGQL(context.Background(), t, rd, newSession(t), `{ functions(named: "createStore.put", match: EndsWith) { rows { callers { total gaps { reason place } } } }
		all: ops(callee: ["put"], op: [Call], in: "use.ts") { total gaps { reason place } }
		two: ops(callee: ["put"], op: [Call], owner: "two") { total gaps { reason place } } }`, &res)
	named := func(l list) (at []string) {
		for _, g := range l.Gaps {
			if g.Reason == "MissingType" {
				at = append(at, g.Place)
			}
		}
		return at
	}
	require.Len(t, res.Functions.Rows, 1)
	require.Equal(t, 1, res.Functions.Rows[0].Callers.Total)
	require.ElementsMatch(t, []string{"use.ts:3", "use.ts:5"}, named(res.Functions.Rows[0].Callers))
	require.Equal(t, 1, res.All.Total)
	require.ElementsMatch(t, []string{"use.ts:3", "use.ts:5"}, named(res.All))
	require.Zero(t, res.Two.Total)
	require.Equal(t, []string{"use.ts:5"}, named(res.Two))

	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: newSession(t)},
		`{ functions(named: "createStore.put", match: EndsWith) { rows { callers { total complete gaps { reason place read } } } } }`, gql.Text)
	require.NoError(t, err, out)
	require.Contains(t, out, "calls put of a value whose type is not known")
	require.Contains(t, out, "use.ts:3")
	require.Contains(t, out, "use.ts:5")
}

// TestMemberCallGaps_property: an object of a class is handed on as an interface whose members are properties, typed by the class's
// own methods. A call of such a property may run the method, and is named where nothing says that it does: the list of the
// method's callers is not complete without it.
func TestMemberCallGaps_property(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "typescript", map[string]string{"tsconfig.json": objectFunctionsConfig, "package.json": `{"name": "m", "version": "1.0.0"}`,
		"service.ts": `class Service {
  async create(id: string): Promise<string> { return id; }
  private hidden(id: string): string { return id; }
}
export const service = new Service();
`, "index.ts": `import type { service } from "./service";
export interface ServiceInterface { create: (typeof service)["create"]; }
export interface Known { hidden: (id: string) => string }
export const known: Known = { hidden: (id) => id };
export interface More { create: (id: string) => Promise<string>; close: () => void }
export const more: More = { create: async (id) => id, close: () => {} };
export const like: ServiceInterface = { create: async (id) => id };
`, "use.ts": `import type { ServiceInterface, Known, More } from "./index";
export async function use(s: ServiceInterface) {
  return await s.create("a");
}
export function other(k: Known) {
  return k.hidden("a");
}
export function wider(m: More) {
  return m.create("a");
}
`})
	type list struct {
		Total    int
		Complete bool
		Gaps     []struct{ Reason, Place string }
	}
	var res struct {
		Functions struct {
			Rows []struct {
				Name    string
				Callers list
			}
		}
		Ops list
	}
	askGQL(context.Background(), t, rd, newSession(t), `{ functions(named: "Service") { rows { name callers { total complete gaps { reason place } } } }
		ops(callee: ["Service.create"], op: [Call]) { total complete gaps { reason place } } }`, &res)
	require.Len(t, res.Functions.Rows, 2)
	for what, l := range map[string]list{"ops": res.Ops, res.Functions.Rows[0].Name: res.Functions.Rows[0].Callers, res.Functions.Rows[1].Name: res.Functions.Rows[1].Callers} {
		if strings.HasSuffix(what, ".hidden") {
			continue
		}
		require.False(t, l.Complete, what)
		places := []string{}
		for _, g := range l.Gaps {
			places = append(places, g.Place)
		}
		require.Contains(t, places, "use.ts:3", "%s: like is one that it runs, and an object of Service is as good", what)
		if what == "ops" {
			continue // it names each call whose callees are not all known
		}
		require.NotContains(t, places, "use.ts:9", "%s: a Service has no close", what)
	}
}

// TestMemberCallGaps_otherLanguage: code of one language calls no function of another by its name: the list of a Go function's
// callers is complete, whatever a page in TypeScript calls so.
func TestMemberCallGaps_otherLanguage(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "typescript", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "server/a.go": `package server

type importer struct{}

func (i *importer) createMemo(id string) string { return id }

func Run() string { return (&importer{}).createMemo("a") }
`, "tsconfig.json": objectFunctionsConfig, "package.json": `{"name": "m", "version": "1.0.0"}`, "web/a.ts": `export function save(client: any) { return client.createMemo("b"); }
class Local { createMemo(id: string) { return id; } }
export const local = new Local().createMemo("c");
`})
	type list struct {
		Total    int
		Complete bool
		Gaps     []struct{ Place string }
	}
	var res struct {
		Functions struct {
			Rows []struct {
				Language string
				Callers  list
			}
		}
		Ops list
	}
	askGQL(context.Background(), t, rd, newSession(t), `{ functions(named: "createMemo") { rows { language callers { total complete gaps { place } } } }
		ops(callee: ["importer.createMemo"], op: [Call], in: "server/") { total complete gaps { place } } }`, &res)
	require.Len(t, res.Functions.Rows, 2)
	for _, f := range res.Functions.Rows {
		require.Equal(t, 1, f.Callers.Total, f.Language)
		if f.Language == "Go" {
			require.True(t, f.Callers.Complete)
			require.Empty(t, f.Callers.Gaps)
			continue
		}
		require.Contains(t, f.Callers.Gaps, struct{ Place string }{"web/a.ts:1"})
	}
	require.True(t, res.Ops.Complete)
}

// TestMemberCallGaps_amongOthers: beside many calls of no known callee, which are told by their functions, the calls of the
// name asked are told by their places.
func TestMemberCallGaps_amongOthers(t *testing.T) {
	t.Parallel()
	text := "export function a(ctx: any) { return ctx.store.put(1); }\nexport function b(ctx: any) { return ctx.store.put(2); }\n"
	for i := range 6 {
		text += fmt.Sprintf("export function other%d(f: any) { return f(); }\n", i)
	}
	rd := languageReader(t, "typescript", withFiles(map[string]string{"use.ts": text}))
	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: newSession(t)},
		`{ ops(callee: ["put"], op: [Call], in: "use.ts") { total complete gaps { kind reason place at read } } }`, gql.Text)
	require.NoError(t, err, out)
	require.Contains(t, out, "not_stated (MissingType) ×2 in 2 places, e.g. use.ts:")
}

// TestMethodAskedAsField: the name of a method is no field's. The empty list says what to ask.
func TestMethodAskedAsField(t *testing.T) {
	t.Parallel()
	cfg := gql.Config{Reader: languageReader(t, "typescript", storeFiles), Session: newSession(t)}
	hints, _ := hinted(t, cfg, `{ ops(field: ["take"]) { total } }`)
	require.Len(t, hints, 1)
	require.Contains(t, hints[0], `ask ops(callee: "take")`)
	hints, _ = hinted(t, cfg, `{ ops(field: ["store"]) { total } nothing: ops(field: ["nothing"]) { total } }`)
	require.Empty(t, hints)
}

// TestCallee_noCandidateListed: where what a call through an interface runs is known and not listed (test code's alone, or a library's
// without its code), no function is given for the call: the method of the interface is none that runs. The list is not complete,
// and its gap names the method.
func TestCallee_noCandidateListed(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		language string
		files    map[string]string
		method   string
	}{
		// the one that is made is a library's
		"go": {"go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

import "sort"

func use(x sort.Interface) { x.Len() }

func Run() { use(sort.IntSlice{}) }
`}, "sort.Interface.Len"},
		"typescript": {"typescript", map[string]string{"tsconfig.json": objectFunctionsConfig, "package.json": `{"name": "m", "version": "1.0.0"}`,
			"a.ts": `export interface Fake { do(): void }
export function use(x: Fake) { x.do(); }
`, "a.test.ts": `import { use } from "./a";
use({ do() {} });
`}, "Fake.do"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rd := languageReader(t, tt.language, tt.files)
			var res struct {
				Ops struct {
					Rows []struct {
						Callee         []struct{ Name string }
						CalleeComplete bool
						CalleeGaps     []struct{ Reason, Read string }
					}
				}
			}
			askGQL(context.Background(), t, rd, newSession(t), `{ ops(op: [Call]) { rows { callee { name } calleeComplete calleeGaps { reason read } } } }`, &res)
			var open int
			for _, op := range res.Ops.Rows {
				if op.CalleeComplete {
					continue
				}
				open++
				require.Empty(t, op.Callee)
				require.Len(t, op.CalleeGaps, 1)
				require.Equal(t, "OpenDispatch", op.CalleeGaps[0].Reason)
				require.Contains(t, op.CalleeGaps[0].Read, tt.method)
			}
			require.Equal(t, 1, open)
		})
	}
}

// TestSubtypes_ofALibrary: a type of a library that has an interface's methods has its name, as the code that uses it says it: no
// unit of the program declares it.
func TestSubtypes_ofALibrary(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

import (
	"database/sql"
	"sort"
)

type Pinger interface{ Ping() error }
type Lener interface{ Len() int }

func ping(x Pinger) error { return x.Ping() }
func count(x Lener) int   { return x.Len() }

func Run(db *sql.DB) (int, error) { return count(sort.IntSlice{}), ping(db) }
`})
	type named struct{ Name, Place string }
	var res struct {
		Types struct {
			Rows []struct {
				named
				Subtypes struct{ Rows []named }
			}
		}
	}
	askGQL(context.Background(), t, rd, newSession(t), `{ types { rows { name place subtypes { rows { name place } } } } }`, &res)
	got := map[string][]named{}
	for _, r := range res.Types.Rows {
		got[r.Name] = r.Subtypes.Rows
	}
	require.Equal(t, map[string][]named{"m.Pinger": {{Name: "database/sql.DB"}}, "m.Lener": {{Name: "sort.IntSlice"}}}, got)
}

// memberFinds counts the questions for calls of a member of no known type, and those for the interfaces called through a property.
type memberFinds struct {
	query.Reader
	asked, shapes int
}

func (r *memberFinds) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	switch text := string(w.Text); {
	case strings.Contains(text, "asks for"):
		r.shapes++
	case strings.Contains(text, "creation-call") && strings.Contains(text, "FieldRead") && strings.Contains(text, `"not":`): // not those of a declared type
		r.asked++
	}
	return r.Reader.Run(ctx, w)
}

// The calls of members of no known type are looked for once for as long as the graph is held, and each list of callers has its own
// of them: a program that asks for one function after the other, each in a document of its own, looks through the graph once.
func TestCallers_membersOfNoTypeAreFoundOnce(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"package.json": `{"name": "m"}`, "a.js": `
export function take(x) { return x }
export function give(x) { return x }
export function one(box) { return box.take(1) }
export function two(box) { return box.give(2) }
`})
	rd := &memberFinds{Reader: pin.Internal().Reader}
	ask := func(name string) string {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
			`{ functions(named: "`+name+`") { rows { name callers { complete gaps { reason place read } } } } }`, gql.JSON)
		require.NoError(t, err, out)
		return out
	}
	take, give := ask("take"), ask("give")
	require.Equal(t, 1, rd.asked)
	require.Contains(t, take, "a.js:4")
	require.NotContains(t, take, "a.js:5")
	require.Contains(t, give, "a.js:5")
	require.NotContains(t, give, "a.js:4")
	require.Equal(t, take, ask("take"))
}

// So are the interfaces that are called through a property: of the methods of a class each has the calls of its own name.
func TestCallers_interfacesOfPropertiesAreFoundOnce(t *testing.T) {
	t.Parallel()
	rd := &memberFinds{Reader: languageReader(t, "typescript", map[string]string{"tsconfig.json": objectFunctionsConfig, "package.json": `{"name": "m", "version": "1.0.0"}`,
		"service.ts": `export class Service {
  create(id: string): string { return id; }
  remove(id: string): string { return id; }
}
`, "use.ts": `import { Service } from "./service";
export interface Both { create: Service["create"]; remove: Service["remove"] }
export function one(b: Both) { return b.create("a"); }
export function two(b: Both) { return b.remove("a"); }
`})}
	ask := func(name string) string {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
			`{ functions(named: "`+name+`") { rows { name callers { complete gaps { reason place read } } } } }`, gql.JSON)
		require.NoError(t, err, out)
		return out
	}
	create, remove := ask("Service.create"), ask("Service.remove")
	require.Equal(t, 1, rd.shapes)
	require.Contains(t, create, "use.ts:3")
	require.NotContains(t, create, "use.ts:4")
	require.Contains(t, remove, "use.ts:4")
	require.NotContains(t, remove, "use.ts:3")
	require.Equal(t, create, ask("Service.create"))
	require.Equal(t, 1, rd.shapes)
}
