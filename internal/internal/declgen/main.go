// Command declgen writes the tests' held library modules: for exactly the module
// versions the fixtures require and the packages their declarations reach from the packages the fixtures
// import, Go source holding only the declarations — types, interfaces, method sets, constants, variables without
// initialisers, and functions and methods with no body (go/types accepts a bodiless function, as it does an
// assembly-backed one) — at the real module path and version, in libfetch's held layout. The declarations are read
// from the types-only export data the retired Go stub artifact held (generated from those modules' real source at
// those versions; it is not in this repository);
// VERIFIED states "fixture: declarations-only of <module>@<version> (h1:<real hash>)", so the
// module is never mistaken for a fetched one. Run by hand; the output is checked in. It fetches and runs nothing.
//
//	declgen -artifact stubs.bin.gz -fixtures internal/derive/across/testdata -out "$PWD/internal/heldfixture/libs"
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"go/constant"
	"go/format"
	"go/token"
	"go/types"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/tools/go/gcexportdata"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

type module struct {
	Path     string   `json:"path"`
	Version  string   `json:"version"`
	H1       string   `json:"h1"`
	Packages []string `json:"packages"`
}

type header struct {
	Modules []module            `json:"modules"`
	Blobs   []struct{ Len int } `json:"blobs"`
	Index   map[string]int      `json:"index"`
}

func main() {
	art := flag.String("artifact", "", "the retired Go stub artifact (stubs.bin.gz)")
	fixtures := flag.String("fixtures", "", "comma-separated directories of the e2e tests' fixtures (internal/e2e and the fixture directories it reads): their go.mod requirements and imports choose the modules and packages")
	out := flag.String("out", "", "the held directory to write (libfetch's layout)")
	flag.Parse()
	if err := run(*art, *fixtures, *out); err != nil {
		fmt.Fprintln(os.Stderr, "declgen:", err)
		os.Exit(1)
	}
}

func run(art, fixtures, out string) error {
	if art == "" || fixtures == "" || out == "" {
		return fmt.Errorf("-artifact, -fixtures and -out are required")
	}
	h, blobs, err := decode(art)
	if err != nil {
		return err
	}
	var text string
	for _, d := range strings.Split(fixtures, ",") {
		t, err := fixtureText(d, out)
		if err != nil {
			return err
		}
		text += t
	}
	// the module versions the fixtures require that the artifact holds at exactly that version
	modOf := map[string]*module{} // package → module
	for i := range h.Modules {
		m := &h.Modules[i]
		if !strings.Contains(text, m.Path+" "+m.Version) {
			continue
		}
		for _, p := range m.Packages {
			modOf[p] = m
		}
	}
	// roots: the packages of those modules the fixtures name in a string literal (an import)
	var queue []string
	seen := map[string]bool{}
	for p := range modOf {
		if strings.Contains(text, `"`+p+`"`) || strings.Contains(text, `\"`+p+`\"`) {
			queue = append(queue, p)
			seen[p] = true
		}
	}
	sort.Strings(queue)
	fset := token.NewFileSet()
	imports := map[string]*types.Package{}
	written := map[*module]bool{}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		i, ok := h.Index[p]
		if !ok {
			continue
		}
		pkg, err := gcexportdata.Read(bytes.NewReader(blobs[i]), fset, imports, p)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		src, deps, err := source(pkg, modOf[p])
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		for _, d := range deps {
			if _, held := modOf[d]; held && !seen[d] {
				seen[d] = true
				queue = append(queue, d)
			}
		}
		m := modOf[p]
		dir, err := lang.HeldDir(out, "go", m.Path, m.Version)
		if err != nil {
			return err
		}
		pd := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(p, m.Path), "/")))
		if err := os.MkdirAll(pd, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(pd, pkg.Name()+".go"), src, 0o644); err != nil {
			return err
		}
		written[m] = true
	}
	var mods []string
	for m := range written {
		dir, err := lang.HeldDir(out, "go", m.Path, m.Version)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+m.Path+"\n\ngo 1.21\n"), 0o644); err != nil {
			return err
		}
		v := "fixture: declarations-only of " + m.Path + "@" + m.Version + " (" + m.H1 + ")\n"
		if err := os.WriteFile(filepath.Join(dir, lang.HeldVerified), []byte(v), 0o644); err != nil {
			return err
		}
		mods = append(mods, m.Path+"@"+m.Version)
	}
	sort.Strings(mods)
	fmt.Printf("wrote %d packages of %d modules: %s\n", len(seen), len(mods), strings.Join(mods, " "))
	return nil
}

// decode reads the retired stub artifact: a gzip of its header line followed by the blobs.
func decode(path string) (*header, [][]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, err
	}
	br := bufio.NewReader(zr)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return nil, nil, err
	}
	h := &header{}
	if err := json.Unmarshal(line, h); err != nil {
		return nil, nil, err
	}
	var blobs [][]byte
	for _, b := range h.Blobs {
		buf := make([]byte, b.Len)
		if _, err := io.ReadFull(br, buf); err != nil {
			return nil, nil, err
		}
		blobs = append(blobs, buf)
	}
	return h, blobs, nil
}

// fixtureText is every text file of a fixtures directory, joined (the held directory being written left out).
func fixtureText(dir, out string) (string, error) {
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if abs, aerr := filepath.Abs(p); aerr == nil && strings.HasPrefix(abs, out) {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() {
			return err
		}
		if strings.HasSuffix(p, ".go") || strings.HasSuffix(p, ".txtar") || strings.HasSuffix(p, ".txt") {
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			b.Write(data)
			b.WriteByte('\n')
		}
		return nil
	})
	return strings.ReplaceAll(strings.ReplaceAll(b.String(), `\n`, "\n"), `\t`, " "), err
}

var foreignUnexported = regexp.MustCompile(`\b(p\d+)\.[a-z_]`)

// source is pkg's declarations as Go source, and the packages it imports.
func source(pkg *types.Package, m *module) (text []byte, imports []string, err error) {
	aliases := map[*types.Package]string{}
	var used []*types.Package
	qual := func(p *types.Package) string {
		if p == pkg {
			return ""
		}
		a, ok := aliases[p]
		if !ok {
			a = fmt.Sprintf("p%d", len(aliases))
			aliases[p] = a
			used = append(used, p)
		}
		return a
	}
	var body bytes.Buffer
	ok := func(s string) bool { return !strings.Contains(s, "invalid type") && !foreignUnexported.MatchString(s) }
	tparams := func(l *types.TypeParamList) string {
		if l == nil || l.Len() == 0 {
			return ""
		}
		var ps []string
		for i := 0; i < l.Len(); i++ {
			tp := l.At(i)
			ps = append(ps, tp.Obj().Name()+" "+types.TypeString(tp.Constraint(), qual))
		}
		return "[" + strings.Join(ps, ", ") + "]"
	}
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		switch o := scope.Lookup(name).(type) {
		case *types.Const:
			v, okv := constText(o.Val())
			t := ""
			if b, isBasic := o.Type().(*types.Basic); !isBasic || b.Info()&types.IsUntyped == 0 {
				t = " " + types.TypeString(o.Type(), qual)
			}
			if line := "const " + name + t + " = " + v + "\n"; okv && ok(line) {
				body.WriteString(line)
			}
		case *types.Var:
			if line := "var " + name + " " + types.TypeString(o.Type(), qual) + "\n"; ok(line) {
				body.WriteString(line)
			}
		case *types.Func:
			if line := "func " + name + strings.TrimPrefix(types.TypeString(o.Type(), qual), "func") + "\n"; ok(line) {
				body.WriteString(line)
			}
		case *types.TypeName:
			if o.IsAlias() {
				if line := "type " + name + " = " + types.TypeString(types.Unalias(o.Type()), qual) + "\n"; ok(line) {
					body.WriteString(line)
				}
				continue
			}
			n, isNamed := o.Type().(*types.Named)
			if !isNamed {
				continue
			}
			line := "type " + name + tparams(n.TypeParams()) + " " + types.TypeString(n.Underlying(), qual) + "\n"
			if !ok(line) {
				continue
			}
			body.WriteString(line)
			if types.IsInterface(n) {
				continue
			}
			for i := 0; i < n.NumMethods(); i++ {
				f := n.Method(i)
				sig := f.Type().(*types.Signature)
				recv := types.TypeString(sig.Recv().Type(), qual)
				if l := sig.RecvTypeParams(); l != nil && l.Len() > 0 {
					var ps []string
					for j := 0; j < l.Len(); j++ {
						ps = append(ps, l.At(j).Obj().Name())
					}
					recv = strings.SplitN(recv, "[", 2)[0] + "[" + strings.Join(ps, ", ") + "]"
				}
				plain := types.NewSignatureType(nil, nil, nil, sig.Params(), sig.Results(), sig.Variadic())
				m := "func (" + recv + ") " + f.Name() + strings.TrimPrefix(types.TypeString(plain, qual), "func") + "\n"
				if ok(m) {
					body.WriteString(m)
				}
			}
		}
	}
	var src bytes.Buffer
	fmt.Fprintf(&src, "// Declarations of %s at %s (declarations only, no body).\n\npackage %s\n\n", pkg.Path(), m.Version, pkg.Name())
	var deps []string
	if len(used) > 0 {
		src.WriteString("import (\n")
		for _, p := range used {
			fmt.Fprintf(&src, "\t%s %q\n", aliases[p], p.Path())
			deps = append(deps, p.Path())
		}
		src.WriteString(")\n\n")
	}
	src.Write(body.Bytes())
	out, err := format.Source(src.Bytes())
	if err != nil {
		return nil, nil, fmt.Errorf("formatting: %w\n%s", err, src.String())
	}
	return out, deps, nil
}

// constText writes a constant's exact value as Go source.
func constText(v constant.Value) (string, bool) {
	switch v.Kind() {
	case constant.Bool, constant.String, constant.Int:
		return v.ExactString(), true
	case constant.Float:
		s := v.ExactString()
		if n, d, ok := strings.Cut(s, "/"); ok {
			return "(" + n + ".0 / " + d + ")", true
		}
		return s, true
	case constant.Complex:
		return v.ExactString(), true
	case constant.Unknown:
	}
	return "", false
}
