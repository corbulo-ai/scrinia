package memgraph_test

import (
	"maps"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
)

// TestOtherModules_aFunctionThatIsOnlyDeclared: a call of a function that is declared and nowhere defined leads to a declaration, which is
// no node of the call layer. A gap at it names no interface.
func TestOtherModules_aFunctionThatIsOnlyDeclared(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"package.json": `{"name": "m"}`,
		"make.d.ts": "export declare function outside(n: number): number;\n",
		"a.ts":      "import { lost } from \"lib\";\nimport { outside } from \"./make\";\n\nexport const made = lost.create({ a: 1 });\n\nexport function run(): number {\n\treturn outside(1);\n}\n",
		"b.ts":      "import { made } from \"./a\";\n\nexport function run() {\n\treturn made(async () => 1);\n}\n"})
	require.Empty(t, h.Failed)
	named, calls := memgraph.OtherModulesOfDeclared(h.Graph)
	require.Positive(t, calls, "a call leads to a declaration")
	require.Empty(t, named)
}

// TestClosedInterfaces: which interfaces no other module can bring a type to. Each program has one with the same two methods, and what is
// beside it decides.
func TestClosedInterfaces(t *testing.T) {
	t.Parallel()
	const (
		user = "type User struct{ Name string }\n\ntype mem struct{}\n\nfunc (mem) Save(u *User) error { return nil }\nfunc (mem) Load() *User { return nil }\n\n"
		body = "Save(u *User) error; Load() *User }\n\n"
		uses = "func use(s store) error { return s.Save(nil) }\n\nfunc begin() error { return use(mem{}) }\n\n"
	)
	for name, tt := range map[string]struct {
		dir, pkg, code string
		more           map[string]string
		closed         []string
	}{
		"in package main": {"", "main", user + "type Store interface{ " + body + "func Use(s Store) error { return s.Save(nil) }\n\nfunc main() { Use(mem{}) }\n", nil, []string{"m.example/m.Store"}},
		"exported, beside a main.go in the root": {"kv", "kv", user + "type Store interface{ " + body + "func use(s Store) error { return s.Save(nil) }\n\nfunc Begin() error { return use(mem{}) }\n",
			map[string]string{"main.go": "package main\n\nimport \"m.example/m/kv\"\n\nfunc main() { kv.Begin() }\n"}, nil},
		"exported, beside a generator that is a main of its own": {"kv", "kv", user + "type Store interface{ " + body + "func use(s Store) error { return s.Save(nil) }\n\nfunc Begin() error { return use(mem{}) }\n",
			map[string]string{"kv/gen.go": "//go:build ignore\n\npackage main\n\nfunc main() {}\n"}, nil},
		"in package main, with a test of its own package": {"", "main", user + "type Store interface{ " + body + "func Use(s Store) error { return s.Save(nil) }\n\nfunc main() { Use(mem{}) }\n",
			map[string]string{"a_test.go": "package main_test\n\nimport \"testing\"\n\nfunc TestNothing(t *testing.T) {}\n"}, []string{"m.example/m.Store"}},
		"unexported, and nothing leads to it": {"kv", "kv", user + "type store interface{ " + body + uses + "type Kept struct{ s store }\n\nfunc New() *Kept { return &Kept{mem{}} }\n\nfunc (k *Kept) Run() error { return use(k.s) }\n", nil, []string{"m.example/m/kv.store"}},
		"an exported function takes it":       {"kv", "kv", user + "type store interface{ " + body + uses + "func Run(s store) error { return use(s) }\n", nil, nil},
		"an exported field holds it":          {"kv", "kv", user + "type store interface{ " + body + uses + "type Kept struct{ S store }\n\nfunc (k *Kept) Run() error { return use(k.S) }\n", nil, nil},
		"an exported map holds it":            {"kv", "kv", user + "type store interface{ " + body + uses + "type all map[string]store\n\nvar All = all{}\n\nfunc Run() error { return use(All[\"a\"]) }\n", nil, nil},
		"an exported method of what a function gives takes it": {"kv", "kv", user + "type store interface{ " + body + uses +
			"type server struct{ s store }\n\nfunc (v *server) Set(s store) { v.s = s }\n\nfunc (v *server) Run() error { return use(v.s) }\n\nfunc New() *server { return &server{} }\n", nil, nil},
		"a value is asserted to be one":        {"kv", "kv", user + "type store interface{ " + body + uses + "func Run(v any) error {\n\tif s, ok := v.(store); ok {\n\t\treturn use(s)\n\t}\n\treturn nil\n}\n", nil, nil},
		"an exported one has all its methods":  {"kv", "kv", user + "type store interface{ " + body + uses + "type Wide interface{ Save(u *User) error; Load() *User; Close() }\n\nfunc Run(w Wide) error { return use(w) }\n", nil, nil},
		"an exported one has some of them":     {"kv", "kv", user + "type store interface{ " + body + uses + "type Narrow interface{ Load() *User }\n\nfunc Run(n Narrow) *User { return n.Load() }\n", nil, []string{"m.example/m/kv.store"}},
		"an exported type has it by embedding": {"kv", "kv", user + "type store interface{ " + body + uses + "type Wide interface{ store; Close() }\n\nfunc Run(w Wide) error { return use(w) }\n", nil, nil},
		"under internal, nothing leads to it":  {"internal/kv", "kv", user + "type Store interface{ " + body + "func Use(s Store) error { return s.Save(nil) }\n\nfunc Begin() error { return Use(mem{}) }\n", nil, []string{"m.example/m/internal/kv.Store"}},
		"under internal, a function outside takes it": {"internal/kv", "kv", user + "type Store interface{ " + body + "func Use(s Store) error { return s.Save(nil) }\n",
			map[string]string{"api/api.go": "package api\n\nimport \"m.example/m/internal/kv\"\n\nfunc Run(s kv.Store) error { return kv.Use(s) }\n"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"go.mod": "module m.example/m\n\ngo 1.22\n", filepath.Join(tt.dir, "a.go"): "package " + tt.pkg + "\n\n" + tt.code}
			maps.Copy(files, tt.more)
			h := heldfixture.Hold(t, files)
			require.Empty(t, h.Failed)
			require.Equal(t, tt.closed, memgraph.ClosedInterfaces(h.Graph))
		})
	}
}

// TestClosedInterfaces_aDriverThatImportsBack: a module that the program loads may import another package of the repository, and then its type
// has methods that name the repository's types. Only a type of package main it cannot name, for nobody imports that.
func TestClosedInterfaces_aDriverThatImportsBack(t *testing.T) {
	t.Parallel()
	const dir = "go/example.com/driver/@v/v1.0.0/"
	libs := map[string]string{dir + "go.mod": "module example.com/driver\n\ngo 1.22\n\nrequire m.example/m v1.0.0\n", dir + "VERIFIED": "h1:driver=\n",
		dir + "lib.go": "package driver\n\nimport \"m.example/m/kv\"\n\ntype Remote struct{}\n\nfunc (Remote) Save(u *kv.User) error { return nil }\n\nfunc New() Remote { return Remote{} }\n\nfunc Any() any { return Remote{} }\n"}
	const kv = "package kv\n\ntype User struct{ Name string }\n"
	const head = "package main\n\nimport (\n\t\"example.com/driver\"\n\t\"m.example/m/kv\"\n)\n\ntype mem struct{}\n\nfunc (mem) Save(u *kv.User) error { return nil }\n\ntype Store interface{ Save(u *kv.User) error }\n\nfunc use(s Store) error { return s.Save(nil) }\n\n"
	for name, tt := range map[string]struct {
		files  map[string]string
		closed []string
	}{
		"main is handed the driver's type": {map[string]string{"main.go": head + "func main() {\n\tuse(mem{})\n\tuse(driver.New())\n}\n"}, nil},
		"main asserts it from an any":      {map[string]string{"main.go": head + "func main() {\n\tuse(mem{})\n\tuse(driver.Any().(Store))\n}\n"}, nil},
		"a wider interface leads to it": {map[string]string{"main.go": head +
			"type Wide interface{ Save(u *kv.User) error; String() string }\n\nfunc main() {\n\tuse(mem{})\n\tif w, ok := driver.Any().(Wide); ok {\n\t\tuse(w)\n\t}\n}\n"}, nil},
		"it names a type of package main": {map[string]string{"main.go": "package main\n\nimport \"example.com/driver\"\n\ntype job struct{}\n\ntype mem struct{}\n\nfunc (mem) Run(j *job) error { return nil }\n\n" +
			"type Runner interface{ Run(j *job) error }\n\nfunc use(r Runner) error { return r.Run(nil) }\n\nfunc main() {\n\tuse(mem{})\n\tif r, ok := driver.Any().(Runner); ok {\n\t\tuse(r)\n\t}\n}\n"}, []string{"m.example/m.Runner"}},
		"under internal, beside a driver": {map[string]string{
			"internal/st/st.go": "package st\n\nimport (\n\t\"example.com/driver\"\n\t\"m.example/m/kv\"\n)\n\ntype mem struct{}\n\nfunc (mem) Save(u *kv.User) error { return nil }\n\ntype Store interface{ Save(u *kv.User) error }\n\nfunc use(s Store) error { return s.Save(nil) }\n\nfunc Begin() {\n\tuse(mem{})\n\tuse(driver.New())\n}\n",
			"main.go":           "package main\n\nimport \"m.example/m/internal/st\"\n\nfunc main() { st.Begin() }\n"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tt.files["go.mod"] = "module m.example/m\n\ngo 1.22\n\nrequire example.com/driver v1.0.0\n"
			tt.files["go.sum"] = "example.com/driver v1.0.0 h1:driver=\n"
			tt.files["kv/kv.go"] = kv
			h := heldfixture.HoldLibraries(t, tt.files, libs)
			require.Empty(t, h.Failed)
			require.Equal(t, tt.closed, memgraph.ClosedInterfaces(h.Graph))
		})
	}
}
