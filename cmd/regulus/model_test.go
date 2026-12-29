package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/bindings"
	codemodel "github.com/corbulo-ai/scrinia/verification/model"
)

// noProgram are the entries that no program of the test can have, with the reason.
var noProgram = map[string]string{
	"CallCode": "only compilers before 0.5 have it",
}

const everyFunction = "{ functions { total complete rows(first: 1000) { name place } } }"

// answered notes what the graph answers.
type answered struct {
	sync.Mutex
	text []string
}

func (a *answered) has(entry string) bool {
	a.Lock()
	defer a.Unlock()
	return slices.ContainsFunc(a.text, func(s string) bool { return strings.Contains(s, `"`+entry+`"`) })
}

// modelsOf are the models that the command makes of a program.
func modelsOf(t *testing.T, language string, files map[string]string, width int, of string) (*made, *answered) {
	t.Helper()
	return modelsIn(t, hold(t, language, files), width, of)
}

func modelsIn(t *testing.T, h *heldfixture.Held, width int, of string) (*made, *answered) {
	t.Helper()
	return madeIn(t, h, width, of, false)
}

// madeIn are the models, or where they grow what each check begins with.
func madeIn(t *testing.T, h *heldfixture.Held, width int, of string, grows bool) (*made, *answered) {
	t.Helper()
	return madeFrom(t, h, width, of, grows, func(_, text string) string { return text })
}

// madeFrom makes them from the answers as changed gives them back, each with the operation that it is to.
func madeFrom(t *testing.T, h *heldfixture.Held, width int, of string, grows bool, changed func(operation, text string) string) (*made, *answered) {
	t.Helper()
	roles := testRoles(t)
	said := &answered{}
	asker := func(string) (verification.Ask, error) {
		sess, err := gql.OpenSession("")
		return withRoles(func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
			out, err := gql.Run(ctx, gql.Config{Reader: h.Reader, CallRoles: roles, Session: sess,
				Request: &gql.Request{Operation: operation, Variables: json.RawMessage(variables)}}, document, gql.JSON)
			said.Lock()
			out = changed(operation, out)
			said.text = append(said.text, out)
			said.Unlock()
			return []byte(out), err
		}), err
	}
	lim, err := capacity.Effective(int64(width)<<30, width)
	ok(t, err)
	m, err := beginModels(t.Context(), lim, asker, 1, of, grows, fixedNow)
	ok(t, err)
	return m, said
}

var (
	placed   = regexp.MustCompile(`\S+:\d+`)
	entrance = regexp.MustCompile(`^([A-Za-z_]+): (.*)$`)
)

// linesAt are the lines of the printed models by the place that they are of, with every step, for the text lists only those that a
// check rests on, and with the ways that go on from the last step of a block. All of a function is of its place too.
func linesAt(m *made) map[string][]string {
	out := map[string][]string{}
	for _, is := range m.Models {
		function := ""
		for _, line := range strings.Split(is.Text(), "\n") {
			if strings.HasPrefix(line, "function ") {
				before, _, _ := strings.Cut(line, ", begun by ")
				all := placed.FindAllString(before, -1)
				function = strings.TrimSuffix(all[len(all)-1], ",")
			} else if !strings.HasPrefix(line, " ") {
				function = ""
			}
			at := strings.TrimSuffix(strings.TrimSuffix(placed.FindString(line), ","), ":")
			out[at] = append(out[at], line)
			if function != at {
				out[function] = append(out[function], line)
			}
		}
		for _, p := range is.Procedures {
			for _, b := range p.Blocks {
				var ways []string
				for _, w := range b.Ways {
					if w.Kind == codemodel.Raise {
						continue
					}
					way := "way " + string(w.Kind)
					if w.When != codemodel.None {
						way += map[bool]string{true: " if ", false: " unless "}[w.Is] + cmp.Or(p.Values[w.When].Constant, "more")
					}
					ways = append(ways, way)
				}
				if b.Ends != "" {
					ways = []string{"no way on"}
				}
				out[p.Of.Place] = append(out[p.Of.Place], ways...)
				for i, st := range b.Steps {
					step := fmt.Sprintf("step %s %s", st.Does, st.Of.Name)
					if st.On != codemodel.None {
						step += " on " + is.State[st.On].Of.Name
					}
					out[st.Of.Place] = append(out[st.Of.Place], step)
					if i == len(b.Steps)-1 {
						out[st.Of.Place] = append(out[st.Of.Place], ways...)
					}
				}
			}
		}
	}
	return out
}

// saysUnsaid demands of each check whose line of the table leaves something unsaid that may make it fail that it rests on an
// open part which says so, unless what would break it is never so.
func saysUnsaid(t *testing.T, m *made) {
	t.Helper()
	lines := map[string]bindings.Binding{}
	for _, b := range bindings.Table() {
		if len(b.Checks) > 0 && b.Unsaid != "" {
			lines[b.Entry] = b
		}
	}
	for _, is := range m.Models {
		for _, c := range is.Checks {
			line, there := lines[c.By]
			if !there || slices.Contains(line.Harmless, c.Form) {
				continue
			}
			at := c.At[0]
			p := is.Procedures[at.Procedure]
			says := map[string]bool{}
			for _, o := range c.Open {
				says[is.Open[o].Why] = true
			}
			seen := map[int]bool{codemodel.None: true}
			for next := []int{c.If}; len(next) > 0; next = next[1:] {
				if seen[next[0]] {
					continue
				}
				seen[next[0]] = true
				v := p.Values[next[0]]
				if v.Open != codemodel.None {
					says[is.Open[v.Open].Why] = true
				}
				next = append(next, v.Args...)
			}
			asks := []string{line.Unsaid, line.Lacks}
			if line.Fails != nil && line.Fails.Besides != nil {
				asks = append(asks, line.Fails.Besides.Ask)
			}
			step := p.Blocks[at.Block].Steps[at.Step]
			known := step.Does == codemodel.Opens && step.Value != codemodel.None // how it says that it failed; else a number that stands there
			if c.If != codemodel.None {
				v := p.Values[c.If]
				known = known || v.Does == codemodel.Constant || len(v.Args) == 2 && p.Values[v.Args[0]].Does == codemodel.Constant
			}
			if !known && !slices.ContainsFunc(asks, func(why string) bool { return says[why] }) {
				t.Errorf("%s of %s at %s does not say what is unsaid of it: %q", c.Form, c.By, step.Of.Place, slices.Sorted(maps.Keys(says)))
			}
		}
	}
}

// chainOf are the functions beside the one at the place in the model that is made of it.
func chainOf(m *made, at string) string {
	for _, is := range m.Models {
		if is.From[0].Row[0].Place != at {
			continue
		}
		var out []string
		for _, p := range is.Procedures {
			if p.Of.Place != at {
				out = append(out, p.Of.Name[strings.LastIndex(p.Of.Name, ".")+1:])
			}
		}
		slices.Sort(out)
		return cmp.Or(strings.Join(out, ", "), "alone")
	}
	return "no model"
}

// TestModel: what the table says of each entry is what a model made of a program holds where the entry stands.
func TestModel(t *testing.T) {
	engine(t)
	t.Setenv("CPATH", repofile.Path(t, "cmd/regulus/testdata/sysinclude"))
	var mu sync.Mutex
	seen := map[string]bool{}
	t.Run("programs", func(t *testing.T) {
		for _, path := range heldfixture.Glob(t, repofile.Path(t, "cmd/regulus/testdata/models"), "*.txtar") {
			language := heldfixture.Name(path)
			t.Run(language, func(t *testing.T) {
				t.Parallel()
				a := heldfixture.Read(t, path)
				m, said := modelsOf(t, language, a.Files, 2, everyFunction)
				if to := os.Getenv("MODELS_TO"); to != "" {
					ok(t, os.WriteFile(to+language, []byte(m.text()), 0o600))
				}
				for _, f := range m.Failed {
					t.Errorf("%s %s has no model: %s", f.Row.Name, f.Row.Place, f.Why)
				}
				saysUnsaid(t, m)
				lines := linesAt(m)
				for file, text := range a.Files {
					for i, line := range strings.Split(text, "\n") {
						if _, chain, is := strings.Cut(line, " CHAIN "); is {
							chain, _, _ = strings.Cut(chain, " MODEL ")
							if got := chainOf(m, fmt.Sprintf("%s:%d", file, i+1)); got != chain {
								t.Errorf("%s:%d: the chain is %q, want %q", file, i+1, got, chain)
							}
						}
						_, mark, _ := strings.Cut(line, " MODEL ")
						entry, at := "", fmt.Sprintf("%s:%d", file, i+1)
						for _, want := range strings.Split(mark, " | ") {
							if named := entrance.FindStringSubmatch(want); named != nil {
								entry, want = named[1], named[2]
							}
							if want == "" {
								continue
							}
							text, not := strings.CutPrefix(want, "NOT ")
							if slices.ContainsFunc(lines[at], func(s string) bool { return strings.Contains(s, text) }) == not {
								t.Errorf("%s, %s: want %q, the model has\n%s", at, entry, want, strings.Join(lines[at], "\n"))
							}
							if entry != "" && !said.has(entry) {
								t.Errorf("%s: the graph answers no %s for the program", at, entry)
							}
							mu.Lock()
							seen[entry] = true
							mu.Unlock()
						}
					}
				}
			})
		}
	})
	uses := map[string]string{}
	for _, b := range bindings.Table() {
		if b.Acts != "" || len(b.Checks) > 0 || b.Fails != nil || b.Way != "" || b.New || b.Gives != "" || b.Keeps || b.Outside || b.Final || b.Message ||
			b.Mirrored != "" || b.Denies || b.Overflow != "" || b.Counts || b.Filled {
			uses[b.Entry] = b.List
		}
	}
	for _, entry := range slices.Sorted(maps.Keys(uses)) {
		if seen[entry] == (noProgram[entry] != "") {
			t.Errorf("%s of %s: a program shows what a model makes of it: %v, and that none can has the reason %q", entry, uses[entry], seen[entry], noProgram[entry])
		}
	}
}

// TestModel_rows: the rows of any document have models: here of tests of a parameter, and of what
// begins each round of a loop and what decides whether there is one. So have those of a kind of the map. They are the same however many are made at once.
func TestModel_rows(t *testing.T) {
	engine(t)
	a := heldfixture.Read(t, repofile.Path(t, "cmd/regulus/testdata/models/go.txtar"))
	h := hold(t, "go", a.Files)
	for name, c := range map[string]struct {
		document string
		rows     []string // of all models
		without  []string // why the others have none
		holds    string   // in the text
	}{
		"tests of a parameter": {`{ conditions(in: "chain/", kind: Compare, origin: ["Param"]) { total complete rows(first: 100) { operator tested: tests { local } } } }`,
			[]string{"Condition chain/chain.go:10", "Condition chain/chain.go:58"}, nil, ""},
		"rounds": {`query { loops(in: "main.go") { total complete rows { ...round } } }
			fragment round on Loop { region header { id } again: test { operator } }`,
			[]string{"Block", "Condition main.go:139", "Condition main.go:62"}, nil, ""},
		"a kind of the map":   {"lock", []string{"SyncObject chain/chain.go:26", "SyncObject ends.go:14", "SyncObject ends.go:18", "SyncObject main.go:18"}, nil, ""},
		"one of a kind":       {"lock chain/chain.go:26", []string{"SyncObject chain/chain.go:26"}, nil, ""},
		"a kind of variables": {"variable", []string{"Field main.go:27", "Field unsaid.go:18", "Field unsaid.go:67"}, nil, ""},
		"a kind of types": {"changing-type", []string{"Type chain/chain.go:25", "Type main.go:17"}, []string{"no candidate of the map: code of a library"},
			"check never (DivideByZero): Operator Quo chain/chain.go:38"},
		"a kind with no code": {"library", nil, []string{"it is no code: what holds of it is no question of how a program runs"}, ""},
		"a kind with some code": {"table", []string{"Op main.go:190", "Op main.go:191", "Op main.go:194"},
			[]string{"it is no code: what holds of it is no question of how a program runs"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			one, _ := modelsIn(t, h, 1, c.document)
			more, _ := modelsIn(t, h, 8, c.document)
			if one.text() != more.text() {
				t.Error("eight at once are other models than one after another")
			}
			var of, without []string
			for _, m := range one.Models {
				for _, f := range m.From {
					of = append(of, strings.TrimSpace(f.Row[0].Type+" "+f.Row[0].Place))
				}
				if !slices.ContainsFunc(m.Checks, func(c codemodel.Check) bool { return c.Form == codemodel.CheckAsked }) {
					continue
				}
				for _, o := range m.Open { // what should hold is asked: nobody knows what it depends on
					if needless := regexp.MustCompile("check does not depend|no check depends|no check asks|nothing that the check is about"); needless.MatchString(o.Why) {
						t.Errorf("%s %s: %s", o.About[0].Name, o.About[0].Place, o.Why)
					}
				}
			}
			for _, w := range one.Without {
				without = append(without, w.Why)
			}
			slices.Sort(of)
			if of = slices.Compact(of); !slices.Equal(of, c.rows) || !slices.Equal(without, c.without) || len(one.Failed) != 0 || !strings.Contains(one.text(), c.holds) {
				t.Errorf("models of %q, without %q, failed %v, and in them %q\n%s", of, without, one.Failed, c.holds, one.text())
			}
		})
	}
}
