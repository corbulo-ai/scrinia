package typescript

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/txtar"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// declFixtureDir holds the TL1 fixtures of phases B-D: true answers written from the source.
const declFixtureDir = "testdata/decls"

// unitOut is what the fixtures read of one resolve unit's output.
type unitOut struct {
	counts     counts
	surfaces   []*surface
	decorators map[string][]string // by file
}

func decodeUnit(out []byte) (unitOut, error) {
	c, err := decodeCounts(out)
	if err != nil {
		return unitOut{}, err
	}
	sfs, err := viewSurfaces(out)
	if err != nil {
		return unitOut{}, err
	}
	r, err := viewRecord(out)
	if err != nil {
		return unitOut{}, err
	}
	u := unitOut{counts: c, surfaces: sfs, decorators: map[string][]string{}}
	d := &r.Decorators
	for k := range d.File {
		file, _ := r.str(r.Files.Path[d.File[k]])
		expr, _ := r.str(d.Expr[k])
		ref, _ := r.str(d.Ref[k])
		line := fmt.Sprintf("decorator d%d %s", d.Target[k], expr)
		if ref != "" {
			line += " ref " + ref
		}
		u.decorators[file] = append(u.decorators[file], line)
	}
	return u, nil
}

// declFixture is one TL1 fixture with its translation.
type declFixture struct {
	name  string
	rows  []string
	files map[string]string
	want  map[string]string
	tr    *langtest.Translated[unitOut]
}

var (
	declOnce     sync.Once
	declFixtures []declFixture
	declLang     *Language
)

func loadDeclFixtures(t *testing.T) []declFixture {
	t.Helper()
	declOnce.Do(func() {
		l, err := New()
		require.NoError(t, err)
		declLang = l
		names, err := filepath.Glob(filepath.Join(declFixtureDir, "*.txtar"))
		require.NoError(t, err)
		for _, name := range names {
			ar, err := txtar.ParseFile(name)
			require.NoError(t, err)
			fx := declFixture{name: filepath.Base(name), files: map[string]string{}, want: map[string]string{}}
			for _, line := range strings.Split(string(ar.Comment), "\n") {
				if rest, ok := strings.CutPrefix(line, "rows:"); ok {
					fx.rows = strings.Fields(rest)
				}
			}
			for _, f := range ar.Files {
				if rest, ok := strings.CutPrefix(f.Name, "want "); ok {
					fx.want[rest] = string(f.Data)
					continue
				}
				fx.files[f.Name] = string(f.Data)
			}
			fx.tr = langtest.Translate(t, l, fx.files, decodeUnit)
			declFixtures = append(declFixtures, fx)
		}
	})
	require.NotEmpty(t, declFixtures)
	return declFixtures
}

// TestDeclFixtures compares every TL1 fixture's printed declarations, export surfaces, bindings, decorators and
// ordinals with its hand-written answer.
func TestDeclFixtures(t *testing.T) {
	for _, fx := range loadDeclFixtures(t) {
		t.Run(fx.name, func(t *testing.T) {
			require.Empty(t, fx.tr.Errs)
			for what, want := range fx.want {
				require.Equal(t, want, renderDecl(t, fx, what), "%s: %s", fx.name, what)
			}
		})
	}
}

func renderDecl(t *testing.T, fx declFixture, what string) string {
	t.Helper()
	kind, file, _ := strings.Cut(what, " ")
	var buf bytes.Buffer
	switch kind {
	case "decls":
		f, ok := fx.tr.Files[file]
		require.True(t, ok, "no fragment for %s", file)
		require.NoError(t, translate.PrintFile(&buf, f))
	case "ordinals":
		f := fx.tr.Files[file]
		require.NotNil(t, f)
		for i, o := range f.Decls.Ord {
			if o > 0 {
				fmt.Fprintf(&buf, "d%d %d\n", i, o)
			}
		}
	case "surface":
		for _, r := range fx.tr.Recs {
			for _, sf := range r.surfaces {
				if sf.path == file {
					buf.WriteString(printSurface(sf))
					return buf.String()
				}
			}
		}
		t.Fatalf("no surface for %s", file)
	case "decorators":
		for _, r := range fx.tr.Recs {
			for _, l := range r.decorators[file] {
				buf.WriteString(l + "\n")
			}
		}
	case "bindings":
		d, _, ok := dialectOf(file)
		require.True(t, ok)
		s, err := declLang.parseSyntax(context.Background(), d, []byte(fx.files[file]))
		require.NoError(t, err)
		buf.WriteString(printBindings(s, bindFile(s)))
	default:
		t.Fatalf("unknown want section %q", what)
	}
	return buf.String()
}

// printSurface prints a surface one name per line: name, outcome, target (or reason).
func printSurface(sf *surface) string {
	var b strings.Builder
	if sf.open {
		b.WriteString("* open DynamicCode\n")
	}
	for _, n := range sf.sortedNames() {
		x := sf.names[n]
		line := n + " " + exportOutcomeNames[x.outcome]
		switch x.outcome {
		case exExact:
			line += " " + printSym(x.sym)
		case exNamespace:
			line = n + " exact namespace " + x.sym.Pkg
		case exUnresolved, exOpen:
			line += " " + x.reason.String()
		case exAmbiguous:
		}
		if x.typeOnly {
			line += " type-only"
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

// printBindings prints phase B's table: scopes, bindings, references and labels, with line:column positions.
func printBindings(s *syntax, b *bindings) string {
	var out strings.Builder
	for i, sc := range b.scopes {
		line := fmt.Sprintf("scope s%d %s", i, scopeNames[sc.kind])
		if sc.name != "" {
			line += " " + sc.name
		}
		line += " " + s.at(sc.node)
		if sc.parent >= 0 {
			line += fmt.Sprintf(" parent s%d", sc.parent)
		}
		if sc.dynamic {
			line += " dynamic"
		}
		out.WriteString(line + "\n")
	}
	for i, bd := range b.binds {
		line := fmt.Sprintf("binding b%d s%d %s %s %s", i, bd.scope, bindNames[bd.kind], bd.name, s.at(bd.node))
		for _, f := range []struct {
			on   bool
			name string
		}{{bd.written, "written"}, {bd.perIteration, "per-iteration"}, {bd.dynamic, "dynamic"}} {
			if f.on {
				line += " " + f.name
			}
		}
		out.WriteString(line + "\n")
	}
	for _, rf := range b.refs {
		line := fmt.Sprintf("ref %s %s -> ", s.at(rf.node), rf.name)
		switch rf.kind {
		case refBinding:
			line += fmt.Sprintf("b%d", rf.binding)
		case refGlobal:
			line += "global"
		case refThis, refArguments:
			line += fmt.Sprintf("s%d", rf.scope)
		}
		for _, f := range []struct {
			on   bool
			name string
		}{{rf.typ, "type"}, {rf.write, "write"}, {rf.tdz, "tdz"}, {rf.tdzOpen, "tdz-open"}, {rf.dynamic, "dynamic"}} {
			if f.on {
				line += " " + f.name
			}
		}
		out.WriteString(line + "\n")
	}
	labels := append([]label(nil), b.labels...)
	sort.Slice(labels, func(i, j int) bool { return s.start[labels[i].use] < s.start[labels[j].use] })
	for _, l := range labels {
		fmt.Fprintf(&out, "label %s %s -> %s\n", s.at(l.use), s.text(l.use), s.at(l.target))
	}
	return out.String()
}
