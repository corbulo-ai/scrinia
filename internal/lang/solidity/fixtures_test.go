package solidity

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
var resolveKinds = []string{"unit", "file", "dep", "import", "decl", "unresolved", "pragma", "arith"}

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
// (testdata/resolve): units (import-graph components) with their project, members and dependencies, where each
// import leads and how, what each file's version pragmas decide of arithmetic (from each unit's stored resolve
// record), and the import declarations, unresolved records and pragma directives each file's stored fragment
// holds. Every answer is written from solc's, Foundry's and Hardhat's documented rules (each fixture says which);
// only the files the language claims are given to it (a Hardhat project's TypeScript files are not its).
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
			files, others := map[string]string{}, map[string]string{}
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
				if l.Claims(f.Name) {
					files[f.Name] = string(f.Data)
				} else {
					others[f.Name] = string(f.Data)
				}
			}
			tr := langtest.TranslateBeside(t, l, files, others, viewRecord)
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

// recordLines are the unit, file, dep, import and arith lines of the stored resolve records.
func recordLines(t *testing.T, recs []*resolveRecord) []string {
	t.Helper()
	var out []string
	for _, r := range recs {
		s := func(x model.StrIx) string {
			v, err := r.str(x)
			require.NoError(t, err)
			return v
		}
		unit := s(r.Head.Unit)
		out = append(out, fmt.Sprintf("unit %s project=%s %s", unit, s(r.Head.Project), s(r.Head.Kind)))
		for k := range r.Members.Path {
			out = append(out, fmt.Sprintf("file %s %s", unit, s(r.Members.Path[k])),
				fmt.Sprintf("arith %s %s", s(r.Members.Path[k]), s(r.Members.Arith[k])))
		}
		for _, d := range r.Deps.Unit {
			out = append(out, fmt.Sprintf("dep %s %s", unit, s(d)))
		}
		x := &r.Imports
		for k := range x.File {
			line := fmt.Sprintf("import %s:%d %s", s(x.File[k]), x.Line[k], s(x.Spec[k]))
			if t := s(x.Target[k]); t != "" {
				line += " -> " + t + " " + s(x.Via[k])
			} else {
				line += " unresolved " + s(x.Reason[k])
			}
			out = append(out, line)
		}
	}
	return out
}

// importNames are the fixtures' names of the import kinds.
var importNames = map[model.ImportKind]string{model.ImportDot: "import-dot", model.ImportAlias: "import-alias",
	model.ImportMember: "import-member"}

// fragmentLines are a stored fragment's import declarations (decl lines), its unresolved imports and members, and
// its pragma lines.
func fragmentLines(path string, f *model.FileFragment) []string {
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return f.Strings.At(x)
	}
	line := func(off uint32) int {
		return sort.Search(len(f.LineStarts), func(j int) bool { return f.LineStarts[j] > off })
	}
	var out []string
	d := &f.Decls
	for i, k := range d.Kind {
		if k != model.DeclImport {
			continue // the declaration fixtures (testdata/decls) state every other declaration
		}
		kind := importNames[model.ImportKind(d.Sub[i])]
		s := fmt.Sprintf("decl %s:%d %s %s", path, line(d.Site[i].Start), kind, str(d.Name[i]))
		if t := d.Target[i]; t != model.NoSym {
			s += " -> " + str(f.Syms.Pkg[t])
			if f.Syms.Kind[t] != model.SymPackage {
				s += fmt.Sprintf(" %s (%s)", str(f.Syms.Name[t]), strings.TrimPrefix(f.Syms.Kind[t].String(), "Sym"))
			}
		}
		if d.Flags[i]&model.DeclExported != 0 {
			s += " exported"
		}
		p := d.Prov[i]
		if p.Compl == model.CompletenessOpen {
			s += " open:" + p.Why.String()
		} else {
			s += " " + strings.ToLower(p.Compl.String())
		}
		out = append(out, s)
	}
	u := &f.Unresolveds
	for i, k := range u.Kind {
		if k != model.UnresolvedImport && k != model.UnresolvedMember {
			continue
		}
		out = append(out, fmt.Sprintf("unresolved %s:%d %s %s %s", path, line(u.Site[i].Start),
			strings.TrimPrefix(k.String(), "Unresolved"), str(u.Name[i]), u.Reason[i]))
	}
	a := &f.Attributes
	for i, k := range a.Kind {
		if k == model.AttributeDirective && a.Target[i] == model.NoDecl && str(a.Key[i]) != "using" {
			out = append(out, fmt.Sprintf("pragma %s:%d %s %s", path, line(a.Site[i].Start), str(a.Key[i]), str(a.Value[i])))
		}
	}
	return out
}
