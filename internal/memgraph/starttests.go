package memgraph

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// testFunction is a function of a runner's role, once whatever units hold it.
type testFunction struct {
	node *query.Node
	name string
	role model.CallableRole
	file uint32 // its file's row
}

// testFunctions lists the functions the runs of a start record call (model.TestRuns): each package's are looked up once, and
// placed once however many runs call them.
type testFunctions struct {
	gr       *Graph
	r        *model.StartRecord
	str      func(model.StrIx) string
	dirs     map[string][]testFunction
	files    map[string][]string // per directory the files of the repository in it
	packages [][]string          // per run the directories of its packages
}

// of is run of the record with the functions it calls, and what is not known of them.
func (t *testFunctions) of(ctx context.Context, run uint32, through []string) (x query.TestRun, open []query.StartGap, err error) {
	rows := &t.r.Tests
	x = query.TestRun{Names: t.str(rows.Names[run]), Skips: t.str(rows.Skips[run]), Benchmarks: t.str(rows.Benchmarks[run]), Through: through}
	if tags := t.str(rows.Tags[run]); tags != "" {
		x.Tags = strings.Split(tags, ",")
	}
	choice, err := catalog.NewTestChoice(x.Names, x.Skips, x.Benchmarks, x.Tags, strings.Split(t.str(rows.Host[run]), ","))
	if err != nil {
		return x, nil, err
	}
	at := through[len(through)-1]
	outputs := false
	asked := map[uint32]bool{} // the files a gap names
	x.Packages = t.packages[run]
	for _, dir := range x.Packages {
		fns, err := t.in(ctx, dir)
		if err != nil {
			return x, nil, err
		}
		for _, f := range fns {
			runs, output := choice.Runs(f.name, f.role)
			if !runs {
				continue
			}
			if cond, some := t.gr.buildWhen[f.file]; some {
				built, known := choice.Built(cond)
				if known && !built {
					continue
				}
				if !known && !asked[f.file] {
					asked[f.file] = true
					open = append(open, query.StartGap{Reason: model.ReasonHostDependent.String(), Place: at, Read: "whether " + t.gr.rowPath(f.file) + " is among the tests: it is built where " + t.gr.buildConds[f.file]})
				}
			}
			outputs = outputs || output
			x.Functions = append(x.Functions, f.node)
		}
	}
	if outputs {
		open = append(open, query.StartGap{Reason: model.ReasonNotBuilt.String(), Place: at, Read: "whether its examples run: one that states no output is only compiled"})
	}
	return x, open, nil
}

// in are the functions of a runner's role the files of directory dir declare, by file and line.
func (t *testFunctions) in(ctx context.Context, dir string) ([]testFunction, error) {
	if fns, ok := t.dirs[dir]; ok {
		return fns, nil
	}
	gr := t.gr
	if t.files == nil {
		gr.holdPaths()
		t.files = map[string][]string{}
		for p := range gr.pathRows {
			t.files[path.Dir(p)] = append(t.files[path.Dir(p)], p)
		}
	}
	gr.rolesOnce.Do(gr.holdRoles)
	out := []testFunction{}
	for _, p := range slices.Sorted(slices.Values(t.files[dir])) {
		cs, err := gr.FileCallables(ctx, p)
		if err != nil {
			return nil, err
		}
		seen := map[model.KeyHash]bool{}
		for _, c := range cs {
			roles, key := gr.testRoles[[2]uint32{gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c]}], gr.cl.Nodes.Key[c]
			if len(roles) == 0 || seen[key] {
				continue
			}
			seen[key] = true
			nd, err := gr.place(ctx, c)
			if err != nil {
				return nil, err
			}
			out = append(out, testFunction{node: &nd, name: nd.Name, role: roles[0], file: gr.fns[c].fileNode - gr.fileBase})
		}
	}
	t.dirs[dir] = out
	return out, nil
}
