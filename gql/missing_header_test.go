package gql_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// What a header that is not there declares is not known; the code around it is read.

type listed struct {
	Total    int
	Complete bool
	Gaps     []struct {
		Reason, Place, Read string
		Candidates          *struct {
			Rows []struct{ Name, Place string }
		}
	}
	Rows []struct{ Place string }
}

func (l listed) places() (out []string) {
	for _, r := range l.Rows {
		out = append(out, r.Place)
	}
	return out
}

func (l listed) gaps(t *testing.T) string {
	t.Helper()
	b, err := json.Marshal(l.Gaps)
	require.NoError(t, err)
	return string(b)
}

const listFields = `{ total complete gaps { reason place read candidates { rows { name place } } } rows(first: 100) { place } }`

func askHeld(t *testing.T, h *heldfixture.Held, doc string, v any) {
	t.Helper()
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	askGQL(context.Background(), t, h.Reader, sess, doc, v)
}

func callersOf(t *testing.T, h *heldfixture.Held, name string) listed {
	t.Helper()
	var got struct {
		Function struct{ Function struct{ Callers listed } }
	}
	askHeld(t, h, `{ function(name: "`+name+`") { function { callers `+listFields+` } } }`, &got)
	return got.Function.Function.Callers
}

func calleesOf(t *testing.T, h *heldfixture.Held, name string) listed {
	t.Helper()
	var got struct {
		Function struct{ Function struct{ Callees listed } }
	}
	askHeld(t, h, `{ function(name: "`+name+`") { function { callees `+listFields+` } } }`, &got)
	return got.Function.Function.Callees
}

// TestCallersWithAMissingHeader: a call among names and types nothing declares is a call like any other. Where the text
// around it cannot be read, the list of the callers is not complete and says where; a function that text does not name
// has all its callers.
func TestCallersWithAMissingHeader(t *testing.T) {
	const conn = "#include <event.h>\nstruct conn { int fd; };\nstatic void drive(struct conn *c) { c->fd = 1; }\nstatic void other(void) {}\n"
	const main = "int main(void) { struct conn c; one(&c); other(); return 0; }\n"
	for name, c := range map[string]struct {
		text     string
		want     []string
		complete bool
		at       string
	}{
		"a parameter and a constant": {"static void one(evutil_socket_t fd, void *a) { struct conn *c = a; if (fd != c->fd) return; for (int i = 0; i < EV_MAX; i++) drive(c); }\n",
			[]string{"a.c:5"}, true, ""},
		"a loop's head by a macro":     {"static void one(struct conn *c) { FOREACH(x, c) {\ndrive(c); } }\n", []string{"a.c:6"}, true, ""},
		"a word before a call":         {"static void one(struct conn *c) {\nCHECK drive(c); }\n", nil, false, "a.c:5"},
		"a jump into what is not read": {"static void one(struct conn *c) {\ngoto out; CHECK (c) (int) { out: drive(c); } }\n", nil, false, "a.c:5"},
		"names of other blocks":        {"static void one(struct conn *c) {\nCHECK drive(x); { int x = 1; CHECK drive(x); c->fd = x; } CHECK drive(x);\nint x = 2; c->fd = x; }\n", nil, false, "a.c:5"},
		"a head by a macro": {"static void one(struct conn *c) { drive(c); }\nHANDLER(int) two(struct conn *c) {\ndrive(c); return 0; }\n",
			[]string{"a.c:5"}, false, "init:a.c"},
	} {
		t.Run(name, func(t *testing.T) {
			h := heldfixture.Hold(t, map[string]string{"a.c": conn + c.text + main})
			got := callersOf(t, h, "drive")
			require.Equal(t, c.want, got.places())
			require.Equal(t, c.complete, got.Complete, got.gaps(t))
			if !c.complete {
				require.Contains(t, got.gaps(t), c.at)
				require.Contains(t, got.gaps(t), "MissingDependency")
			}
			rest := callersOf(t, h, "other")
			if c.at == "init:a.c" { // the text after that head is not read either, main with it, and it names other
				require.False(t, rest.Complete)
				return
			}
			require.Len(t, rest.Rows, 1)
			require.True(t, rest.Complete, rest.gaps(t))
			require.Empty(t, h.Failed)
		})
	}
}

// TestCallersOfABodyGivenUp: a C++ body with an error is given up as a whole, and may call anything.
func TestCallersOfABodyGivenUp(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"a.cc": `#include <event.hpp>
static void drive(int c) {}
static void one(int c) { drive(c); }
static void two(ev::Handle h) { drive(h.fd); }
int main() { one(1); two(0); return 0; }
`})
	got := callersOf(t, h, "drive")
	require.Equal(t, []string{"a.cc:3"}, got.places())
	require.False(t, got.Complete)
	require.Contains(t, got.gaps(t), "MissingDependency")
	require.Contains(t, got.gaps(t), "a.cc")
}

// TestCalleesWithAMissingHeader: what a function calls is read, and the text of it that is not is a gap at its place.
func TestCalleesWithAMissingHeader(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"a.c": `#include <q.h>
static int f(int a) { return a; }
static int g(int a) { return a; }
static int all(sock_t s, int n) {
  int r = f(LIMIT);
  switch (n) {
  case KIND_A: r = g(1); break;
  case KIND_B: return f(2);
  }
  return r + g(s);
}
static int part(int n) {
  CHECK f(n);
  return g(n);
}
int main(void) { return all(1, 2) + part(3); }
`})
	got := calleesOf(t, h, "all")
	require.Equal(t, 2, got.Total)
	require.True(t, got.Complete, got.gaps(t))
	got = calleesOf(t, h, "part")
	require.False(t, got.Complete)
	require.Contains(t, got.gaps(t), "a.c:13")

	var seen struct {
		Overview struct {
			Complete bool
			Gaps     []struct{ Reason, Read string }
		}
	}
	askHeld(t, h, `{ overview { complete gaps { reason read } } }`, &seen)
	require.False(t, seen.Overview.Complete)
	require.Len(t, seen.Overview.Gaps, 1)
	require.Contains(t, seen.Overview.Gaps[0].Read, "1 function with a part that was not read")
}

// TestValuesOfAMissingHeader: nothing is said of a name nothing declares, nor of what is worked out from it: no type,
// no value, no size. What unread text may set is not known after it, and its members' writers are not all known.
func TestValuesOfAMissingHeader(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"a.c": `#include <q.h>
struct conn { sock_t s; int n; int seen; int set; };
enum { FIRST = BASE, SECOND, THIRD = 3 };
static int size(void) { return sizeof(struct conn); }
static int limit(void) { return LIMIT + 1; }
static int second(void) { return SECOND; }
static int third(void) { return THIRD; }
static int after(struct conn *c) {
  int r = 1;
  CHECK read_into(&r, c->seen);
  c->set = 1;
  return r;
}
int main(void) { struct conn c; return size() + limit() + second() + third() + after(&c); }
`})
	returned := func(name string) (kinds []string, complete bool) {
		type value struct {
			Origins struct {
				Complete bool
				Rows     []struct{ Kind string }
			}
		}
		var got struct {
			Function struct {
				Function struct {
					Exits struct{ Rows []struct{ Returned []value } }
				}
			}
		}
		askHeld(t, h, `{ function(name: "`+name+`") { function { exits { rows { returned { origins { complete rows { kind } } } } } } } }`, &got)
		require.Len(t, got.Function.Function.Exits.Rows, 1, name)
		for _, v := range got.Function.Function.Exits.Rows[0].Returned {
			complete = v.Origins.Complete
			for _, o := range v.Origins.Rows {
				kinds = append(kinds, o.Kind)
			}
		}
		return kinds, complete
	}
	for _, name := range []string{"size", "limit", "second", "after"} {
		_, complete := returned(name)
		require.False(t, complete, name)
	}
	kinds, complete := returned("third")
	require.True(t, complete)
	require.Equal(t, []string{"Literal"}, kinds)

	var got struct {
		Seen, Set struct {
			Rows []struct{ Readers, Writers listed }
		}
	}
	askHeld(t, h, `{ seen: fields(named: "conn.seen") { rows { readers `+listFields+` writers `+listFields+` } } set: fields(named: "conn.set") { rows { readers `+listFields+` writers `+listFields+` } } }`, &got)
	require.False(t, got.Seen.Rows[0].Readers.Complete)
	require.False(t, got.Seen.Rows[0].Writers.Complete)
	require.True(t, got.Set.Rows[0].Writers.Complete, got.Set.Rows[0].Writers.gaps(t))
	require.Equal(t, []string{"a.c:11"}, got.Set.Rows[0].Writers.places())
}

// TestAnonymousMembersOfOneMacro: what one macro expands to has one place, and its anonymous members are several.
func TestAnonymousMembersOfOneMacro(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"m.h": `#define EITHER(a, b) union { int a; long b; }
#define FIELDS int v; EITHER(p, q); EITHER(r, s); struct { EITHER(t, u); EITHER(w, x); };
typedef struct Methods { FIELDS int z; } Methods;
`, "a.c": `#include "m.h"
int set(Methods *m) { m->p = 1; m->r = 2; m->w = 3; return m->x; }
`})
	require.Empty(t, h.Failed)
	var got struct{ Ops listed }
	askHeld(t, h, `{ ops(op: [FieldWrite], in: "a.c") `+listFields+` }`, &got)
	require.Equal(t, 3, got.Ops.Total)
}

// TestHeaderReadWithAndWithoutWhatItNeeds: two files include one header, and only the second has what the header needs.
// The header is as the second reads it, whichever comes first, also where the two see different members.
func TestHeaderReadWithAndWithoutWhatItNeeds(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{
		"list.h": "#define LINK(t) struct { t *next; }\ntypedef int handle_t;\n",
		"item.h": "struct item { int n; LINK(struct item) link; handle_t h; };\nstatic inline int of(handle_t h) { return h + 1; }\n",
		"a.c":    "#include \"item.h\"\nint a(void) { struct item i = {1}; return of(i.n); }\n",
		"b.c":    "#include \"list.h\"\n#include \"item.h\"\nint b(void) { struct item i = {1, {0}, 2}; return of(i.h); }\n",
	})
	require.Empty(t, h.Failed)
	var got struct {
		Fields struct{ Rows []struct{ Name string } }
	}
	askHeld(t, h, `{ fields(named: "item.", in: "item.h") { rows { name } } }`, &got)
	require.Len(t, got.Fields.Rows, 3)
	c := callersOf(t, h, "of")
	require.ElementsMatch(t, []string{"a.c:2", "b.c:3"}, c.places())
}

// TestHeaderReadAsCAndAsCPlusPlus: a header that a C and a C++ file include is as the C file reads it where the C++
// reading is given up.
func TestHeaderReadAsCAndAsCPlusPlus(t *testing.T) {
	const header = "#include <event.h>\nstatic void drive(int n) {}\nstatic inline void on(int n) {\n  if (n == EV_READ) drive(n);\n}\n"
	for _, names := range [][2]string{{"a.c", "b.cc"}, {"b.c", "a.cc"}} {
		h := heldfixture.Hold(t, map[string]string{"on.h": header, names[0]: "#include \"on.h\"\nint c(void) { on(1); return 0; }\n",
			names[1]: "#include \"on.h\"\nint cc() { on(1); return 0; }\n"})
		require.Empty(t, h.Failed)
		got := callersOf(t, h, "drive")
		require.Equal(t, []string{"on.h:4"}, got.places())
		require.True(t, got.Complete, got.gaps(t))
	}
}
