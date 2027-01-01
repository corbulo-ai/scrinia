package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

const ownInterface = `package store

import "context"

type User struct{ Name string }

// Driver names a type of the repository: no library can have it.
type Driver interface {
	User(ctx context.Context, name string) (*User, error)
	Close() error
}

// Runner names none: a library's type may fit.
type Runner interface{ Run(addr ...string) error }

type mem struct{ users map[string]*User }

func (m *mem) User(ctx context.Context, name string) (*User, error) { return m.users[name], nil }
func (m *mem) Close() error                                         { return nil }

type once struct{}

func (once) Run(addr ...string) error { return nil }

func New() Driver { return &mem{} }

func Find(d Driver, name string) (*User, error) { return d.User(context.Background(), name) }

func Shut(d Driver) error { return d.Close() }

func Start(r Runner) error { return r.Run("a") }

func Both(d Driver, r Runner) error {
	if err := d.Close(); err != nil {
		return err
	}
	return r.Run("b")
}

var _ Runner = once{}
`

// calls are, per function, whether the callees of all below it are complete, and the interfaces that alone leave them open.
func calls(t *testing.T, files map[string]string) map[string]any {
	t.Helper()
	h := heldfixture.Hold(t, files)
	require.Empty(t, h.Failed)
	out := map[string]any{}
	for _, f := range []string{"Find", "Shut", "Start", "Both"} {
		var got struct {
			Functions gqlRows[struct {
				TransitiveCallees struct {
					Complete         bool
					OnlyOtherModules []string
					Gaps             []struct{ OnlyOtherModules []string }
				}
				Ops gqlRows[struct {
					CalleeComplete         bool
					CalleeOnlyOtherModules []string
				}]
			}]
		}
		askGQL(t.Context(), t, h.Reader, newSession(t), `{ functions(named: "store.`+f+`", match: EndsWith) { rows { transitiveCallees { complete onlyOtherModules gaps { onlyOtherModules } }
			ops(op: [Call]) { rows { calleeComplete calleeOnlyOtherModules } } } } }`, &got)
		require.Len(t, got.Functions.Rows, 1, f)
		c := got.Functions.Rows[0].TransitiveCallees
		if c.Complete {
			out[f] = "complete"
		} else {
			out[f] = c.OnlyOtherModules
		}
	}
	return out
}

// TestOnlyOtherModules: a call through an interface that no library can implement is open only for a module that imports this one, which
// the answer says beside complete; and it is closed where none can.
func TestOnlyOtherModules(t *testing.T) {
	t.Parallel()
	const mod = "module example.com/m\n\ngo 1.22\n"
	driver, none := []string{"example.com/m/store.Driver"}, []string(nil)
	open := map[string]any{"Find": driver, "Shut": driver, "Start": none, "Both": none}
	for name, tt := range map[string]struct {
		files map[string]string
		want  map[string]any
	}{
		"a library":             {map[string]string{}, open},
		"a tool below the root": {map[string]string{"cmd/m/main.go": "package main\n\nimport \"example.com/m/store\"\n\nfunc main() { store.Shut(store.New()) }\n"}, open},
		"a main.go in the root, and store can be imported": {map[string]string{"main.go": "package main\n\nimport \"example.com/m/store\"\n\nfunc main() { store.Shut(store.New()) }\n"}, open},
		"under internal": {map[string]string{"main.go": "package main\n\nimport \"example.com/m/internal/store\"\n\nfunc main() { store.Shut(store.New()) }\n"},
			map[string]any{"Find": "complete", "Shut": "complete", "Start": none, "Both": none}},
		"a file that is not read": {map[string]string{"other/o.go": "package other\n\nmethod (x) lost() {}\n"}, map[string]any{"Find": none, "Shut": none, "Start": none, "Both": none}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			at := "store/store.go"
			if name == "under internal" {
				at = "internal/store/store.go"
			}
			tt.files["go.mod"], tt.files[at] = mod, ownInterface
			require.Equal(t, tt.want, calls(t, tt.files))
		})
	}
}

const interfaces = `package store

import (
	"slices"
	"sync/atomic"
)

var _ = slices.Max[[]int]

type User struct{ Name string }
type Name = string

type Box interface { Load() *User; Store(u *User) }
type Cell interface { Get() *User; Load() *User }
type Named interface{ Set(n Name) error }
type Closer interface{ Close() error }
type Both interface { Cell; Closer }
type List[T any] interface { At(i int) *T }
type Users interface { At(i int) *User }

func Load(b Box) *User     { return b.Load() }
func Get(c Cell) *User     { return c.Get() }
func Set(n Named) error    { return n.Set("a") }
func Close(b Both) error   { return b.Close() }
func Item(l List[User]) *User { return l.At(1) }
func At(u Users) *User     { return u.At(1) }
`

// TestOnlyOtherModules_whatALibraryCanHave: a generic type of a library that is given a type of the repository names it in its methods, so
// an interface with those methods stays open; an alias is no type of the repository.
func TestOnlyOtherModules_whatALibraryCanHave(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		more string
		own  []string
	}{
		"nothing generic":                {"", []string{"Load", "Get", "Close", "At"}},
		"given the type":                 {"var last atomic.Pointer[User]\n", []string{"Get", "Close", "At"}},
		"given another type":             {"var last atomic.Pointer[Users]\n", []string{"Load", "Get", "Close", "At"}},
		"given what a type of ours is":   {"type Cache[T any] struct{ last atomic.Pointer[T] }\nvar users Cache[User]\n", []string{"Get", "Close", "At"}},
		"a function of the repository":   {"func First[T any](of []T) T { return of[0] }\nfunc One(u []*User) *User { return First(u) }\n", []string{"Load", "Get", "Close", "At"}},
		"a function that makes no type":  {"func Copy[T any](of []T) []T { return slices.Clone(of) }\n", []string{"Load", "Get", "Close", "At"}},
		"given what a function is given": {"func Keep[T any](v *T) { var last atomic.Pointer[T]; last.Store(v) }\nfunc KeepUser(u *User) { Keep(u) }\n", []string{"Get", "Close", "At"}},
		"a type of ours given another":   {"type Cache[T any] struct{ last atomic.Pointer[T] }\nvar users Cache[Users]\n", []string{"Load", "Get", "Close", "Item", "At"}},
		"a function given another":       {"func Keep[T any](v *T) { var last atomic.Pointer[T]; last.Store(v) }\nfunc KeepName(n *Name) { Keep(n) }\n", []string{"Load", "Get", "Close", "Item", "At"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			more := tt.more
			code := interfaces
			if slices.Contains(tt.own, "Item") { // nothing generic of the repository is given User
				code = strings.Replace(code, "l List[User]) *User { return l", "l Users) *User { return l", 1)
				require.NotContains(t, code, "List[User]")
			}
			if more == "" {
				more = "var _ atomic.Int32\n"
			}
			h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "store/store.go": code + more})
			require.Empty(t, h.Failed)
			var own []string
			for _, f := range []string{"Load", "Get", "Set", "Close", "Item", "At"} {
				var got struct {
					Functions gqlRows[struct {
						Ops gqlRows[struct {
							CalleeComplete         bool
							CalleeOnlyOtherModules []string
						}]
					}]
				}
				askGQL(t.Context(), t, h.Reader, newSession(t), `{ functions(named: "store.`+f+`", match: EndsWith) { rows { ops(op: [Call]) { rows { calleeComplete calleeOnlyOtherModules } } } } }`, &got)
				require.Len(t, got.Functions.Rows, 1, f)
				require.Len(t, got.Functions.Rows[0].Ops.Rows, 1, f)
				c := got.Functions.Rows[0].Ops.Rows[0]
				require.False(t, c.CalleeComplete, f)
				if len(c.CalleeOnlyOtherModules) > 0 {
					own = append(own, f)
				}
			}
			require.Equal(t, tt.own, own)
		})
	}
}

// TestOnlyOtherModules_aStructThatEmbedsTheInterface: a struct with the interface in it has its methods without a body of its own, and
// what they run is an implementation of the same interface, which the list has. Of another interface with such a method it may have others.
func TestOnlyOtherModules_aStructThatEmbedsTheInterface(t *testing.T) {
	t.Parallel()
	const code = `package store

type User struct{ Name string }

type Driver interface {
	User(name string) (*User, error)
	Save(u *User) error
}

type Reader interface{ User(name string) (*User, error) }

type mem struct{ users map[string]*User }

func (m *mem) User(name string) (*User, error) { return m.users[name], nil }
func (m *mem) Save(u *User) error              { m.users[u.Name] = u; return nil }

type only struct{}

func (only) User(name string) (*User, error) { return nil, nil }

func New() Driver { return &mem{} }

func Find(d Driver) (*User, error) { u, err := d.User("a"); return u, err }

`
	for name, tt := range map[string]struct {
		more string
		want []string
	}{
		"the same interface": {"type counted struct{ Driver; n int }\n\nfunc (c *counted) Save(u *User) error { c.n++; return c.Driver.Save(u) }\n\nfunc Counted(d Driver) Driver { return &counted{Driver: d} }\n",
			[]string{"example.com/m/store.Driver"}},
		"in an application": {"var all = map[string]any{}\n\nfunc Keep(name string, v any) { all[name] = v }\n", []string{"example.com/m/store.Driver"}},
		"another interface": {"type split struct{ Reader }\n\nfunc (split) Save(u *User) error { return nil }\n\nfunc Split(r Reader) Driver { return split{r} }\n\nfunc Only() Driver { return split{only{}} }\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "store/store.go": code + tt.more}
			if strings.HasPrefix(name, "in an application") {
				files["main.go"] = "package main\n\nimport \"example.com/m/store\"\n\nfunc main() { store.Keep(\"a\", nil); store.Find(\"a\"); store.New() }\n"
				files["store/store_test.go"] = "package store\n\nimport \"testing\"\n\ntype slow struct{ Driver }\n\nfunc (slow) Save(u *User) error { return nil }\n\nfunc TestSlow(t *testing.T) { _, _ = slow{New()}.User(\"b\") }\n"
				files["store/store.go"] = strings.Replace(files["store/store.go"], "Find(d Driver) (*User, error) { u, err := d.", "Find(name string) (*User, error) { u, err := all[name].(Driver).", 1)
			}
			h := heldfixture.Hold(t, files)
			require.Empty(t, h.Failed)
			var got struct {
				Functions gqlRows[struct {
					TransitiveCallees struct{ OnlyOtherModules []string }
					Ops               gqlRows[struct {
						CalleeComplete         bool
						CalleeOnlyOtherModules []string
					}]
				}]
			}
			askGQL(t.Context(), t, h.Reader, newSession(t), `{ functions(named: "store.Find", match: EndsWith) { rows { transitiveCallees { onlyOtherModules } ops(op: [Call]) { rows { calleeComplete calleeOnlyOtherModules } } } } }`, &got)
			require.Len(t, got.Functions.Rows, 1)
			require.Len(t, got.Functions.Rows[0].Ops.Rows, 1)
			require.False(t, got.Functions.Rows[0].Ops.Rows[0].CalleeComplete)
			require.Equal(t, tt.want, got.Functions.Rows[0].Ops.Rows[0].CalleeOnlyOtherModules)
			require.Equal(t, tt.want, got.Functions.Rows[0].TransitiveCallees.OnlyOtherModules)
		})
	}
}
