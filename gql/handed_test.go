package gql_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestCallers_handedToALibrary: a method that a library may call on a value it is handed is never said to have no callers. What nobody hands over, what
// the library cannot name, and what is only printed, where the print is the caller, keep a complete list.
func TestCallers_handedToALibrary(t *testing.T) {
	t.Parallel()
	const open = "a library is handed a value"
	cases := []struct {
		name, decl, use string
		want            map[string]bool // by method, whether its callers are open because a library is handed a value
	}{
		{"io.Writer", "type T struct{}\n\nfunc (T) Write(p []byte) (int, error) { return 0, nil }\n", "log.SetOutput(T{})", map[string]bool{"Write": true}},
		{"http.Handler by a pointer", "type T struct{}\n\nfunc (*T) ServeHTTP(w http.ResponseWriter, r *http.Request) {}\n", `http.Handle("/", &T{})`, map[string]bool{"ServeHTTP": true}},
		{"a field of a library's struct", "type T struct{}\n\nfunc (*T) ServeHTTP(w http.ResponseWriter, r *http.Request) {}\n", `(&http.Server{Handler: &T{}}).ListenAndServe()`, map[string]bool{"ServeHTTP": true}},
		{"sort.Interface", "type T []int\n\nfunc (t T) Len() int { return 0 }\nfunc (t T) Less(i, j int) bool { return false }\nfunc (t T) Swap(i, j int) {}\n", "sort.Sort(T{})", map[string]bool{"Len": true, "Less": true, "Swap": true}},
		{"heap.Interface, a part of it embedded", "type B []int\n\nfunc (B) Len() int { return 0 }\nfunc (B) Less(i, j int) bool { return false }\nfunc (B) Swap(i, j int) {}\n\ntype T struct{ B }\n\nfunc (*T) Push(x any) {}\nfunc (*T) Pop() any { return nil }\n", "heap.Init(&T{})", map[string]bool{"Push": true, "Pop": true, "Len": true}},
		{"flag.Value", "type T struct{}\n\nfunc (*T) String() string { return \"\" }\nfunc (*T) Set(s string) error { return nil }\n", `flag.Var(&T{}, "v", "")`, map[string]bool{"String": true, "Set": true}},
		{"an error", "type T struct{}\n\nfunc (T) Error() string { return \"\" }\nfunc (T) Is(err error) bool { return false }\n", "errors.Is(T{}, os.ErrExist)", map[string]bool{"Error": true, "Is": true}},
		{"through an interface of the program", "type T struct{}\n\nfunc (T) Write(p []byte) (int, error) { return 0, nil }\n\ntype sink interface{ io.Writer }\n\nfunc make2() sink { return T{} }\n", "log.SetOutput(make2())", map[string]bool{"Write": true}},
		{"by reflection, into any", "type T struct{}\n\nfunc (*T) Call(a int, b *int) error { return nil }\n", "rpc.Register(&T{})", map[string]bool{"Call": true}},
		{"inside a value that is encoded by another", "type T struct{}\n\nfunc (T) MarshalText() ([]byte, error) { return nil, nil }\nfunc (T) Help() {}\n\ntype Box struct{ In T }\n", "xml.Marshal(Box{})", map[string]bool{"MarshalText": true, "Help": false}},
		{"named by the text of a template", "type T struct{}\n\nfunc (T) Title() string { return \"\" }\n", `template.New("").Execute(os.Stdout, map[string]any{"All": []T{{}}})`, map[string]bool{"Title": true}},
		{"printed alone", "type T struct{}\n\nfunc (T) String() string { return \"\" }\nfunc (T) Help() {}\n", "fmt.Println(T{})", map[string]bool{"String": false, "Help": false}},
		{"never handed over", "type T struct{}\n\nfunc (T) Help() {}\n", "_ = T{}", map[string]bool{"Help": false}},
		{"a library's struct embedded", "type T struct{ http.Server }\n\nfunc (*T) Help() {}\n", "(&T{}).ListenAndServe()", map[string]bool{"Help": false}},
		{"a method that is not exported", "type T struct{}\n\nfunc (T) Write(p []byte) (int, error) { return 0, nil }\nfunc (T) help() {}\n", "log.SetOutput(T{})", map[string]bool{"Write": true, "help": false}},
		{"a signature no library can write", "type own struct{}\n\ntype T struct{}\n\nfunc (T) Write(p []byte) (int, error) { return 0, nil }\nfunc (T) Help(o own) {}\n", "log.SetOutput(T{})", map[string]bool{"Write": true, "Help": false}},
	}
	imports := map[string]string{"io.": "io", "log.": "log", "http.": "net/http", "sort.": "sort", "heap.": "container/heap", "flag.": "flag", "errors.": "errors", "os.": "os",
		"rpc.": "net/rpc", "xml.": "encoding/xml", "fmt.": "fmt", "template.": "text/template"}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var src strings.Builder
			src.WriteString("package main\n\n")
			for use, path := range imports {
				if strings.Contains(c.decl+" "+c.use, use) {
					src.WriteString("import \"" + path + "\"\n")
				}
			}
			src.WriteString("\n" + c.decl + "\nfunc main() { " + c.use + " }\n")
			h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "main.go": src.String()})
			require.Empty(t, h.Failed)
			var got struct {
				Functions struct {
					Rows []struct {
						Name    string
						Callers struct {
							Total    int
							Complete bool
							Gaps     []struct{ Reason, Read string }
						}
					}
				}
			}
			askHeld(t, h, `{ functions(in: "main.go") { rows(first: 100) { name callers { total complete gaps { reason read } } } } }`, &got)
			seen := 0
			for _, f := range got.Functions.Rows {
				want, asked := c.want[f.Name[strings.LastIndexByte(f.Name, '.')+1:]]
				if !asked {
					continue
				}
				seen++
				said := false
				for _, g := range f.Callers.Gaps {
					if strings.HasPrefix(g.Read, open) {
						said = true
						assert.Contains(t, []string{"OutsideCode", "Reflection"}, g.Reason) // the other where a rule says that it calls them by their names
					}
				}
				assert.Equal(t, want, said, "%s: %+v", f.Name, f.Callers)
				assert.False(t, want && f.Callers.Complete, f.Name)
			}
			require.Equal(t, len(c.want), seen)
		})
	}
}

// TestCallers_runByALibrary: a function that a library call is given and runs has that call as its caller, and is a callee of it.
func TestCallers_runByALibrary(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n",
		"main.go": "package main\n\nimport (\n\t\"slices\"\n\t\"sort\"\n\t\"strings\"\n\t\"sync\"\n)\n\nfunc up(a, b int) int { return a - b }\n\nfunc main() {\n\tvar once sync.Once\n\tonce.Do(func() {})\n\tsort.Slice([]int{1}, func(i, j int) bool { return i < j })\n\tslices.SortFunc([]int{1}, up)\n\tslices.SortFunc([]int{1}, func(a, b int) int { return a - b })\n\tnever := func() {}\n\t_ = never\n\tstrings.Map(func(r rune) rune { return r }, \"a\")\n}\n"})
	require.Empty(t, h.Failed)
	type place struct{ Place string }
	var got struct {
		Functions struct {
			Rows []struct {
				Name    string
				Callers struct {
					Total    int
					Complete bool
					Rows     []place
				}
			}
		}
		Ops struct {
			Rows []struct {
				Place  string
				Callee []struct{ Name string }
			}
		}
	}
	askHeld(t, h, `{ functions(in: "main.go") { rows(first: 100) { name callers { total complete rows { place } } } }
		ops(op: [Call], in: "main.go") { rows(first: 100) { place callee { name } } } }`, &got)
	want := map[string]string{"example.com/m.main.func1": "main.go:14", "example.com/m.main.func2": "main.go:15", "example.com/m.up": "main.go:16", "example.com/m.main.func3": "main.go:17", "example.com/m.main.func4": ""}
	for _, f := range got.Functions.Rows {
		if f.Name == "example.com/m.main.func5" {
			assert.False(t, f.Callers.Complete, "no rule says that strings.Map calls it")
		}
		at, asked := want[f.Name]
		if !asked {
			continue
		}
		delete(want, f.Name)
		if at == "" {
			assert.True(t, f.Callers.Total == 0 && f.Callers.Complete, "%s is called by nobody: %+v", f.Name, f.Callers)
			continue
		}
		assert.Equal(t, []place{{at}}, f.Callers.Rows, f.Name)
		called := false
		for _, o := range got.Ops.Rows {
			for _, c := range o.Callee {
				called = called || o.Place == at && c.Name == f.Name
			}
		}
		assert.True(t, called, "%s is a callee of the call at %s", f.Name, at)
	}
	require.Empty(t, want)
}

// TestCallers_throughATypeParameter: a call of a value whose type is a type parameter that stands for functions of one signature is a call of that value:
// what it runs has it as its caller. Where the constraint allows several signatures Go allows no such call.
func TestCallers_throughATypeParameter(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "main.go": `package main

type step interface{ ~func(int) error }

func direct[T any, F func(T) error](v T, f F) error { return f(v) }

func named[F step](f F) error { return f(1) }

func wrapped[T any, F func(T) error](f F) F { return func(v T) error { return f(v) } }

func each[F func(yield func(int) bool)](f F) {
	for range f {
	}
}

func main() {
	direct(1, func(int) error { return nil })
	named(func(int) error { return nil })
	wrapped[int](func(int) error { return nil })(1)
	each(func(yield func(int) bool) { yield(1) })
}
`})
	require.Empty(t, h.Failed)
	var got struct {
		Functions struct {
			Rows []struct {
				Name    string
				Callers struct{ Rows []struct{ Place string } }
			}
		}
		Ops struct{ Rows []struct{ Place string } }
	}
	askHeld(t, h, `{ functions(in: "main.go") { rows(first: 100) { name callers { rows { place } } } } ops(op: [OpaqueCall], in: "main.go") { rows { place } } }`, &got)
	require.Empty(t, got.Ops.Rows, "no call is left unread")
	at := map[string]string{}
	for _, f := range got.Functions.Rows {
		for _, c := range f.Callers.Rows {
			at[f.Name] += c.Place + " "
		}
	}
	require.Equal(t, "main.go:5 ", at["example.com/m.main.func1"])
	require.Equal(t, "main.go:7 ", at["example.com/m.main.func2"])
	require.Equal(t, "main.go:9 ", at["example.com/m.main.func3"])
	require.Equal(t, "main.go:12 ", at["example.com/m.main.func4"])
}

// TestCallers_besideAMissingModule: a function that a variable holds on one way, and a value of a module that is not there on another, is still run where the
// variable is called. Where the variable's own type is not known, its call is not read, and who calls what it holds is open.
func TestCallers_besideAMissingModule(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n\nrequire example.com/gone v1.0.0\n", "main.go": `package main

import (
	"os"

	"example.com/gone"
)

func main() {
	var done func()
	if len(os.Args) > 1 {
		z, _ := gone.New()
		done = z.Close
	} else {
		done = func() {}
	}
	done()

	get, _ := gone.Get()
	old := get
	get = func(i int) int { return old(i) }
	get(1)
}
`})
	var got struct {
		Functions struct {
			Rows []struct {
				Name    string
				Callers struct {
					Complete bool
					Rows     []struct{ Place string }
				}
			}
		}
	}
	askHeld(t, h, `{ functions(in: "main.go") { rows(first: 100) { name callers { complete rows { place } } } } }`, &got)
	seen := 0
	for _, f := range got.Functions.Rows {
		switch f.Name {
		case "example.com/m.main.func1":
			seen++
			require.Len(t, f.Callers.Rows, 1)
			require.Equal(t, "main.go:17", f.Callers.Rows[0].Place)
		case "example.com/m.main.func2":
			seen++
			require.False(t, f.Callers.Complete)
		}
	}
	require.Equal(t, 2, seen)
}
