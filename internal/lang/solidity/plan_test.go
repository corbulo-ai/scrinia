package solidity

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// planned runs the parse step and plans the resolve step over files in memory.
func planned(t *testing.T, files map[string]string) (*steps, run.Step) {
	t.Helper()
	l := sharedLanguage(t)
	src := langtest.Src{}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var lf []lang.File
	for _, p := range paths {
		b := []byte(files[p])
		src[p] = b
		c, err := l.Classify(p, b, src)
		require.NoError(t, err)
		lf = append(lf, lang.File{Path: p, Size: int64(len(b)), Content: sha256.Sum256(b), Class: c.Class, Role: c.Role})
	}
	lim, err := capacity.Effective(4<<30, 2)
	require.NoError(t, err)
	st := l.Steps().(*steps)
	rs, err := st.Resolve(context.Background(), lf, parsedAll(t, st.Parse(lf, src, lim)), src, lim)
	require.NoError(t, err)
	return st, rs
}

// parsedAll runs a parse step's units.
func parsedAll(t *testing.T, ps run.Step) []run.Result {
	t.Helper()
	parsed := make([]run.Result, len(ps.Units))
	for i, s := range ps.Units {
		out, err := s.Work(context.Background(), nil, nil)
		require.NoError(t, err)
		parsed[i] = run.Result{ID: s.ID, State: run.StateDone, Output: out}
	}
	return parsed
}

// TestConfigurationFailure: a foundry.toml that is not TOML, or whose value has the wrong shape (forge refuses
// both), or a remappings.txt line without '=', fails every unit of its project deterministically with
// ReasonConfiguration; a project with a configuration that reads is unaffected.
func TestConfigurationFailure(t *testing.T) {
	tests := []struct{ name, file, content string }{
		{"not toml", "a/foundry.toml", "[profile.default\nsrc = \"src\"\n"},
		{"wrong shape", "a/foundry.toml", "[profile.default]\nlibs = \"lib\"\n"},
		{"remapping without =", "a/remappings.txt", "@oz/lib/oz/\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{tt.file: tt.content, "a/src/A.sol": "contract A {}",
				"b/foundry.toml": "[profile.default]\n", "b/src/B.sol": "contract B {}"}
			if tt.file != "a/foundry.toml" {
				files["a/foundry.toml"] = "[profile.default]\n"
			}
			_, rs := planned(t, files)
			failed := map[string]model.Reason{}
			for _, s := range rs.Units {
				if s.ID.Name != "a/src/A.sol" {
					continue
				}
				_, err := s.Work(context.Background(), nil, nil)
				var ue *run.UnitError
				require.True(t, errors.As(err, &ue), "%v", err)
				require.Equal(t, run.ClassDeterministic, ue.Class)
				failed[s.ID.Name] = ue.Reason
			}
			require.Equal(t, map[string]model.Reason{"a/src/A.sol": model.ReasonConfiguration}, failed)
			names := []string{}
			for _, s := range rs.Units {
				names = append(names, s.ID.Name)
			}
			require.ElementsMatch(t, []string{"a/src/A.sol", "b/src/B.sol"}, names)
		})
	}
}

// TestModules: a Foundry project is a repository module (its foundry.toml); each dependency directory of its
// library directories is a dependency required by path, with no version (a git submodule's commit is not in any
// file); node_modules packages are not the language's; a project whose foundry.toml does not read is Open
// (Configuration) with no requirements; a project without foundry.toml declares no module.
func TestModules(t *testing.T) {
	st, _ := planned(t, map[string]string{
		"foundry.toml":                     "[profile.default]\nlibs = [\"lib\", \"node_modules\"]\n",
		"src/A.sol":                        "contract A {}",
		"lib/forge-std/src/Test.sol":       "contract Test {}",
		"lib/solmate/src/tokens/ERC20.sol": "contract ERC20 {}",
		"node_modules/@oz/contracts/X.sol": "contract X {}",
		"broken/foundry.toml":              "[profile.default\n",
		"broken/src/B.sol":                 "contract B {}",
		"plain/remappings.txt":             "x/=y/\n",
		"plain/C.sol":                      "contract C {}",
	})
	mf, err := st.Modules()
	require.NoError(t, err)
	s := func(x model.StrIx) string {
		if x == model.NoStr {
			return "-"
		}
		return mf.Strings.At(x)
	}
	var rows []string
	m := &mf.Modules
	for i := range m.Kind {
		rows = append(rows, fmt.Sprintf("%v %s %s version=%s manifest=%s location=%s %v %v", m.Kind[i], s(m.Ecosystem[i]),
			s(m.Name[i]), s(m.Version[i]), s(m.Manifest[i]), s(m.Location[i]), m.Compl[i], m.Reason[i]))
	}
	require.ElementsMatch(t, []string{
		"Repository foundry . version=- manifest=foundry.toml location=- Exact Invalid",
		"Dependency foundry forge-std version=- manifest=- location=lib/forge-std Exact Invalid",
		"Dependency foundry solmate version=- manifest=- location=lib/solmate Exact Invalid",
		"Repository foundry broken version=- manifest=broken/foundry.toml location=- Open Configuration",
	}, rows)
	var reqs []string
	q := &mf.Requirements
	for i := range q.From {
		reqs = append(reqs, fmt.Sprintf("%s -> %s %s %v %v", s(m.Name[q.From[i]]), s(m.Name[q.To[i]]), s(q.Requested[i]), q.Form[i], q.Source[i]))
	}
	require.ElementsMatch(t, []string{". -> forge-std lib/forge-std Path ReqPath", ". -> solmate lib/solmate Path ReqPath"}, reqs)
}

// TestCoverage: the run report counts projects by kind, units, imports by how they resolved and unresolved by
// reason, files by arithmetic, and the rows translated and pending (declaration rows are translated from S3 on).
func TestCoverage(t *testing.T) {
	st, _ := planned(t, map[string]string{
		"foundry.toml": "[profile.default]\n",
		"src/A.sol":    "pragma solidity ^0.8.0;\nimport \"./B.sol\";\nimport \"./Missing.sol\";\ncontract A {}",
		"src/B.sol":    "import \"./A.sol\";\ncontract B {}",
	})
	lines, err := st.Coverage(nil)
	require.NoError(t, err)
	got := map[string]int64{}
	for _, l := range lines {
		got[l.Label] = l.N
	}
	for label, n := range map[string]int64{"Solidity projects: foundry": 1, "Solidity resolve units": 1,
		"Solidity resolve units of an import cycle": 1, "Solidity imports resolved: relative": 2,
		"Solidity imports unresolved: MissingDependency": 1, "Solidity files by arithmetic: checked": 1,
		"Solidity files by arithmetic: unstated": 1, "Solidity rows translated: import_directive · whole file (import \"f.sol\")": 3,
		"Solidity rows translated: contract_declaration": 2, "Solidity rows pending (bodies S5/S6): function_body": 0} {
		require.Equal(t, n, got[label], label)
	}
}

// TestLinearizationFailure: solc refuses `contract C is B, A` when B already derives from A ("Linearization of
// inheritance graph impossible", checked with solc 0.8.28): the unit holding it fails deterministically
// (TypeCheckError), recorded with its reason; `C is A, B` linearises C, B, A and its unit translates.
func TestLinearizationFailure(t *testing.T) {
	st, rs := planned(t, map[string]string{
		"src/Bad.sol":  "pragma solidity ^0.8.0;\ncontract A {}\ncontract B is A {}\ncontract C is B, A {}\n",
		"src/Good.sol": "pragma solidity ^0.8.0;\ncontract A {}\ncontract B is A {}\ncontract C is A, B {}\n",
	})
	for _, s := range rs.Units {
		if s.ID.Name != "src/Bad.sol" {
			continue
		}
		_, err := s.Work(context.Background(), nil, nil)
		var ue *run.UnitError
		require.True(t, errors.As(err, &ue), "%v", err)
		require.Equal(t, run.ClassDeterministic, ue.Class)
		require.Equal(t, model.ReasonTypeCheckError, ue.Reason)
		require.Contains(t, ue.Message, "linearization of inheritance graph impossible for C")
	}
	p := st.plan
	good := p.byPath["src/Good.sol"]
	r := p.linearize(ckey{good, "C"})
	var names []string
	for _, c := range r.list {
		names = append(names, c.name)
	}
	require.Equal(t, []string{"C", "B", "A"}, names)
	require.Empty(t, p.units[p.unitOf[good]].err)
}

// Versions as package manifests and lockfiles write them: only numbers (with a pre-release) are versions; ranges,
// tags and URLs are not. A pre-release orders before its release; 0.x lines are the minor, as npm's caret reads them.
func TestParseVersion(t *testing.T) {
	tests := []struct {
		v, other string
		ok       bool
		cmp      int
		sameLine bool
	}{
		{"4.9.6", "4.9.3", true, 1, true},
		{"4.9.6", "5.7.0", true, -1, false},
		{"0.1.26", "0.1.20", true, 1, true},
		{"0.1.26", "0.2.0", true, -1, false},
		{"1.0.0-beta.0", "1.0.0", true, -1, true},
		{"1.0.0", "1.0.0", true, 0, true},
		{"^4.9.0", "", false, 0, false},
		{"4.9", "", false, 0, false},
		{"latest", "", false, 0, false},
		{"github:OpenZeppelin/openzeppelin-contracts", "", false, 0, false},
		{"", "", false, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.v, func(t *testing.T) {
			a, ok := parseVersion(tt.v)
			require.Equal(t, tt.ok, ok)
			if !ok {
				return
			}
			b, ok := parseVersion(tt.other)
			require.True(t, ok)
			require.Equal(t, tt.cmp, a.compare(b))
			require.Equal(t, -tt.cmp, b.compare(a))
			require.Equal(t, tt.sameLine, a.line() == b.line())
		})
	}
}
