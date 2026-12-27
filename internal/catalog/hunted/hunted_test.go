package hunted

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const mod = "example.com/Lib"

// rule is a hunted record of example.com/Lib at v1.0.0 for function name: two parameters, one result; flows lists
// "argN" inputs reaching the result.
func rule(name string, labels string, flows ...string) string {
	var fs []string
	for _, f := range flows {
		fs = append(fs, `{"from": {"kind": "arg", "index": `+f[3:]+`}, "to": {"kind": "res", "index": 0}, "how": "derived"}`)
	}
	return `{"pkg": "example.com/Lib", "name": "` + name + `", "module": "example.com/Lib", "versions": {"min": "v1.0.0", "max": "v1.0.0"}, ` +
		`"summary": {"params": 2, "results": 1, "complete": true, "flows": [` + strings.Join(fs, ", ") + `]}, "labels": [` + labels + `], ` +
		`"sources": ["example.com/Lib@v1.0.0 a.go:1: read"]}`
}

// tree is a rules tree holding the files, each listed with its true hash, module and range.
func tree(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	list := "# test list\n"
	for p, body := range files {
		fsys[p] = &fstest.MapFile{Data: []byte(body)}
		sum := sha256.Sum256([]byte(body))
		rng := strings.TrimSuffix(p[strings.LastIndex(p, "/")+1:], ".jsonl")
		list += p + " " + hex.EncodeToString(sum[:]) + " " + mod + " " + strings.Replace(rng, "_", "..", 1) + " rulecheck@abc\n"
	}
	fsys[listName] = &fstest.MapFile{Data: []byte(list)}
	return fsys
}

const file = "go/example.com/!lib/v1.0.0_v1.0.0.jsonl"

// cellLine declares cell v of example.com/Lib's Box.
const cellLine = `{"cell": {"name": "example.com/Lib.Box#v"}, "module": "example.com/Lib", "versions": {"min": "v1.0.0", "max": "v1.0.0"}, ` +
	`"sources": ["example.com/Lib@v1.0.0 a.go:2: v"]}`

// The embedded tree loads: every file hunted.list names gives one rule per record line, each rule of the line's
// module and range (the package is ID 102, marked hunted), each stating the language of its rule directory; a
// directory no language is given for is refused.
func TestLoad_embedded(t *testing.T) {
	_, err := Load(map[string]model.LanguageID{"go": 1})
	require.ErrorContains(t, err, "names no language")
	p, err := Load(map[string]model.LanguageID{"go": 1, "rust": 3, "solidity": 4})
	require.NoError(t, err)
	for _, e := range p.Entries {
		require.NotZero(t, e.Language, "%s states its language", e.Callee)
	}
	require.Equal(t, ID, p.ID)
	require.Equal(t, catalog.PackageHunted, p.Kind)
	list, err := embedded.ReadFile("rules/" + listName)
	require.NoError(t, err)
	lines, err := parseList(list)
	require.NoError(t, err)
	at, cells := 0, 0
	for _, l := range lines {
		data, err := embedded.ReadFile("rules/" + l.path)
		require.NoError(t, err)
		records := 0
		for _, line := range strings.Split(string(data), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			if strings.HasPrefix(line, `{"cell": `) {
				cells++
				continue
			}
			records++
		}
		require.Positive(t, records, l.path)
		require.LessOrEqual(t, at+records, len(p.Entries), l.path)
		for _, e := range p.Entries[at : at+records] {
			require.Equal(t, l.module, e.Module, "%s %s", l.path, e.Callee)
			require.Equal(t, l.versions, e.Versions, "%s %s", l.path, e.Callee)
		}
		t.Logf("%s: %d rules", l.path, records)
		at += records
	}
	require.Equal(t, len(p.Entries), at, "every rule comes from a listed file")
	require.Len(t, p.Cells, cells, "every cell line declares a cell")
}

// A listed file loads as its records state; every way a file and its list line disagree fails the load.
func TestLoad_list(t *testing.T) {
	p, err := load(tree(map[string]string{file: rule("Join", "", "arg0") + "\n"}), nil)
	require.NoError(t, err)
	require.Len(t, p.Entries, 1)
	require.Equal(t, catalog.Fn(mod, "Join"), p.Entries[0].Callee)

	// a cell line declares a cell of the package (catalog.Cell), with its source
	p, err = load(tree(map[string]string{file: rule("Join", "", "arg0") + "\n" + cellLine + "\n"}), nil)
	require.NoError(t, err)
	require.Len(t, p.Entries, 1)
	require.Equal(t, []catalog.Cell{{Name: "example.com/Lib.Box#v", Source: "example.com/Lib@v1.0.0 a.go:2: v"}}, p.Cells)

	for name, tt := range map[string]struct {
		fsys fstest.MapFS
		want string
	}{
		"unlisted file": {func() fstest.MapFS {
			f := tree(map[string]string{file: rule("Join", "")})
			f["go/example.com/!lib/v1.1.0_v1.1.0.jsonl"] = &fstest.MapFile{Data: []byte(rule("Join", ""))}
			return f
		}(), "go/example.com/!lib/v1.1.0_v1.1.0.jsonl is not listed"},
		"hash": {func() fstest.MapFS {
			f := tree(map[string]string{file: rule("Join", "")})
			f[file] = &fstest.MapFile{Data: []byte(rule("Split", ""))}
			return f
		}(), "sha256"},
		"listed, absent": {func() fstest.MapFS {
			f := tree(map[string]string{file: rule("Join", "")})
			delete(f, file)
			return f
		}(), "listed but not readable"},
		"path not of the module": {tree(map[string]string{"go/example.com/Lib/v1.0.0_v1.0.0.jsonl": rule("Join", "")}),
			"is not go/example.com/!lib/v1.0.0_v1.0.0.jsonl"},
		"record of another range": {tree(map[string]string{file: strings.Replace(rule("Join", ""), `"max": "v1.0.0"`, `"max": "v1.2.0"`, 1)}),
			"the file is example.com/Lib v1.0.0"},
		"events": {tree(map[string]string{file: strings.Replace(rule("Join", ""), `"labels": []`,
			`"labels": [], "events": [{"kind": "acquire", "object": {"kind": "arg", "index": 0}}]`, 1)}), "never hunted (kind 5)"},
		"cell of another range": {tree(map[string]string{file: strings.Replace(cellLine, `"max": "v1.0.0"`, `"max": "v1.2.0"`, 1)}),
			"cell example.com/Lib.Box#v: module"},
		"cell name": {tree(map[string]string{file: strings.Replace(cellLine, `Lib.Box#v`, `LibBox`, 1)}), "is not <package>.<Type>#<cell>"},
		"unknown field": {tree(map[string]string{file: strings.Replace(rule("Join", ""), `"labels": []`, `"when": []`, 1)}),
			`unknown field "when"`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := load(tt.fsys, nil)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

// Precedence hand > ported > hunted: for one callee stated by all three, the hand summary
// is applied and the ported and hunted summaries are recorded as two conflicts; a callee only a hunted rule states
// is applied with framework 102 in its rule reference (the reference its rows carry); a hunted label beside a
// ported label adds to it (the owner's decision; registry's TestDisagreements lists the difference); two hunted
// rules of one callee and range are an error; two hunted files of one module whose ranges overlap are ErrOverlap.
func TestPrecedence(t *testing.T) {
	h, err := load(tree(map[string]string{file: rule("Join", "", "arg0") + "\n" + rule("Only", "", "arg1") + "\n" +
		rule("Labelled", `"File"`, "arg0") + "\n"}), nil)
	require.NoError(t, err)
	hand := &catalog.Package{ID: 7, Name: "hand", Entries: []catalog.Entry{{Callee: catalog.Fn(mod, "Join"), Source: "hand rule",
		Summary: &catalog.Summary{Params: 2, NResults: 1, Complete: true, Flows: []catalog.Flow{{From: catalog.Arg(1), To: catalog.Res(0), How: catalog.HowCopy}}}}}}
	ported := &catalog.Package{ID: 100, Name: "ported", Kind: catalog.PackagePorted, Entries: []catalog.Entry{
		{Callee: catalog.Fn(mod, "Join"), Source: "ported rule", Summary: &catalog.Summary{Params: 2, NResults: 1}},
		{Callee: catalog.Fn(mod, "Labelled"), Source: "ported label", Labels: []model.LabelKind{model.LabelTimeRead}},
	}}
	var cat *catalog.Catalog
	for _, order := range [][]*catalog.Package{{h, ported, hand}, {hand, ported, h}} { // the list order decides nothing
		cat, err = catalog.New(order...)
		require.NoError(t, err)
		var kept []*catalog.Summary
		for _, e := range cat.Lookup(catalog.Fn(mod, "Join")) {
			if e.Summary != nil {
				kept = append(kept, e.Summary)
			}
		}
		require.Len(t, kept, 1)
		require.Equal(t, catalog.Arg(1), kept[0].Flows[0].From, "the hand summary")
		var dropped []string
		for _, x := range cat.Conflicts {
			require.Equal(t, "summary", x.Kind)
			require.NotEqual(t, "hunted", x.Kept)
			dropped = append(dropped, x.Ported)
		}
		require.ElementsMatch(t, []string{"ported rule", "example.com/Lib@v1.0.0 a.go:1: read"}, dropped)
	}

	refs := func(callee catalog.Callee) map[string]model.FrameworkID {
		out := map[string]model.FrameworkID{}
		for _, e := range cat.Lookup(callee) {
			if e.Summary != nil {
				out["summary"] = e.RuleRef().Framework
			}
			for _, l := range e.Labels {
				out["label "+l.String()] = e.RuleRef().Framework
			}
		}
		return out
	}
	require.Equal(t, map[string]model.FrameworkID{"summary": ID}, refs(catalog.Fn(mod, "Only")))
	require.Equal(t, map[string]model.FrameworkID{"summary": ID, "label TimeRead": 100, "label File": ID}, refs(catalog.Fn(mod, "Labelled")))

	_, err = catalog.New(h, &catalog.Package{ID: 103, Name: "hunted again", Kind: catalog.PackageHunted, Entries: []catalog.Entry{h.Entries[1]}})
	require.True(t, errors.Is(err, catalog.ErrDuplicate), "%v", err)

	over := h.Entries[0]
	over.Versions = catalog.Versions{Min: "v1.0.0", Max: "v1.1.0"}
	_, err = catalog.New(h, &catalog.Package{ID: 103, Name: "hunted again", Kind: catalog.PackageHunted, Entries: []catalog.Entry{over}})
	require.True(t, errors.Is(err, catalog.ErrOverlap), "%v", err)
}

// A hunted rule never states what a reviewed rule of the callee states for a kind other than the summary: roles and
// result types too go to the reviewed rule, the hunted one recorded.
func TestPrecedence_otherKinds(t *testing.T) {
	callee := catalog.Fn(mod, "Exec")
	hunt := catalog.Entry{Callee: callee, Source: "hunted", Module: mod, Versions: catalog.Versions{Min: "v1.0.0", Max: "v1.0.0"},
		Labels: []model.LabelKind{model.LabelFile}, Roles: []catalog.OperandRole{{Role: model.EffectRole(1), At: catalog.Arg(0)}}, ResultTypes: []string{"int"}}
	hand := catalog.Entry{Callee: callee, Source: "hand", Labels: []model.LabelKind{model.LabelFile},
		Roles: []catalog.OperandRole{{Role: model.EffectRole(1), At: catalog.Arg(1)}}, RolesComplete: true}
	cat, err := catalog.New(&catalog.Package{ID: ID, Name: "hunted", Kind: catalog.PackageHunted, Entries: []catalog.Entry{hunt}},
		&catalog.Package{ID: 7, Name: "hand", Entries: []catalog.Entry{hand}})
	require.NoError(t, err)
	require.Equal(t, []catalog.Conflict{{Callee: callee, Kind: "roles", Kept: "hand", Ported: "hunted"}}, cat.Conflicts)
	for _, e := range cat.Lookup(callee) {
		if e.Source == "hunted" {
			require.Empty(t, e.Roles)
			require.Equal(t, []string{"int"}, e.ResultTypes, "no reviewed rule states result types")
		}
	}
}
