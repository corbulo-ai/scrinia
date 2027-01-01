package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// callersKnown is, per function of a program whose name ends so, "open" or "N complete": whether its callers are all known. An open one of a
// class whose object is handed out says so in a gap.
func callersKnown(t *testing.T, h *heldfixture.Held, names ...string) map[string]string {
	t.Helper()
	var v struct {
		Functions struct {
			Rows []struct {
				Name    string
				Reached *bool
				Callers struct {
					Total    int
					Complete bool
					Gaps     []struct{ Kind, Reason, Read string }
				}
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ functions(synthetic: false) { rows(first: 200) { name reached callers { total complete gaps { kind reason read } } } } }`, &v)
	out := map[string]string{}
	for _, r := range v.Functions.Rows {
		for _, n := range names {
			if !strings.HasSuffix(r.Name, n) {
				continue
			}
			switch {
			case r.Callers.Complete && r.Callers.Total == 0:
				require.Equal(t, new(bool), r.Reached, n)
				out[n] = "none"
			case r.Callers.Complete:
				out[n] = "all known"
			default:
				out[n] = "open"
				require.Nil(t, r.Reached, n)
				require.True(t, slices.ContainsFunc(r.Callers.Gaps, func(g struct{ Kind, Reason, Read string }) bool {
					return g.Kind == "open_caller_set" && strings.Contains(g.Read, "an object of its class, or the function itself, is ")
				}), "%s: %v", n, r.Callers.Gaps)
			}
		}
	}
	return out
}

// Code outside the repository that is given an object may call the methods of its class, and no row of the graph states such a call: of none
// of them it is said that nobody calls it. Of an object that stays in the program, and of a method that the class marks as its own, it is.
func TestHandedOut(t *testing.T) {
	const classes = `import logging
from typing import Final

class Given:
    def filter(self, record):
        return True
    def _own(self):
        return 1

class Base:
    def up(self):
        return 1

class Derived(Base):
    def filter(self, record):
        return True
`
	for name, c := range map[string]struct {
		body string
		want map[string]string // what differs from: nobody calls it
	}{
		"argument":                      {"logging.getLogger().addFilter(Given())\n", map[string]string{"Given.filter": "open"}},
		"variable with an annotation":   {"g: Final = Given()\nh: Final = logging.StreamHandler()\nh.addFilter(g)\n", map[string]string{"Given.filter": "open"}},
		"inherited methods":             {"logging.getLogger().addFilter(Derived())\n", map[string]string{"Derived.filter": "open", "Base.up": "open"}},
		"through a function":            {"def install(f):\n    logging.getLogger().addFilter(f)\ninstall(Given())\n", map[string]string{"Given.filter": "open"}},
		"returned by a function":        {"def make():\n    return Given()\nlogging.getLogger().addFilter(make())\n", map[string]string{"Given.filter": "open"}},
		"parameter of a stated type":    {"def install(f: Given):\n    logging.getLogger().addFilter(f)\n", map[string]string{"Given.filter": "open"}},
		"field of an object":            {"class K:\n    def __init__(self):\n        self.g = Given()\n    def go(self):\n        logging.getLogger().addFilter(self.g)\nK().go()\n", map[string]string{"Given.filter": "open"}},
		"in a list":                     {"gs = []\ngs.append(Given())\nlogging.basicConfig(handlers=gs)\n", map[string]string{"Given.filter": "open"}},
		"field of the library's object": {"h = logging.StreamHandler()\nh.formatter = Given()\n", map[string]string{"Given.filter": "open"}},
		"the class itself":              {"logging.setLoggerClass(Given)\n", map[string]string{"Given.filter": "open"}},
		"to code that is not known":     {"def go(x):\n    x.use(Given())\n", map[string]string{"Given.filter": "open"}},
		"kept in a dictionary":          {"d = {}\nd[\"a\"] = Given()\n", map[string]string{"Given.filter": "open"}},
		"only made":                     {"g = Given()\nd: Final = Derived()\n", nil},
		"to the program's own function": {"def own(x):\n    return 1\nown(Given())\n", nil},
		"only looked at":                {"g = Given()\nprint(isinstance(g, Given), type(g), id(g))\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := map[string]string{"Given.filter": "none", "Given._own": "none", "Base.up": "none", "Derived.filter": "none"}
			for k, v := range c.want {
				want[k] = v
			}
			h := heldfixture.Hold(t, map[string]string{"app/__init__.py": "", "app/m.py": classes + c.body})
			require.Equal(t, want, callersKnown(t, h, "Given.filter", "Given._own", "Base.up", "Derived.filter"))
		})
	}
}

// What stands in a module that is private is private by that alone in Python: it says nothing of whether a method may be called on an object.
func TestHandedOut_privateModule(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"app/__init__.py": "", "app/_m.py": `import logging
class Given(logging.Filter):
    def filter(self, record):
        return True
class Apart:
    def filter(self, record):
        return True
logging.getLogger().addFilter(Given())
a = Apart()
`})
	require.Equal(t, map[string]string{"Given.filter": "open", "Apart.filter": "none"}, callersKnown(t, h, "Given.filter", "Apart.filter"))
}

// The same in TypeScript. A class without a constructor is not given away where an object of it is made.
func TestHandedOut_typescript(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"package.json": `{"name":"m","dependencies":{"somelib":"1.0.0"}}`, "src/m.ts": `import { use } from "somelib";
class Given { constructor(private n: number) {} handle(x: number) { return x; } private own() { return 1; } }
class Apart { handle(x: number) { return x; } }
use(new Given(1));
const a = new Apart();
`})
	require.Equal(t, map[string]string{"Given.handle": "open", "Given.own": "none", "Given.constructor": "all known", "Apart.handle": "none"},
		callersKnown(t, h, "Given.handle", "Given.own", "Given.constructor", "Apart.handle"))
}

// In Java outside code calls what a type that it knows declares: run, and toString. A method that only the program knows it cannot call.
func TestHandedOut_java(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldJava(t, map[string]string{"src/main/java/p/M.java": `package p;
class M {
  static class Given implements Runnable { public void run() {} void own() {} }
  public static void main(String[] a) { new Thread(new Given()).start(); }
}
`})
	require.Equal(t, map[string]string{"Given.own": "none"}, callersKnown(t, h, "Given.own"))
}
