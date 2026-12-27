package golang

import (
	"path"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// oldRepository is a repository of before Go modules at repo/, which its import paths call example.org/a/app.
func oldRepository(more map[string]string) map[string]string {
	files := map[string]string{
		"repo/main.go":       "package main\n\nimport \"example.org/a/app/core\"\n\nfunc main() { core.Run() }\n",
		"repo/core/core.go":  "package core\n\nimport (\n\t\"example.org/a/app/core/log\"\n\t\"example.org/a/app/names\"\n)\n\nfunc Run() { log.Say(names.One) }\n",
		"repo/core/log/l.go": "package log\n\nfunc Say(string) {}\n",
		"repo/names/n.go":    "package names\n\nconst One = \"1\"\n",
	}
	for p, s := range more {
		if s == "" {
			delete(files, p)
		} else {
			files[p] = s
		}
	}
	return files
}

type textSource map[string]string

func (s textSource) Read(p string) ([]byte, error) { return []byte(s[p]), nil }

func trees(t *testing.T, files map[string]string) []tree {
	t.Helper()
	p := &plan{lang: sharedLanguage(t), byDir: map[string][]int{}}
	var err error
	src := textSource(files)
	for name, text := range files {
		f := lang.File{Path: name, Role: lang.RoleSource}
		if base := path.Base(name); base == "go.mod" {
			f.Role = lang.RoleManifest
		} else {
			p.byDir[dirOf(name)] = append(p.byDir[dirOf(name)], len(p.files))
		}
		p.files = append(p.files, f)
		p.headers = append(p.headers, readHeader(name, []byte(text), p.lang.env()))
	}
	p.mods, err = readModules(p.files, src)
	require.NoError(t, err)
	return p.statedTrees()
}

func TestStatedTrees(t *testing.T) {
	app := []tree{{"repo", "example.org/a/app"}}
	require.Equal(t, app, trees(t, oldRepository(nil)))
	for name, c := range map[string]struct {
		more map[string]string
		want []tree
	}{
		"two packages state nothing":                              {map[string]string{"repo/names/n.go": "", "repo/core/core.go": "package core\n\nimport \"example.org/a/app/core/log\"\n\nfunc Run() { log.Say(\"\") }\n"}, nil},
		"an import that is not there":                             {map[string]string{"repo/core/more.go": "package core\n\nimport _ \"example.org/a/app/gone\"\n"}, nil},
		"another repository whose layout is alike in one package": {map[string]string{"repo/core/more.go": "package core\n\nimport _ \"example.org/b/lib/names\"\n"}, app},
		"a module says its path":                                  {map[string]string{"repo/go.mod": "module example.org/a/other\n"}, nil},
		"a layout copied whole names every directory twice":       {map[string]string{"repo/core/more.go": "package core\n\nimport (\n\t_ \"example.org/b/lib/names\"\n\t_ \"example.org/b/lib/core\"\n\t_ \"example.org/b/lib/core/log\"\n)\n"}, nil},
		"a part of it that names three packages of its own": {map[string]string{
			"repo/core/more.go": "package core\n\nimport (\n\t_ \"example.org/a/app/core/x\"\n\t_ \"example.org/a/app/core/y\"\n)\n",
			"repo/core/x/x.go":  "package x\n", "repo/core/y/y.go": "package y\n",
		}, app},
		"a part of it that names itself another way": {map[string]string{
			"repo/core/more.go": "package core\n\nimport (\n\t_ \"example.org/b/lib/x\"\n\t_ \"example.org/b/lib/y\"\n\t_ \"example.org/b/lib/z\"\n)\n",
			"repo/core/x/x.go":  "package x\n", "repo/core/y/y.go": "package y\n", "repo/core/z/z.go": "package z\n",
		}, nil},
		"and explains less than the rest": {map[string]string{
			"repo/core/more.go": "package core\n\nimport (\n\t_ \"example.org/b/lib/x\"\n\t_ \"example.org/b/lib/y\"\n\t_ \"example.org/b/lib/z\"\n)\n",
			"repo/core/x/x.go":  "package x\n\nimport _ \"example.org/a/app/names\"\n", "repo/core/y/y.go": "package y\n\nimport _ \"example.org/a/app/names\"\n", "repo/core/z/z.go": "package z\n",
		}, nil},
		"an import a module of the checkout declares": {map[string]string{
			"repo/core/more.go": "package core\n\nimport _ \"example.org/a/app/apart/x\"\n",
			"apart/go.mod":      "module example.org/a/app/apart\n", "apart/x/x.go": "package x\n",
		}, app},
		"what a module below it imports": {map[string]string{
			"repo/tool/go.mod": "module example.org/tool\n", "repo/tool/t.go": "package tool\n\nimport _ \"example.org/a/app/gone\"\n",
		}, app},
		"two repositories side by side": {map[string]string{
			"more/a/a.go": "package a\n\nimport (\n\t_ \"example.org/more/b\"\n\t_ \"example.org/more/c\"\n\t_ \"example.org/more/d\"\n\t_ \"example.org/a/app/names\"\n)\n",
			"more/b/b.go": "package b\n", "more/c/c.go": "package c\n", "more/d/d.go": "package d\n",
		}, []tree{{"more", "example.org/more"}, {"repo", "example.org/a/app"}}},
	} {
		t.Run(name, func(t *testing.T) {
			for range 5 { // the order files and trees are read in does not matter
				require.Equal(t, c.want, trees(t, oldRepository(c.more)))
			}
		})
	}
}

// A call into another package of such a repository is a call of its function, by the path the code gives it.
func TestStatedTrees_callsAreResolved(t *testing.T) {
	tr := translateAll(t, oldRepository(nil))
	require.Empty(t, tr.errs)
	var paths []string
	for _, u := range tr.recs {
		require.Empty(t, u.Errors, u.ImportPath)
		paths = append(paths, u.ImportPath)
		for _, im := range u.Imports {
			require.Equal(t, model.BasisConvention.String(), im.Basis, im.Path)
			require.Equal(t, model.CompletenessOpen.String(), im.Compl, im.Path)
		}
	}
	require.ElementsMatch(t, []string{"example.org/a/app", "example.org/a/app/core", "example.org/a/app/core/log", "example.org/a/app/names"}, paths)
}

// The directory is named as the path ends: the tree is the repository's directory, not the one that holds it.
func TestStatedTrees_namedAsTheirDirectory(t *testing.T) {
	files := map[string]string{}
	for p, s := range oldRepository(nil) {
		files["app"+p[len("repo"):]] = s
	}
	require.Equal(t, []tree{{"app", "example.org/a/app"}}, trees(t, files))
}
