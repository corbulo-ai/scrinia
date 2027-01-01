package gql_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The functions of an object made by one function, kept in a context and called through it: the usual way a TypeScript server hands
// on what it depends on. Each call is on a line of its own, which says at its end what runs ("runs: a, b"), worked out by reading;
// "runs: ?" is a call the code does not decide.

const objectFunctionsConfig = `{"compilerOptions": {"strict": true, "allowJs": true, "target": "es2022", "module": "esnext", "moduleResolution": "node"}, "include": ["**/*.ts", "**/*.js"]}`

// storeFiles declare a Store, a factory of one, a wrapper that adds to it, and a Context that keeps one. The modules that call it
// import none of the types.
var storeFiles = map[string]string{
	"tsconfig.json": objectFunctionsConfig,
	"package.json":  `{"name": "m", "version": "1.0.0"}`,
	"types/store.ts": `export interface Sized { size(): number }
export interface Store<O = unknown> extends Sized { take(id: string): Promise<string | null>; put(id: string): Promise<void> }
`,
	"types/context.ts": `import type { Store } from "./store";
export interface Context<O = unknown> { name: string; options: O; store: Store<O>; maybe?: Store<O> }
`,
	"types/index.ts": `export * from "./context";
export type { Store } from "./store";
`,
	"make.ts": `import type { Context, Store } from "./types";
export const createStore = (db: Map<string, string>): Store => {
  const take = async (id: string) => db.get(id) ?? null;
  return { take, put: async (id) => { db.set(id, "x"); }, size() { return db.size; } };
};
export function logged(inner: Store): Store {
  const out = {
    ...inner,
    take: async (id: string) => { console.log(id); return inner.take(id); }, // runs: createStore.take, out.take
  };
  return out;
}
export const createContext = (): Context => ({ name: "c", options: {}, store: logged(createStore(new Map())) });
`,
	"endpoint.ts": `import type { Context } from "./types";
type Same<T> = { [K in keyof T]: T[K] } & {};
type EndpointContext<P extends string, C> = { path: P; context: Same<C & { extra?: string }> };
type Handler<P extends string, R> = (c: EndpointContext<P, Context>) => Promise<R>;
export function endpoint<P extends string, R>(path: P, options: { method: string }, handler: Handler<P, R>): Handler<P, R>;
export function endpoint<P extends string, R>(options: { method: string }, handler: Handler<string, R>): Handler<P, R>;
export function endpoint(...args: any[]): any { return args[args.length - 1]; }
export type Generic = EndpointContext<string, object> & { context: Context };
export const plain = (path: string, h: (c: { context: Context }) => unknown) => h;
`,
}

func withFiles(more map[string]string) map[string]string {
	out := map[string]string{}
	for _, files := range []map[string]string{storeFiles, more} {
		for p, text := range files {
			out[p] = text
		}
	}
	return out
}

// marked are the calls each file's lines say what runs at: by place, the functions, sorted.
func marked(files map[string]string) map[string][]string {
	out := map[string][]string{}
	for p, text := range files {
		for i, line := range strings.Split(text, "\n") {
			if _, runs, ok := strings.Cut(line, "runs: "); ok {
				fs := strings.Split(runs, ", ")
				if runs == "?" {
					fs = nil
				}
				slices.Sort(fs)
				out[fmt.Sprintf("%s:%d", p, i+1)] = fs
			}
		}
	}
	return out
}

// TestObjectFunctions: a call of a function that is a member of an object has the functions as callees that the code writes to
// that member, however the object comes to the call, and those have the call among their callers.
func TestObjectFunctions(t *testing.T) {
	t.Parallel()
	const both = "createStore.take, out.take"
	for name, tt := range map[string]struct {
		language string
		files    map[string]string
		// open: the calls read a field of an object that is not told apart: other calls may too, so the list of the function's
		// callers says it is not complete (memgraph flowCallsOf)
		open bool
	}{
		"given to a generic function, at the module's level": {"typescript", withFiles(map[string]string{"use.ts": `import { endpoint, plain } from "./endpoint";
export const one = endpoint("/one", { method: "POST" }, async (ctx) => {
  return ctx.context.store.take("a"); // runs: ` + both + `
});
export const inner = endpoint("/inner", { method: "POST" }, async (ctx) => {
  const ids = ["a", "b"];
  return ids.map((id) => ctx.context.store.take(id)); // runs: ` + both + `, init:use.ts.func2.func3
});
export const two = endpoint({ method: "POST" }, async ({ context }) => {
  return context.store.take("a"); // runs: ` + both + `
});
export const routes = { three: plain("/three", (c) => {
  return c.context.store.take("a"); // runs: ` + both + `
}) };
export const four = () => ({ endpoints: { five: endpoint("/five", { method: "GET" }, async (ctx) => {
  return ctx.context.store.put("a"); // runs: createStore.put
}) } });
`}), false},
		"by every way of reading it": {"typescript", withFiles(map[string]string{"use.ts": `import type { Generic } from "./endpoint";
import type { Context, Store } from "./types";
export function optional(c: { context?: Context }) {
  return c.context?.store.take("a"); // runs: ` + both + `
}
export function both(c: Generic) {
  return c.context.store.take("a"); // runs: ` + both + `
}
export function maybe(c: Context) {
  return c.maybe?.take("a"); // runs: ` + both + `
}
export function destructured(c: { context: Context }) {
  const { store } = c.context;
  return store.take("a"); // runs: ` + both + `
}
export function deep(c: { context: Context }) {
  const { store: { take } } = c.context;
  return take("a"); // runs: ` + both + `
}
export function parameter({ store: { put } }: Context) {
  return put("a"); // runs: createStore.put
}
export function spread(c: { context: Context }) {
  const copy = { ...c.context, name: "copy" };
  return copy.store.take("a"); // runs: ` + both + `
}
export function inherited(s: Store) {
  return s.size(); // runs: createStore.size
}
`}), false},
		"an interface with one class, and one with a class and an object": {"typescript", map[string]string{"tsconfig.json": objectFunctionsConfig,
			"package.json": `{"name": "m", "version": "1.0.0"}`, "a.ts": `export interface One { go(id: string): void }
class Only implements One { go(id: string): void {} }
export interface Two { run(id: string): void }
class First implements Two { run(id: string): void {} }
export const second: Two = { run(id) {} };
export const third = { run(id: string) {} } satisfies Two;
export class Holder { constructor(readonly one: One, readonly two: Two) {} }
export const holder = new Holder(new Only(), new First());
export function one(h: Holder) {
  h.one.go("a"); // runs: Only.go
}
export function two(h: Holder) {
  h.two.run("a"); // runs: First.run, second.run, third.run
}
`}, false},
		"properties that hold functions": {"typescript", map[string]string{"tsconfig.json": objectFunctionsConfig,
			"package.json": `{"name": "m", "version": "1.0.0"}`, "a.ts": `export interface Hooks { before: (id: string) => void; after?: (id: string) => void }
export interface Other { before: (id: string) => void }
export const makeHooks = (): Hooks => ({ before: (id) => {}, after: (id) => {} });
export const makeOther = (): Other => ({ before: (id) => {} });
export function hooks(h: Hooks) {
  h.before("a"); // runs: makeHooks.before
}
export function after(h: Hooks) {
  h.after?.("a"); // runs: makeHooks.after
}
export function other(h: Other) {
  h.before("a"); // runs: makeOther.before
}
`}, true},
		// connect is no code of the program: what it gives the component is known by the name of the property alone. helpers returns
		// its close to a caller that is known, and no component gets it.
		"given to a library that gives them on": {"typescript", map[string]string{"tsconfig.json": objectFunctionsConfig,
			"package.json": `{"name": "m", "version": "1.0.0"}`, "a.ts": `import { connect } from "not-installed";
interface Props { actions: { open: () => void }; close: () => void }
const close = () => {};
export function Component(props: Props) {
  props.close(); // runs: close
}
export const Connected = connect({ close })(Component);
export function helpers() {
  const close = () => {};
  return { close };
}
helpers();
`}, true},
		// the handler's get is of the same name and takes more than the call gives: it is no function that a call through Store runs
		"a function that takes more than the call gives": {"typescript", map[string]string{"tsconfig.json": objectFunctionsConfig,
			"package.json": `{"name": "m", "version": "1.0.0"}`, "a.ts": `import { connect } from "not-installed";
export interface Store { get: (key: string) => string }
export const make = (): Store => ({ get: (key) => key });
export const proxy: any = connect({ get(target: string, prop: string) { return target + prop; } });
export function direct(s: Store) {
  return s.get("a"); // runs: make.get
}
export function kept(s: Store) {
  const get = s.get;
  const inner = (key: string) => get(key); // runs: make.get
  return inner("a");
}
direct(make()); kept(make());
`}, false},
		// a call may leave parameters out, and no type is written that says how many there are
		"a function that takes more than the call gives, in javascript": {"typescript", map[string]string{"tsconfig.json": objectFunctionsConfig,
			"package.json": `{"name": "m", "version": "1.0.0"}`, "a.js": `const one = () => 1;
const two = (a, b) => 2;
let run = one;
export function variable(big) {
  if (big) { run = two; }
  return run(); // runs: one, two
}
class Box {
  constructor() { this.go = one; }
  set() { this.go = two; }
  call() {
    return this.go(); // runs: one, two
  }
}
const box = new Box(); box.set(); box.call();
export function local(big) {
  let f = one;
  if (big) { f = two; }
  return f(); // runs: one, two
}
`, "b.ts": `const three = () => 3;
const four: any = (a: number, b: number) => 4;
let run = three;
export function cast(big: boolean) {
  if (big) { run = four; }
  return run(); // runs: four, three
}
`}, false},
		"javascript without types": {"typescript", map[string]string{"tsconfig.json": objectFunctionsConfig,
			"package.json": `{"name": "m", "version": "1.0.0"}`, "a.js": `const makeStore = () => ({ take(id) { return id; }, put: (id) => id });
const makeOther = () => ({ take: (id) => id });
const shared = { store: makeStore() };
function handler(c) {
  return c.store.take("a"); // runs: makeStore.take
}
function atModule() {
  return shared.store.put("a"); // runs: makeStore.put
}
function local() {
  const s = makeOther();
  return s.take("a"); // runs: makeOther.take
}
function twoLevels() {
  const c = { inner: { store: makeOther() } };
  const { inner } = c;
  return inner.store.take("a"); // runs: makeOther.take
}
function branches(c, first) {
  let box;
  if (first) { box = { store: makeStore() }; } else { box = { store: makeOther() }; }
  let i = 0;
  while (i < 3) { box = i > 1 ? box : c; i++; }
  return box.store.take("a"); // runs: makeOther.take, makeStore.take
}
function destructured({ store }) {
  return store.put("a"); // runs: makeStore.put
}
function unknown(c) {
  return c.take("a"); // runs: ?
}
handler(shared); handler({ store: makeStore() }); atModule(); local(); branches(shared, true); destructured(shared); twoLevels(); unknown(JSON.parse("{}"));
`}, false},
		// what an async function returns is what the one who awaits it has
		"made by an async function": {"typescript", map[string]string{"tsconfig.json": objectFunctionsConfig,
			"package.json": `{"name": "m", "version": "1.0.0"}`, "check.ts": `export async function setup(opts: { dir: string }) {
  const handle = (path: string) => path.toLowerCase() + opts.dir;
  function plain(path: string) { return path + opts.dir; }
  let matcher: ((path: string) => boolean) | undefined;
  if (opts.dir) matcher = (path: string) => path === opts.dir;
  return { handle, plain, inline(path: string) { return path; }, rewrites: { a: 1 },
    matcher: matcher as ((path: string) => boolean) | undefined, matchers() { return this.matcher; } };
}
export const again = async () => setup({ dir: "/again" });
`, "routes.ts": `export function routes(check: Awaited<ReturnType<typeof import("./check").setup>>) {
  return function resolve(url: string) {
    const first = check.handle(url); // runs: setup.handle
    const second = check.plain(url); // runs: setup.plain
    const match = check.matchers(); // runs: setup.matchers
    match?.(url); // runs: setup.func3
    const own = check.handle;
    own(url); // runs: setup.handle
    return [first, second, check.inline?.(url)]; // runs: setup.inline
  };
}
`, "main.ts": `import { setup, again } from "./check";
import { routes } from "./routes";
async function main(url: string) {
  const check = await setup({ dir: "/d" });
  routes(check)(url);
  const adopted = await again();
  adopted.handle(url); // runs: setup.handle
  const kept = setup({ dir: "/kept" });
  (await kept).plain(url); // runs: setup.plain
  const value: any = await { now(path: string) { return path; } };
  value.now(url); // runs: main.now
}
main("/x");
`}, false},
		"go": {"go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "a.go": `package main

type Store struct{ Take func(id string) string }
type Context struct{ Store Store }

func take(id string) string { return id }
func MakeStore() Store      { return Store{Take: take} }

func byValue(c Context) string {
	return c.Store.Take("a") // runs: take
}

func byPointer(c *Context) string {
	return c.Store.Take("a") // runs: take
}

func main() {
	c := Context{Store: MakeStore()}
	byValue(c)
	byPointer(&c)
}
`}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rd := languageReader(t, tt.language, tt.files)
			type function struct{ Name, Place string }
			var res struct {
				Ops struct {
					Rows []struct {
						Place  string
						Callee []function
					}
				}
				Functions struct {
					Rows []struct {
						function
						Callers struct {
							Complete bool
							Rows     []struct{ Place string }
						}
					}
				}
			}
			askGQL(context.Background(), t, rd, newSession(t), `{ ops(op: [Call]) { rows(first: 1000) { place callee { name place } } }
				functions { rows(first: 1000) { name place callers { complete rows(first: 1000) { place } } } } }`, &res)
			want := marked(tt.files)
			require.NotEmpty(t, want)
			got, by, incomplete := map[string][]string{}, map[string][]string{}, map[string]bool{}
			for _, op := range res.Ops.Rows {
				if _, ok := want[op.Place]; !ok {
					continue
				}
				for _, c := range op.Callee {
					if c.Place != "" { // a function of the program, no library's
						got[op.Place] = append(got[op.Place], shortName(c.Name))
					}
				}
			}
			for _, f := range res.Functions.Rows {
				incomplete[shortName(f.Name)] = !f.Callers.Complete
				for _, c := range f.Callers.Rows {
					if _, ok := want[c.Place]; ok {
						by[c.Place] = append(by[c.Place], shortName(f.Name))
					}
				}
			}
			for place, fs := range want {
				slices.Sort(got[place])
				if tt.open {
					for _, f := range fs {
						require.True(t, incomplete[f], "the callers of %s, with %s, are not complete", f, place)
					}
				}
				slices.Sort(by[place])
				require.Equal(t, fs, got[place], "what runs at %s", place)
				require.Equal(t, fs, by[place], "the functions that have %s among their callers", place)
			}
			requireSidesAgree(t, rd)
		})
	}
}

// requireSidesAgree: every call has each function of the program that is a callee of it among its callers' calls, and is one of
// the operations with that callee, asked of the program and of the function the call is in; and the other way round.
func requireSidesAgree(t *testing.T, rd query.Reader) {
	t.Helper()
	ctx, session := context.Background(), newSession(t)
	type rows struct{ Rows []struct{ Place string } }
	var res struct {
		Ops struct {
			Rows []struct {
				Place  string
				Callee []struct{ Name, Place string }
			}
		}
		Functions struct {
			Rows []struct {
				Name    string
				Callers rows
			}
		}
	}
	askGQL(ctx, t, rd, session, `{ ops(op: [Call], tests: true) { rows(first: 1000) { place callee { name place } } }
		functions(tests: true) { rows(first: 1000) { name callers(tests: true) { rows(first: 1000) { place } } } } }`, &res)
	calls, callers := map[string][]string{}, map[string][]string{}
	for _, op := range res.Ops.Rows {
		for _, c := range op.Callee {
			if c.Place != "" {
				calls[c.Name] = append(calls[c.Name], op.Place)
			}
		}
	}
	require.NotEmpty(t, calls)
	for _, f := range res.Functions.Rows {
		for _, c := range f.Callers.Rows {
			callers[f.Name] = append(callers[f.Name], c.Place)
		}
	}
	for f, places := range calls {
		require.Subset(t, callers[f], places, "the callers of %s", f)
		var by struct {
			Ops       rows
			Functions struct {
				Rows []struct{ Ops rows }
			}
		}
		askGQL(ctx, t, rd, session, fmt.Sprintf(`{ ops(op: [Call], callee: [%q], tests: true) { rows(first: 1000) { place } }
			functions(tests: true) { rows(first: 1000) { ops(op: [Call], callee: [%[1]q]) { rows(first: 1000) { place } } } } }`, f), &by)
		var all, own []string
		for _, r := range by.Ops.Rows {
			all = append(all, r.Place)
		}
		for _, fn := range by.Functions.Rows {
			for _, r := range fn.Ops.Rows {
				own = append(own, r.Place)
			}
		}
		require.Subset(t, all, places, "ops with the callee %s", f)
		require.Subset(t, own, places, "each function's ops with the callee %s", f)
	}
}

// TestFieldCalls_everyLanguage: a function called through a value, where the language allows it a field of an object that is not
// told apart, has the call among its callers, and what stands on them does.
func TestFieldCalls_everyLanguage(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		language string
		files    map[string]string
	}{
		"go": {"go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "a.go": `package m

type Hooks struct{ Before func(id string) string }

func one(id string) string { return id }
func two(id string) string { return id + id }

func First() *Hooks  { return &Hooks{Before: one} }
func Second() *Hooks { return &Hooks{Before: two} }

func Use(h *Hooks) string {
	return h.Before("a") // runs: one, two
}
`}},
		"typescript": {"typescript", map[string]string{"tsconfig.json": objectFunctionsConfig, "package.json": `{"name": "m", "version": "1.0.0"}`,
			"a.ts": `export interface Hooks { before: (id: string) => string }
function one(id: string) { return id; }
function two(id: string) { return id + id; }
export const first = (): Hooks => ({ before: one });
export const second = (): Hooks => ({ before: two });
export function Use(h: Hooks) {
  return h.before("a"); // runs: one, two
}
`}},
		// a call of an attribute's function names no callee in Python, so the function is handed on
		"python": {"python", map[string]string{"m.py": `def one(id: str) -> str:
    return id


def two(id: str) -> str:
    return id + id


def Use(before) -> str:
    return before("a")  # runs: one, two


def first() -> str:
    return Use(one)


def second() -> str:
    return Use(two)
`}},
		"java": {"java", map[string]string{"m/Hooks.java": `package m;

import java.util.function.Function;

public class Hooks {
  public Function<String, String> before;

  static String one(String id) { return id; }
  static String two(String id) { return id + id; }

  public static Hooks first() { Hooks h = new Hooks(); h.before = Hooks::one; return h; }
  public static Hooks second() { Hooks h = new Hooks(); h.before = Hooks::two; return h; }

  public static String Use(Hooks h) {
    return h.before.apply("a"); // runs: first#0, second#0
  }
}
`}},
		"rust": {"rust", map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", "src/lib.rs": `pub struct Hooks {
    pub before: fn(u32) -> u32,
}

fn one(id: u32) -> u32 {
    id
}

fn two(id: u32) -> u32 {
    id * 2
}

pub fn first() -> Hooks {
    Hooks { before: one }
}

pub fn second() -> Hooks {
    Hooks { before: two }
}

pub fn Use(h: &Hooks) -> u32 {
    (h.before)(1) // runs: one, two
}
`}},
		"c++": {"c++", map[string]string{"a.cpp": `struct Hooks { int (*before)(int); };
static int one(int id) { return id; }
static int two(int id) { return id * 2; }
Hooks first() { Hooks h; h.before = one; return h; }
Hooks second() { Hooks h; h.before = two; return h; }
int Use(Hooks *h) {
  return h->before(1); // runs: one, two
}
`}},
		"ruby": {"ruby", map[string]string{"a.rb": `class Hooks
  attr_accessor :before
end

def first
  h = Hooks.new
  h.before = ->(id) { id }
  h
end

def Use(h)
  h.before.call("a")
end
Use(first)
`}},
		// and a call of a struct member's function none in Solidity: it is a variable of the contract
		"solidity": {"solidity", map[string]string{"A.sol": `// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

contract A {
    function(uint256) internal pure returns (uint256) before;

    function one(uint256 id) internal pure returns (uint256) { return id; }
    function two(uint256 id) internal pure returns (uint256) { return id * 2; }

    function first() external { before = one; }
    function second() external { before = two; }

    function Use() external view returns (uint256) {
        return before(1); // runs: one, two
    }
}
`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rd := languageReader(t, tt.language, tt.files)
			var res struct {
				Ops struct {
					Rows []struct {
						Place  string
						Callee []struct{ Name string }
					}
				}
				Functions struct {
					Rows []struct {
						Name              string
						TransitiveCallers struct{ Rows []struct{ Name string } }
					}
				}
			}
			askGQL(context.Background(), t, rd, newSession(t), `{ ops(op: [Call]) { rows(first: 1000) { place callee { name } } }
				functions { rows(first: 1000) { name transitiveCallers { rows(first: 1000) { name } } } } }`, &res)
			base := func(name string) string {
				return name[strings.LastIndexAny(name, ".:")+1:]
			}
			got := map[string][]string{}
			want := marked(tt.files)
			for _, op := range res.Ops.Rows {
				if _, ok := want[op.Place]; ok {
					for _, c := range op.Callee {
						got[op.Place] = append(got[op.Place], base(strings.SplitN(c.Name, "(", 2)[0]))
					}
					slices.Sort(got[op.Place])
				}
			}
			require.Equal(t, want, got)
			for _, f := range res.Functions.Rows {
				if n := base(strings.SplitN(f.Name, "(", 2)[0]); n == "one" || n == "two" {
					var above []string
					for _, c := range f.TransitiveCallers.Rows {
						above = append(above, base(strings.SplitN(c.Name, "(", 2)[0]))
					}
					require.Contains(t, above, "Use", "what reaches %s", n)
				}
			}
			requireSidesAgree(t, rd)

			// the lists and verdicts that go along the calls
			if len(want) == 0 {
				return // Ruby: the code does not say what runs
			}
			var on struct {
				Functions struct {
					Rows []struct {
						Name string
						Then struct{ Result string }
					}
					Cohorts []struct {
						Key  string
						Rows []struct{ Name string }
					}
				}
			}
			askGQL(context.Background(), t, rd, newSession(t), fmt.Sprintf(`{ functions(named: "Use", match: EndsWith) {
				rows { name then(callee: [%[1]q], claim: SomePath) { result } } cohorts(along: Calls, target: {callee: %[1]q}) { key rows { name } } } }`, anyRun(tt.files)), &on)
			require.NotEmpty(t, on.Functions.Rows)
			for _, f := range on.Functions.Rows {
				require.NotEqual(t, "Refuted", f.Then.Result, "whether %s comes to it", f.Name)
			}
			reached := map[string]int{}
			for _, c := range on.Functions.Cohorts {
				reached[c.Key] = len(c.Rows)
			}
			require.Equal(t, len(on.Functions.Rows), reached["reached"], reached)
		})
	}
}

// anyRun is the first function that the files' one marked call runs.
func anyRun(files map[string]string) string {
	for _, fs := range marked(files) {
		return fs[0]
	}
	return ""
}

// TestObjectFunctions_alias: a type alias of an object type is an interface by another syntax: its members are fields, listed with
// who writes and reads them, and its methods run what the objects of its shape hold.
func TestObjectFunctions_alias(t *testing.T) {
	t.Parallel()
	files := map[string]string{"tsconfig.json": objectFunctionsConfig, "package.json": `{"name": "m", "version": "1.0.0"}`,
		"types.ts": `export type Store<T> = { take(id: string): T; put: (id: string) => void };
type Named = { name: string };
export type Context = Named & { store: Store<string> };
`, "a.ts": `import type { Context, Store } from "./types";
const makeStore = (): Store<string> => ({ take(id) { return id; }, put: (id) => {} });
export const context: Context = { name: "c", store: makeStore() };
export function use(c: Context) {
  c.store.put("a"); // runs: makeStore.put
  return c.store.take("a"); // runs: makeStore.take
}
`}
	rd := languageReader(t, "typescript", files)
	type places struct{ Rows []struct{ Place string } }
	var res struct {
		Ops struct {
			Rows []struct {
				Place          string
				CalleeComplete bool
				Callee         []struct{ Name string }
			}
		}
		Fields struct {
			Rows []struct {
				Name             string
				Writers, Readers places
			}
		}
	}
	askGQL(context.Background(), t, rd, newSession(t), `{ ops(op: [Call], in: "a.ts") { rows { place calleeComplete callee { name } } }
		fields(named: "Context.store", match: EndsWith) { rows { name writers { rows { place } } readers { rows { place } } } } }`, &res)
	got := map[string][]string{}
	for _, op := range res.Ops.Rows {
		if op.Place == "a.ts:5" || op.Place == "a.ts:6" {
			require.False(t, op.CalleeComplete, "code outside may make a Store too")
			for _, c := range op.Callee {
				got[op.Place] = append(got[op.Place], shortName(c.Name))
			}
		}
	}
	require.Equal(t, marked(files), got)
	require.Len(t, res.Fields.Rows, 1)
	require.Equal(t, []struct{ Place string }{{"a.ts:3"}}, res.Fields.Rows[0].Writers.Rows)
	require.ElementsMatch(t, []struct{ Place string }{{"a.ts:5"}, {"a.ts:6"}}, res.Fields.Rows[0].Readers.Rows)
}

// shortName is a function's name without its module's.
func shortName(name string) string {
	for _, module := range []string{".ts.", ".js."} {
		if _, rest, ok := strings.Cut(name, module); ok {
			return rest
		}
	}
	return strings.TrimPrefix(name, "example.com/m.")
}
