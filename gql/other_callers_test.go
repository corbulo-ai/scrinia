package gql_test

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestCallers_onlyOtherModules: of an exported function of a package that can be imported the callers in the repository are listed, and the
// list says that only another module could have one more; also where a main.go stands in the root. It does not say so where a library may
// call the function too.
func TestCallers_onlyOtherModules(t *testing.T) {
	t.Parallel()
	const kv = `package kv

import (
	"fmt"
	"net/http"
	"strings"
)

type User struct{ Name string }

type Store struct{ users map[string]*User }

type Told struct{ n int }

type Holder struct{ in Inner }

type Inner struct{ n int }

func New() *Store { return &Store{users: map[string]*User{}} }

func (s *Store) Save(u *User)  { s.users[u.Name] = u }
func (s *Store) Size() int     { return len(s.users) }
func (t Told) String() string  { return "told" }
func (i Inner) String() string { return "inner" }
func (i Inner) Twice() int     { return 2 * i.n }
func (t Told) Twice() int      { return 2 * t.n }

type Doer interface{ Do(n int) int }

type Job struct{}

func (Job) Do(n int) int    { return n }
func (Job) Again(n int) int { return n }

func doIt(d Doer) int { return d.Do(1) }

func Upper(r rune) rune { return r - 32 }

func Shout(s string) string { return strings.Map(Upper, s) }

func Serve(w http.ResponseWriter, r *http.Request) {}

func Listen() { http.HandleFunc("/", Serve) }

func Tell(t Told, h Holder) { fmt.Println(t, h) }

func hidden() int { return 1 }

func Shown() int { return hidden() }

func Run() {
	s := New()
	s.Save(&User{})
	s.Size()
	Tell(Told{}, Holder{Inner{}})
	_ = Told{}.String()
	_ = Inner{}.String()
	Inner{}.Twice()
	Told{}.Twice()
	doIt(Job{})
	Job{}.Again(1)
	Shout("a")
	Listen()
	Shown()
}
`
	const pkg = "m.example/m/kv."
	named := func(name string) []string { return []string{pkg + name} }
	open, whole := []string(nil), []string{"complete"}
	want := map[string][]string{"New": named("New"), "Store.Save": named("Store.Save"), "Store.Size": named("Store.Size"), "Shown": named("Shown"), "Shout": named("Shout"),
		"Told.String": open, "Inner.String": open, "Inner.Twice": named("Inner.Twice"), "Told.Twice": open, "Job.Again": named("Job.Again"), "Serve": open, "hidden": whole}
	for name, more := range map[string]map[string]string{
		"a library":             {},
		"a main.go in the root": {"main.go": "package main\n\nimport \"m.example/m/kv\"\n\nfunc main() { kv.Run() }\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"go.mod": "module m.example/m\n\ngo 1.22\n", "kv/kv.go": kv}
			maps.Copy(files, more)
			h := heldfixture.Hold(t, files)
			require.Empty(t, h.Failed)
			got := map[string][]string{}
			for f := range want {
				var out struct {
					Functions gqlRows[struct {
						Callers struct {
							Total            int
							Complete         bool
							OnlyOtherModules []string
						}
					}]
				}
				askGQL(t.Context(), t, h.Reader, newSession(t), `{ functions(named: "`+pkg+f+`", match: Exact) { rows { callers { total complete onlyOtherModules } } } }`, &out)
				require.Len(t, out.Functions.Rows, 1, f)
				c := out.Functions.Rows[0].Callers
				if f != "Serve" {
					require.Positive(t, c.Total, f)
				}
				if got[f] = c.OnlyOtherModules; c.Complete {
					got[f] = whole
				}
			}
			want := maps.Clone(want)
			if len(more) > 0 { // the index states that all callers are known, so no library is one; that a request comes to Serve is its entry
				want["Told.Twice"], want["Serve"] = named("Told.Twice"), named("Serve")
			}
			require.Equal(t, want, got)
		})
	}
}
