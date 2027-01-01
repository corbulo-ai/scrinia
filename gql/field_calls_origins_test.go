package gql_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestFieldCalls_values: what a function kept in a field is given, and what it gives, goes through the calls that run it: origins
// of its parameter are the arguments of these calls, and a value it returns reaches where their result is used.
func TestFieldCalls_values(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		language        string
		files           map[string]string
		given, returned string // the places of the literal that the call gives, and of the function that gets its result
	}{
		"go": {"go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

type Hooks struct{ Before func(id string) string }

func sink(id string)      {}
func used(result string)  {}
func one(id string) string {
	sink(id)
	return "result"
}

func First() *Hooks { return &Hooks{Before: one} }

func Use(h *Hooks) {
	used(h.Before("given"))
}
`}, "a.go:15", "a.go:6"},
		"typescript": {"typescript", map[string]string{"tsconfig.json": objectFunctionsConfig, "package.json": `{"name": "m", "version": "1.0.0"}`,
			"a.ts": `export interface Hooks { before: (id: string) => string }
function sink(id: string) {}
function used(result: string) {}
function one(id: string) {
  sink(id);
  return "result";
}
export const first = (): Hooks => ({ before: one });
export function use(h: Hooks) {
  used(h.before("given"));
}
`}, "a.ts:10", "a.ts:3"},
		"rust": {"rust", map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", "src/lib.rs": `pub struct Hooks {
    pub before: fn(&'static str) -> &'static str,
}

fn sink(_id: &'static str) {}
fn used(_result: &'static str) {}
fn one(id: &'static str) -> &'static str {
    sink(id);
    "result"
}

pub fn first() -> Hooks {
    Hooks { before: one }
}

pub fn run(h: &Hooks) {
    used((h.before)("given"));
}
`}, "src/lib.rs:17", "src/lib.rs:6"},
		"c++": {"c++", map[string]string{"a.cpp": `struct Hooks { const char *(*before)(const char *); };
static void sink(const char *id) {}
static void used(const char *result) {}
static const char *one(const char *id) {
  sink(id);
  return "result";
}
Hooks *first() { Hooks *h = new Hooks; h->before = one; return h; }
void use(Hooks *h) {
  used(h->before("given"));
}
`}, "a.cpp:10", "a.cpp:3"},
		"java": {"java", map[string]string{"m/Hooks.java": `package m;

import java.util.function.Function;

public class Hooks {
  public Function<String, String> before;

  static void sink(String id) {}
  static void used(String result) {}
  static String one(String id) {
    sink(id);
    return "result";
  }

  public static Hooks first() { Hooks h = new Hooks(); h.before = Hooks::one; return h; }

  public static void use(Hooks h) {
    used(h.before.apply("given"));
  }
}
`}, "m/Hooks.java:18", "m/Hooks.java:9"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rd := languageReader(t, tt.language, tt.files)
			type list struct {
				Rows []struct {
					Origins struct {
						Complete bool
						Rows     []struct {
							Kind string
							At   *struct{ Place string }
						}
					}
				}
			}
			var res struct {
				Sink list
				Lits struct {
					Rows []struct {
						Reach struct{ Rows []struct{ Place string } }
					}
				}
			}
			askGQL(context.Background(), t, rd, newSession(t), `{ sink: ops(op: [Call], callee: ["sink"]) { rows { origins(argument: 0) { complete rows { kind at { place } } } } }
				lits: ops(literal: "result") { rows { reach { rows { place } } } } }`, &res)
			require.Len(t, res.Sink.Rows, 1)
			from := map[string]string{}
			for _, o := range res.Sink.Rows[0].Origins.Rows {
				if o.At != nil {
					from[o.At.Place] = o.Kind
				}
			}
			require.Equal(t, "Literal", from[tt.given], from)
			if tt.language != "java" { // there the call is one of an interface, and its answer the dispatch's
				require.False(t, res.Sink.Rows[0].Origins.Complete, "other calls may run it")
			}
			require.Len(t, res.Lits.Rows, 1)
			var to []string
			for _, r := range res.Lits.Rows[0].Reach.Rows {
				to = append(to, r.Place)
			}
			require.Contains(t, to, tt.returned)
		})
	}
}

// TestFieldCalls_valuesOfTheField: a function gets what the calls of its own field give, never what those of the field beside it do.
func TestFieldCalls_valuesOfTheField(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

type Hooks struct{ Before, After func(id string) }

func sinkOne(id string) {}
func sinkTwo(id string) {}
func one(id string)     { sinkOne(id) }
func two(id string)     { sinkTwo(id) }

func First() *Hooks { return &Hooks{Before: one, After: two} }

func Use(h *Hooks) {
	h.Before("a")
	h.After("b")
}
`})
	require.Equal(t, []string{"a.go:13"}, literalsOf(t, rd, "sinkOne"))
	require.Equal(t, []string{"a.go:14"}, literalsOf(t, rd, "sinkTwo"))
}

// TestFieldCalls_valueNotGiven: in JavaScript a call may leave a parameter out. Its origins are then not known to be all, where
// they are none.
func TestFieldCalls_valueNotGiven(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "typescript", map[string]string{"tsconfig.json": objectFunctionsConfig, "package.json": `{"name": "m", "version": "1.0.0"}`,
		"a.js": `function sink(id) {}
let run = () => 1;
export function use(big) {
  if (big) { run = (a, b) => { sink(a); return 2; }; }
  return run();
}
class Box {
  constructor() { this.go = () => 1; }
  set() { this.go = (a, b) => { sink(b); }; }
  call() { return this.go("given"); }
}
const box = new Box(); box.set(); box.call();
`})
	type list struct {
		Rows []struct {
			Place   string
			Origins struct {
				Total    int
				Complete bool
			}
		}
	}
	var res struct{ Ops list }
	askGQL(context.Background(), t, rd, newSession(t), `{ ops(op: [Call], callee: ["sink"]) { rows { place origins(argument: 0) { total complete } } } }`, &res)
	require.Len(t, res.Ops.Rows, 2)
	for _, r := range res.Ops.Rows {
		require.False(t, r.Origins.Total == 0 && r.Origins.Complete, "%s: none, and all", r.Place)
	}
}

// literalsOf are the places of the literals that argument 0 of the one call of function name comes from.
func literalsOf(t *testing.T, rd query.Reader, name string) []string {
	t.Helper()
	var res struct {
		Ops struct {
			Rows []struct {
				Origins struct {
					Rows []struct {
						Kind string
						At   *struct{ Place string }
					}
				}
			}
		}
	}
	askGQL(context.Background(), t, rd, newSession(t), fmt.Sprintf(`{ ops(op: [Call], callee: [%q]) { rows { origins(argument: 0) { rows { kind at { place } } } } } }`, name), &res)
	require.Len(t, res.Ops.Rows, 1)
	var out []string
	for _, o := range res.Ops.Rows[0].Origins.Rows {
		if o.Kind == "Literal" {
			out = append(out, o.At.Place)
		}
	}
	return out
}
