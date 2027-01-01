package gql_test

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestTextReaders: two places that look at one text and differ in the case they take for the same, or in the form they look at, say so
// in every language: a pattern with and without the flag, a prefix looked for before and after another is taken off, and an
// equality without case.
func TestTextReaders(t *testing.T) {
	type op struct{ Literal, Source, Place *string }
	for name, test := range map[string]struct {
		hold   func(testing.TB, map[string]string) *heldfixture.Held
		files  map[string]string
		change string // what strip does
		byName bool   // the request has no type: its methods are known by their names
	}{
		"typescript": {heldfixture.Hold, map[string]string{"package.json": `{"name": "a"}`, "a.ts": `const guard = new RegExp('^/a(/.*)?$'); const route = new RegExp('^/a(/.*)?$', 'i');
const strip = (p: string) => p.replace(/^\/(en|fr)(?=\/)/, '');
export function serve(req: { url: string }) {
  if (guard.exec(req.url)) return 1;
  if (route.exec(req.url)) return 2;
  if (req.url.startsWith('/data/')) return 3;
  if (strip(req.url).startsWith('/data/')) return 4;
  return /^\/b/i.test(req.url);
}
`}, "Replaced", false},
		"go": {heldfixture.Hold, map[string]string{"go.mod": "module m\n\ngo 1.25\n", "a.go": "package m\n\nimport (\n\t\"regexp\"\n\t\"strings\"\n)\n\nvar guard = regexp.MustCompile(`^/a(/.*)?$`)\nvar route = regexp.MustCompile(`(?i)^/a(/.*)?$`)\n\nfunc strip(p string) string { return strings.TrimPrefix(p, \"/en\") }\n\nfunc Serve(url string) int {\n\tif guard.MatchString(url) {\n\t\treturn 1\n\t}\n\tif route.MatchString(url) {\n\t\treturn 2\n\t}\n\tif strings.HasPrefix(url, \"/data/\") {\n\t\treturn 3\n\t}\n\tif strings.HasPrefix(strip(url), \"/data/\") {\n\t\treturn 4\n\t}\n\tif strings.EqualFold(url, \"/b\") {\n\t\treturn 5\n\t}\n\treturn 0\n}\n"}, "PrefixRemoved", false},
		"python": {heldfixture.Hold, map[string]string{"a.py": `import re

GUARD = re.compile(r"^/a(/.*)?$")
ROUTE = re.compile(r"^/a(/.*)?$", re.IGNORECASE)


def strip(p):
    return p.removeprefix("/en")


def serve(req):
    if GUARD.match(req.url):
        return 1
    if ROUTE.match(req.url):
        return 2
    if req.url.startswith("/data/"):
        return 3
    if strip(req.url).startswith("/data/"):
        return 4
    return re.match("/b", "x", re.I)
`}, "PrefixRemoved", true},
		"java": {heldfixture.HoldJava, map[string]string{"m/A.java": `package m;

import java.util.regex.Pattern;

public class A {
  static final Pattern GUARD = Pattern.compile("^/a(/.*)?$");
  static final Pattern ROUTE = Pattern.compile("^/a(/.*)?$", Pattern.CASE_INSENSITIVE);

  static String strip(String p) { return p.replaceFirst("^/(en|fr)", ""); }

  static int serve(String url) {
    if (GUARD.matcher(url).matches()) return 1;
    if (ROUTE.matcher(url).matches()) return 2;
    if (url.startsWith("/data/")) return 3;
    if (strip(url).startsWith("/data/")) return 4;
    if (url.equalsIgnoreCase("/b")) return 5;
    return 0;
  }
}
`}, "Replaced", false},
		"ruby": {heldfixture.HoldRuby, map[string]string{"a.rb": `GUARD = %r{\A/a(/.*)?\z}
ROUTE = %r{\A/a(/.*)?\z}i

def strip(p) = p.delete_prefix("/en")

def serve(req)
  return 1 if GUARD.match?(req.url)
  return 2 if ROUTE.match?(req.url)
  return 3 if req.url.start_with?("/data/")
  return 4 if strip(req.url).start_with?("/data/")
  return 5 if req.url.casecmp?("/b")
end
`}, "PrefixRemoved", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := test.hold(t, test.files)
			var v struct {
				Ops struct {
					Rows []struct {
						Place    string
						Compares *struct {
							How     string
							Case    []string
							ByName  bool
							With    *op
							Changes []struct{ Kind string }
						}
						ChangesText *struct{ Kind string }
					}
				}
			}
			askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(op: [Call, OpaqueCall]) { rows(first: 100) { place changesText { kind }
  compares { how case byName with { literal } changes { kind } } } } }`, &v)
			var compares, changes, before []string
			byName := map[string]bool{}
			for _, r := range v.Ops.Rows {
				if r.ChangesText != nil {
					changes = append(changes, r.ChangesText.Kind)
				}
				if c := r.Compares; c != nil {
					with := ""
					if c.With != nil && c.With.Literal != nil {
						with = " " + *c.With.Literal
					}
					compares = append(compares, fmt.Sprintf("%s %s%s", c.How, strings.Join(c.Case, "+"), with))
					byName[c.How] = byName[c.How] || c.ByName
					for _, ch := range c.Changes {
						before = append(before, c.How+" after "+ch.Kind)
					}
				}
			}
			slices.Sort(compares)
			require.Equal(t, []string{test.change}, changes)
			require.Equal(t, []string{"Prefix after " + test.change}, before, "only the second reader of /data/ looks at the text after strip")
			last := map[string]string{"typescript": "Pattern Ignored /^\\/b/i", "python": "Pattern Ignored /b"}[name]
			want := []string{"Pattern Exact", "Pattern Ignored", "Prefix Exact /data/", "Prefix Exact /data/", cmp.Or(last, "Equal Ignored /b")}
			slices.Sort(want)
			require.Equal(t, want, compares)
			require.Equal(t, test.byName, byName["Prefix"] && name != "typescript")
		})
	}
}

// TestTextReaders_optionNotRead: whether a pattern ignores case is not guessed where an option decides it: the option is named.
func TestTextReaders_optionNotRead(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"package.json": `{"name": "a"}`, "a.ts": `export function f(url: string, flags: string) {
  return new RegExp('^/a', flags).test(url);
}
`})
	var v struct {
		Ops struct {
			Total int
			Rows  []struct {
				Compares struct {
					Case     []string
					CaseFrom *struct{ Place string }
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(text: [Compares]) { total rows { compares { case caseFrom { place } } } } }`, &v)
	require.Equal(t, 1, v.Ops.Total)
	require.Equal(t, []string{"NotRead"}, v.Ops.Rows[0].Compares.Case)
	require.NotNil(t, v.Ops.Rows[0].Compares.CaseFrom)
	require.Equal(t, "a.ts:2", v.Ops.Rows[0].Compares.CaseFrom.Place)
}

// beforePatternFlags is a graph made before the index read the flags of Ruby's patterns.
type beforePatternFlags struct{ query.Reader }

func (beforePatternFlags) PatternFlagsRecorded() bool { return false }

// TestTextReaders_indexWithoutPatternFlags: an index made before the flags behind a pattern of Ruby were read does not say that the
// pattern tells upper from lower case; one that ignores it by its own text still says so.
func TestTextReaders_indexWithoutPatternFlags(t *testing.T) {
	h := heldfixture.HoldRuby(t, map[string]string{"a.rb": `def f(path)
  return 1 if path.match?(/a/)
  return 2 if path.match?(/(?i)b/)
end
`})
	type row struct {
		Place    string
		Compares struct {
			Case     []string
			CaseFrom *struct{ Place string }
		}
	}
	ask := func(rd query.Reader) []row {
		var v struct{ Ops struct{ Rows []row } }
		askGQL(context.Background(), t, rd, newSession(t), `{ ops(text: [Compares]) { rows { place compares { case caseFrom { place } } } } }`, &v)
		slices.SortFunc(v.Ops.Rows, func(a, b row) int { return cmp.Compare(a.Place, b.Place) })
		return v.Ops.Rows
	}
	now, before := ask(h.Reader), ask(beforePatternFlags{h.Reader})
	require.Len(t, now, 2)
	require.Len(t, before, 2)
	require.Equal(t, []string{"Exact"}, now[0].Compares.Case)
	require.Equal(t, []string{"NotRead"}, before[0].Compares.Case)
	require.NotNil(t, before[0].Compares.CaseFrom)
	require.Equal(t, "a.rb:2", before[0].Compares.CaseFrom.Place)
	for _, rows := range [][]row{now, before} {
		require.Equal(t, []string{"Ignored"}, rows[1].Compares.Case)
	}
}

// TestTextReaders_unknownAndConstant: where a type is not known a set's member may be a text and is no null, and the text looked at is
// the variable, not the constant it is compared with.
func TestTextReaders_unknownAndConstant(t *testing.T) {
	type comparison struct {
		How  string
		Text struct{ Op string }
		With *struct{ Literal *string }
	}
	ask := func(h *heldfixture.Held) (out []comparison) {
		var v struct {
			Ops struct {
				Rows []struct{ Compares *comparison }
			}
		}
		askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(text: [Compares]) { rows { compares { how text { op } with { literal } } } } }`, &v)
		for _, r := range v.Ops.Rows {
			if r.Compares != nil {
				out = append(out, *r.Compares)
			}
		}
		return out
	}
	got := ask(heldfixture.Hold(t, map[string]string{"package.json": `{"name": "a"}`, "a.ts": `const tables = new Set<string>(['a']); const sizes = new Set<number>([1]);
export function f(x: any, n: number) { return tables.has(x.name) || sizes.has(n); }
`}))
	require.Len(t, got, 1, "%+v", got)
	require.Equal(t, "Member", got[0].How)
	got = ask(heldfixture.HoldRuby(t, map[string]string{"a.rb": `def f(x)
  h = { "a" => 1 }
  h.key?(:name) || h.key?([x, "b"]) || h.key?(x.name)
end
`}))
	require.Len(t, got, 1, "a symbol and a list are no texts: %+v", got)
	got = ask(heldfixture.HoldJava(t, map[string]string{"m/A.java": `package m;

public class A {
  static boolean f(String path) { return "/a".equals(path); }
}
`}))
	require.Len(t, got, 1)
	require.Equal(t, "Use", got[0].Text.Op)
	require.Equal(t, "/a", *got[0].With.Literal)
}

// TestTextReaders_otherValues: an equality of two objects, and a set of numbers, compare no text.
func TestTextReaders_otherValues(t *testing.T) {
	h := heldfixture.HoldJava(t, map[string]string{"m/A.java": `package m;

import java.util.Objects;
import java.util.Set;

public class A {
  static boolean f(Object a, Object b, String s, Set<Integer> ns, Integer n, Set<String> ss) {
    return Objects.equals(a, b) && ns.contains(n) && Objects.equals(s, b) && ss.contains(s);
  }
}
`})
	var v struct {
		Ops struct {
			Rows []struct{ Compares *struct{ How string } }
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(text: [Compares]) { rows { compares { how } } } }`, &v)
	var got []string
	for _, r := range v.Ops.Rows {
		if r.Compares != nil {
			got = append(got, r.Compares.How)
		}
	}
	slices.Sort(got)
	require.Equal(t, []string{"Equal", "Member"}, got)
	require.Len(t, v.Ops.Rows, 4)
}
