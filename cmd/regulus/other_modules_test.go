package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/component"
	"github.com/corbulo-ai/scrinia/verification/function"
)

const noOtherStore = "no other module brings a type of its own for m.Store"

// TestProveModels_onlyOtherModules: of a call through an interface that only the application or a module that imports it can implement, what
// the application has is followed, and the result says that it rests on no other module having a type of its own for it.
func TestProveModels_onlyOtherModules(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, method, stores, more string
		never, must                verification.Status
		says                       bool
	}{
		{"none of them comes there", "Save(u *User)", "", "", verification.Safe, verification.Safe, true},
		{"one of several comes there", "Save(u *User)", "burn()", "", verification.SafeIf, verification.Safe, true},
		{"a program that nobody imports", "Save(u *User)", "", "func main() { keep(disk{}) }\n", verification.Safe, verification.Safe, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			pkg := "m"
			if c.more != "" {
				pkg = "main"
			}
			h := hold(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "m.go": "package " + pkg + `

type User struct{ Name string }

type Store interface{ ` + c.method + ` }

type disk struct{}
type memory struct{}

func (disk) Save(u *User)   { ` + c.stores + ` }
func (memory) Save(u *User) {}

func begin()  {}
func finish() {}
func burn()   {}

func New(small bool) Store {
	if small {
		return memory{}
	}
	return disk{}
}

func keep(s Store) {
	begin()
	s.Save(nil)
	finish()
}

func Keep(s Store) { keep(s) }
` + c.more})
			m, _ := madeIn(t, h, 2, ruled, true)
			got := map[string]function.Judged{}
			for _, j := range judged(t, m) {
				got[j.Rule] = j
			}
			require.Len(t, got, 2)
			for rule, want := range map[string]verification.Status{"never": c.never, "must": c.must} {
				text := got[rule].Text()
				require.Equal(t, want, got[rule].Status, "%s\n%s", rule, text)
				require.Equal(t, c.says, strings.Contains(text, noOtherStore), "%s\n%s", rule, text)
				require.NotContains(t, text, "one of those that the graph gives for it")
			}
		})
	}
}

// TestOrder_onlyOtherModules: a call through such an interface while a lock is held runs what the application has, and the order of the
// lock rests on no other module having a type of its own for it.
func TestOrder_onlyOtherModules(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "m.go": `package m

import "sync"

type User struct{ Name string }

type Store interface{ Save(u *User) }

type disk struct{ last *User }

func (d *disk) Save(u *User) { d.last = u }

func New() Store { return &disk{} }

var mu sync.Mutex

func Keep(s Store) {
	mu.Lock()
	s.Save(nil)
	mu.Unlock()
}
`})
	lim, err := capacity.Effective(1<<30, 2)
	require.NoError(t, err)
	o, err := component.Read(t.Context(), lim, func() (component.Ask, error) { return componentAsker(t, rd), nil })
	require.NoError(t, err)
	require.Len(t, o.Locks, 1)
	require.Empty(t, o.Locks[0].Unknown)
	require.Equal(t, []string{"m.Store"}, slices.Clone(o.Locks[0].Others))
}

// TestCallers_noOtherModule: where a main.go stands in the root, the callers that the graph lists for an exported function are taken for all,
// and what is found rests on no other module calling it.
func TestCallers_noOtherModule(t *testing.T) {
	engine(t)
	t.Parallel()
	places := proofOf(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"main.go":    "package main\n\nimport \"example.com/m/lib\"\n\nfunc main() { println(lib.Good(7, 1)) }\n",
		"lib/lib.go": "package lib\n\nfunc Good(x, n int) int { return x / n }\n"}).Places
	require.Len(t, places, 1)
	require.Equal(t, verification.Safe, places[0].Status)
	var rests []string
	for _, a := range places[0].RestsOn {
		rests = append(rests, a.Text)
	}
	require.Contains(t, rests, "no other module calls example.com/m/lib.Good")
}
