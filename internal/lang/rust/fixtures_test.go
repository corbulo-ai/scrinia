package rust

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/txtar"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// resolveKinds are the line kinds of the resolve fixtures; every kind is checked exactly (a fixture without a line
// of a kind states that there is none).
var resolveKinds = []string{"unit", "file", "dep", "modfail", "unreached", "decl", "filecond"}

var (
	sharedOnce sync.Once
	sharedLang *Language
	sharedErr  error
)

func sharedLanguage(t *testing.T) *Language {
	t.Helper()
	sharedOnce.Do(func() { sharedLang, sharedErr = New() })
	require.NoError(t, sharedErr)
	return sharedLang
}

// TestResolveFixtures checks the plan and this stage's translation end to end on hand-written checkouts
// (testdata/resolve): units per crate target with their files, module paths, conditions and ownership, their order,
// module failures and unreached files (from each unit's stored resolve record), and the declarations each owned
// file's stored fragment holds. Every answer is written from Cargo's rules and the Rust Reference (each fixture
// says which).
func TestResolveFixtures(t *testing.T) {
	t.Parallel()
	names, err := filepath.Glob("testdata/resolve/*.txtar")
	require.NoError(t, err)
	require.NotEmpty(t, names)
	l := sharedLanguage(t)
	for _, name := range names {
		t.Run(filepath.Base(name), func(t *testing.T) {
			t.Parallel()
			ar, err := txtar.ParseFile(name)
			require.NoError(t, err)
			files := map[string]string{}
			var want []string
			for _, f := range ar.Files {
				if f.Name == "want" {
					for _, ln := range strings.Split(strings.TrimSpace(string(f.Data)), "\n") {
						if ln = strings.TrimSpace(ln); ln != "" {
							want = append(want, ln)
						}
					}
					continue
				}
				files[f.Name] = string(f.Data)
			}
			tr := langtest.Translate(t, l, files, viewRecord)
			require.Empty(t, tr.Errs)
			got := recordLines(t, tr.Recs)
			for path, f := range tr.Files {
				got = append(got, fragmentLines(path, f)...)
			}
			for _, k := range resolveKinds {
				require.ElementsMatch(t, linesOf(want, k), linesOf(got, k), "%s lines", k)
			}
			for _, w := range want {
				k, _, _ := strings.Cut(w, " ")
				require.Contains(t, resolveKinds, k, "unknown want line %q", w)
			}
		})
	}
}

func linesOf(lines []string, kind string) []string {
	out := []string{}
	for _, l := range lines {
		if k, _, _ := strings.Cut(l, " "); k == kind {
			out = append(out, l)
		}
	}
	return out
}

// recordLines are the unit, file, dep, modfail and unreached lines of the stored resolve records.
func recordLines(t *testing.T, recs []*resolveRecord) []string {
	t.Helper()
	var out []string
	for _, r := range recs {
		s := func(x model.StrIx) string {
			v, err := r.str(x)
			require.NoError(t, err)
			return v
		}
		h := r.Head
		unit := s(h.Unit)
		out = append(out, fmt.Sprintf("unit %s %s %s edition=%s", unit, s(h.Kind), s(h.Root), s(h.Edition)))
		m := r.Members
		for k := range m.Path {
			mod := "crate"
			if mp := s(m.ModPath[k]); mp != "" {
				mod += "::" + mp
			}
			own := "member"
			if m.Owned[k] == 1 {
				own = "owned"
			}
			line := fmt.Sprintf("file %s %s %s %s", unit, s(m.Path[k]), mod, own)
			if c := s(m.Cond[k]); c != "" {
				line += " if " + c
			}
			out = append(out, line)
		}
		for _, d := range r.Deps.Unit {
			out = append(out, fmt.Sprintf("dep %s %s", unit, s(d)))
		}
		f := r.Fails
		for k := range f.Path {
			out = append(out, fmt.Sprintf("modfail %s %s:%d %s %s", unit, s(f.Path[k]), f.Line[k], s(f.Name[k]), s(f.Reason[k])))
		}
		for k := range r.Unreached.Path {
			out = append(out, fmt.Sprintf("unreached %s %s", s(r.Unreached.Path[k]), s(r.Unreached.Reason[k])))
		}
	}
	return out
}

// importNames are the fixtures' names of the import kinds.
var importNames = map[model.ImportKind]string{model.ImportPlain: "import-plain", model.ImportAlias: "import-alias",
	model.ImportDot: "import-dot", model.ImportBlank: "import-blank", model.ImportReExport: "import-reexport",
	model.ImportReExportAll: "import-reexport-all"}

// fragmentLines are a stored fragment's decl lines and its filecond line.
func fragmentLines(path string, f *model.FileFragment) []string {
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return f.Strings.At(x)
	}
	var out []string
	if f.Header.Cond != model.NoCond {
		out = append(out, "filecond "+path+" "+condString(f, f.Header.Cond))
	}
	d := &f.Decls
	for i, k := range d.Kind {
		if k != model.DeclNamespace && k != model.DeclImport {
			continue // the resolve fixtures state modules and imports; testdata/decls the rest
		}
		line := sort.Search(len(f.LineStarts), func(j int) bool { return f.LineStarts[j] > d.Site[i].Start })
		kind := "namespace"
		if k == model.DeclImport {
			kind = importNames[model.ImportKind(d.Sub[i])]
		}
		s := fmt.Sprintf("decl %s:%d %s %s", path, line, kind, str(d.Name[i]))
		if r := str(d.Recv[i]); r != "" {
			s += " in " + r
		}
		if t := d.Target[i]; t != model.NoSym {
			s += " -> " + str(f.Syms.Pkg[t])
			if f.Syms.Kind[t] != model.SymPackage {
				name := str(f.Syms.Name[t])
				if r := str(f.Syms.Recv[t]); r != "" {
					name = r + "::" + name
				}
				s += " " + name
			}
		}
		if c := d.Cond[i]; c != model.NoCond {
			s += " if " + condString(f, c)
		}
		p := d.Prov[i]
		if p.Compl == model.CompletenessOpen {
			s += " open:" + p.Why.String()
		} else {
			s += " " + strings.ToLower(p.Compl.String())
		}
		out = append(out, s)
	}
	return out
}

// condString prints a stored condition in cfg syntax.
func condString(f *model.FileFragment, ix model.CondIx) string {
	c := &f.Conds
	kids := func() []string {
		a := c.Args[ix]
		var out []string
		for _, ch := range c.Children[a.Off : a.Off+a.N] {
			out = append(out, condString(f, ch))
		}
		return out
	}
	switch c.Op[ix] {
	case model.CondAtom:
		return f.Strings.At(c.Atom[ix])
	case model.CondTrue:
		return "all()"
	case model.CondNot:
		k := kids()
		if k[0] == "all()" {
			return "any()"
		}
		return "not(" + k[0] + ")"
	case model.CondAnd:
		return "all(" + strings.Join(kids(), ", ") + ")"
	case model.CondOr:
		return "any(" + strings.Join(kids(), ", ") + ")"
	case model.CondInvalid:
	}
	return "invalid"
}
