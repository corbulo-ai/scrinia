package golang

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// heldAt names file name of held module mod at ver as a fixture file (heldLibraries).
func heldAt(mod, ver, name string) string { return "held/go/" + mod + "/@v/" + ver + "/" + name }

// holdFixture adds held module mod at ver to a fixture's files, verified.
func holdFixture(files map[string]string, mod, ver string, lib map[string]string) {
	for name, body := range lib {
		files[heldAt(mod, ver, name)] = body
	}
	files[heldAt(mod, ver, "VERIFIED")] = "h1:test=\n"
}

// topDecls are the package-level declarations a translated file stores, sorted: "Name", or "Recv.Name" for a method.
func topDecls(t *testing.T, tr *translated, path string) []string {
	t.Helper()
	f, ok := tr.files[path]
	require.True(t, ok, "no fragment of %s", path)
	var out []string
	d := &f.Decls
	for i, k := range d.Kind {
		if d.Parent[i] != model.NoDecl || d.Name[i] == model.NoStr {
			continue
		}
		switch k {
		case model.DeclTypeDecl, model.DeclCallable, model.DeclVariable:
			name := f.Strings.At(d.Name[i])
			if d.Recv[i] != model.NoStr && f.Strings.At(d.Recv[i]) != "" {
				name = f.Strings.At(d.Recv[i]) + "." + name
			}
			out = append(out, name)
		case model.DeclInvalid, model.DeclImport, model.DeclTypeParam, model.DeclField, model.DeclParam, model.DeclResult,
			model.DeclNamespace, model.DeclVariant, model.DeclBase:
		}
	}
	sort.Strings(out)
	return out
}

// unitPaths are the import paths of the resolve units of a translation, sorted.
func unitPaths(tr *translated) []string {
	var out []string
	for _, r := range tr.recs {
		out = append(out, r.ImportPath)
	}
	sort.Strings(out)
	return out
}

// recordOf is the resolve record of the unit of import path ip.
func recordOf(t *testing.T, tr *translated, ip string) *resolveRecord {
	t.Helper()
	for _, r := range tr.recs {
		if r.ImportPath == ip {
			return r
		}
	}
	require.Fail(t, "no unit "+ip)
	return nil
}

// narrowLib is example.com/lib v1.0.0: Open and what its signature reaches, beside declarations no caller of Open
// touches (a server, a codec, a variable, constants) and a package (unused) only those name.
var narrowLib = map[string]string{
	"go.mod": "module example.com/lib\n\ngo 1.21\n",
	"lib.go": `package lib

import (
	"io"

	"example.com/lib/deep"
)

type Options struct {
	Name string
	Out  io.Writer
	Mode Mode
}

func (o *Options) Apply() {}

type Mode int

const (
	Fast Mode = iota
	Slow
)

func (m Mode) String() string { return "" }

func Open(o Options) (*Handle, error) { return &Handle{}, nil }

type Handle struct {
	inner deep.Conn
	priv  hidden
}

func (h *Handle) Close() error { return nil }

type hidden struct{ n int }

const Version = "1"

type Codec interface {
	Encode(v any) ([]byte, error)
}

func Encode(c Codec, v any) ([]byte, error) { return c.Encode(v) }
`,
	// its one import, alone in its declaration, is used only by Server: the import declaration is left empty
	"server.go": `package lib

import "example.com/lib/unused"

type Server struct{ cfg unused.Config }

func (s *Server) Start() {}

func NewServer() *Server { return nil }

var Default = NewServer()
`,
	"deep/deep.go": `package deep

type Conn struct {
	fd   int
	peer *Peer
}

func (c *Conn) Read() {}

type Peer struct{}

type Extra struct{}

func Dial() *Conn { return nil }
`,
	"unused/unused.go": "package unused\n\ntype Config struct{}\n",
}

const narrowRoot = "@lib/go/example.com/lib@v1.0.0/"

// A repository that calls lib.Open with a lib.Options has, of the library, only what that code needs declared:
//   - of lib: Open (called); Options (named) with its method Apply; Mode (a field of Options) with its method String;
//     Handle (Open's result) with its method Close; hidden (a field of Handle). Not the constants of type Mode (no
//     kept declaration names them), nor Server, Server.Start, NewServer, Default, Version, Codec, Encode;
//   - of lib/deep: Conn (a field of Handle) with its method Read, and Peer (a field of Conn). Not Extra, not Dial;
//   - lib/unused is no unit: only Server, which is not declared, names it.
//
// The repository's code type-checks, and its demand list is Open.
func TestLibraryDeclarationsNarrowedToTheRepositorysNeeds(t *testing.T) {
	files := map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.25\n\nrequire example.com/lib v1.0.0\n",
		"a/a.go": `package a

import "example.com/lib"

func Use() error {
	h, err := lib.Open(lib.Options{Name: "x"})
	if err != nil {
		return err
	}
	return h.Close()
}
`,
	}
	holdFixture(files, "example.com/lib", "v1.0.0", narrowLib)
	tr := translateAll(t, files)
	require.Equal(t, []string{"Handle", "Handle.Close", "Mode", "Mode.String", "Open", "Options", "Options.Apply", "hidden"},
		topDecls(t, tr, narrowRoot+"lib.go"))
	require.Empty(t, topDecls(t, tr, narrowRoot+"server.go"), "nothing of server.go is needed")
	require.Equal(t, []string{"Conn", "Conn.Read", "Peer"}, topDecls(t, tr, narrowRoot+"deep/deep.go"))
	require.Equal(t, []string{"example.com/lib", "example.com/lib/deep", "example.com/m/a"}, unitPaths(tr))
	a := recordOf(t, tr, "example.com/m/a")
	require.Empty(t, a.Errors)
	var demand []string
	for _, l := range a.Library {
		demand = append(demand, strings.TrimPrefix(l.Pkg+"."+l.Recv+"."+l.Name, "."))
	}
	require.Equal(t, []string{"example.com/lib..Open", "example.com/lib.Handle.Close"}, demand)
	for _, ip := range []string{"example.com/lib", "example.com/lib/deep"} {
		require.Empty(t, recordOf(t, tr, ip).Errors, "the narrowed %s type-checks", ip)
	}
}

// A library package is needed further by a library package planned after it: the repository imports lib/a (for
// a.F) and lib/b (for b.G); b.G takes an a.T, which nothing of the repository's files or of a.F names. a is planned
// first, with F alone; b's kept G then needs a.T, and a is planned again: it declares F, T and T's method, not U.
func TestLibraryNeedsGrowAfterThePackageIsPlanned(t *testing.T) {
	files := map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.25\n\nrequire example.com/lib v1.0.0\n",
		"m.go": `package m

import (
	"example.com/lib/a"
	"example.com/lib/b"
)

func Use() int { return a.F() + b.G(nil) }
`,
	}
	holdFixture(files, "example.com/lib", "v1.0.0", map[string]string{
		"go.mod": "module example.com/lib\n\ngo 1.21\n",
		"a/a.go": "package a\n\nfunc F() int { return 1 }\n\ntype T struct{ N int }\n\nfunc (t *T) Get() int { return t.N }\n\ntype U struct{}\n",
		"b/b.go": "package b\n\nimport \"example.com/lib/a\"\n\nfunc G(t *a.T) int { return 0 }\n\nfunc H(u a.U) {}\n",
	})
	tr := translateAll(t, files)
	require.Equal(t, []string{"F", "T", "T.Get"}, topDecls(t, tr, narrowRoot+"a/a.go"))
	require.Equal(t, []string{"G"}, topDecls(t, tr, narrowRoot+"b/b.go"))
	for _, r := range tr.recs {
		require.Empty(t, r.Errors, r.ImportPath)
	}
}
