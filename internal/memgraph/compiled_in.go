package memgraph

import (
	"context"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/featureset"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// builtProgram is a program a known command builds: the function it starts with, that one's unit, its module, and the features of what is
// built, nil where they are not known.
type builtProgram struct {
	start    query.Node
	unit     uint32
	module   uint32
	build    *query.ProgramBuild
	features builtFeatures
}

// builtFeatures are the rows of one set of model.FeatureSets: per part its features, "" for the part itself.
type builtFeatures map[featureset.Part]map[string]featureset.State

// readFeatureSets are the sets of record r.
func readFeatureSets(r *model.StartRecord) []builtFeatures {
	var out []builtFeatures
	t := &r.Features
	for i, set := range t.Set {
		if int(set) == len(out) {
			out = append(out, builtFeatures{})
		}
		p := featureset.Part{Module: t.Module[i], Host: t.Host[i] != 0}
		of := out[set][p]
		if of == nil {
			of = map[string]featureset.State{}
			out[set][p] = of
		}
		name, state := "", featureset.On
		if t.Feature[i] != model.NoStr {
			name = r.Strings.At(t.Feature[i])
		}
		if t.Open[i] != 0 {
			state = featureset.Maybe
		}
		of[name] = state
	}
	return out
}

// CompiledIn are the known programs with whether function handle is compiled into each (query.Reader CompiledIn).
func (r *reader) CompiledIn(ctx context.Context, handle string) ([]query.CompiledIn, []query.StartGap, error) {
	nodes, err := r.nodes([]string{handle})
	if err != nil {
		return nil, nil, err
	}
	gr := r.gr
	n := nodes[0]
	gap := func(why model.Reason, read string) ([]query.CompiledIn, []query.StartGap, error) {
		return nil, []query.StartGap{{Reason: why.String(), Read: read}}, nil
	}
	if !gr.stores("FeatureLinks", "FeatureSets") {
		return gap(model.ReasonNotBuilt, "the generation does not record the features programs are built with")
	}
	module, ok := gr.moduleOf(n)
	if !ok || gr.Kinds[n] != KindCallable || !gr.Fn(n) || !repoCallable(gr, n) {
		return gap(model.ReasonOutsideCode, "the function is of no package of the repository: which features its own is built with is not followed")
	}
	m := &gr.g.Manifest
	library, links := model.NoStr, 0
	t := &m.Features
	for i := sort.Search(len(t.Module), func(i int) bool { return t.Module[i] >= module }); i < len(t.Module) && t.Module[i] == module; i++ {
		links++
		if t.To[i] == model.NoIndex && t.Feature[i] == model.NoStr {
			library = t.Unit[i]
		}
	}
	if links == 0 {
		return gap(model.ReasonNotBuilt, "what is compiled into a program is recorded for packages whose manifest states features, and the function's is none")
	}
	held, err := gr.dataRows(ctx)
	if err != nil {
		return nil, nil, err
	}
	if held.commandsUnread != "" {
		return gap(model.ReasonNotBuilt, held.commandsUnread)
	}
	if len(held.built) == 0 {
		return gap(model.ReasonConfiguration, "no command that was read builds a program some file starts: of programs nothing starts, nothing is said here")
	}
	cond, when, err := gr.conditionOf(ctx, n)
	if err != nil {
		return nil, nil, err
	}
	unit := gr.cl.Nodes.Unit[n]
	target := ""
	if path := m.Units.ImportPath[unit]; library == model.NoStr || path != library {
		target = m.Strings.At(path)
	}
	rows := make([]query.CompiledIn, 0, len(held.built))
	for i := range held.built {
		p := &held.built[i]
		x := query.CompiledIn{Program: p.start, Build: p.build, When: when}
		x.InBuild, x.Read = p.has(module, unit, target, cond)
		rows = append(rows, x)
	}
	return rows, nil, nil
}

// condition is whether what a function stands under holds in a build whose features has tells.
type condition func(has func(feature string) featureset.State) model.InBuild

// has decides whether program p has the function of module and unit that stands under cond; target names the unit where it is a program, a
// test or an example, "" for the library, which the module's programs and other modules take in. read is why it is out, or not known.
func (p *builtProgram) has(module, unit uint32, target string, cond condition) (in, read string) {
	unknown, out := model.InBuildUnknown.String(), model.InBuildOut.String()
	if unit != p.unit && target != "" {
		if module == p.module {
			return unknown, "whether the program takes this file in: the function was read as part of " + target + ", and targets of one package may share a file"
		}
		return out, "it is of " + target + ", a program, a test or an example of another package"
	}
	if p.features == nil {
		// no feature decides what is in every build of the program's own package, or in none
		if s := cond(func(string) featureset.State { return featureset.Maybe }); module == p.module && s != model.InBuildUnknown {
			if s == model.InBuildOut {
				return out, "the condition it stands under does not hold"
			}
			return s.String(), ""
		}
		return unknown, "which features are on: the gaps of the build say why"
	}
	of := p.features[featureset.Part{Module: module}]
	switch {
	case of == nil && p.features[featureset.Part{Module: module, Host: true}] != nil:
		return out, "its package runs during the build alone"
	case of == nil:
		return out, "its package is not built into the program"
	}
	switch s := cond(func(f string) featureset.State { return of[f] }); {
	case s == model.InBuildOut:
		return out, "the condition it stands under does not hold"
	case s == model.InBuildUnknown:
		return unknown, "the condition it stands under: the machine built for, a setting, or a feature that may be on decides"
	case of[""] == featureset.Maybe:
		return unknown, "whether its package is built into the program: the machine built for decides, or code outside the repository"
	}
	return model.InBuildIn.String(), ""
}

// conditionOf is the condition function n stands under, its file's and its own, and its text, "" for none.
func (gr *Graph) conditionOf(ctx context.Context, n uint32) (condition, string, error) {
	u := gr.cl.Nodes.Unit[n]
	row, err := gr.g.Callable(ctx, u, gr.cl.Nodes.Row[n])
	if err != nil {
		return nil, "", fmt.Errorf("memgraph: callable %s: %w", gr.NodeID(n), err)
	}
	p, ok := gr.pathOf(n)
	if !ok {
		return nil, "", fmt.Errorf("memgraph: callable %s has no file path", gr.NodeID(n))
	}
	f, err := gr.g.Fragment(ctx, store.FileRow{Path: p, Unit: u, Part: row.Part, Key: row.File})
	if err != nil {
		return nil, "", fmt.Errorf("memgraph: the condition of callable %s: %w", gr.NodeID(n), err)
	}
	if int(row.Row) >= len(f.Callables.Decl) || int(f.Callables.Decl[row.Row]) >= len(f.Decls.Cond) {
		return nil, "", fmt.Errorf("%w: callable %s names row %d of its file's callables", store.ErrCorrupt, gr.NodeID(n), row.Row)
	}
	file, own := f.Header.Cond, f.Decls.Cond[f.Callables.Decl[row.Row]]
	when := gr.buildConds[gr.fns[n].fileNode-gr.fileBase]
	if s := gr.declConds[n]; s != "" && s != when {
		if when != "" {
			when = "(" + when + ") && "
			s = "(" + s + ")"
		}
		when += s
	}
	return func(has func(string) featureset.State) model.InBuild {
		return featureset.Under(model.CondAnd, "", []model.InBuild{holds(f, file, has), holds(f, own, has)}, has)
	}, when, nil
}

// holds is whether condition ix of file f holds in a build whose features has tells.
func holds(f *model.FileFragment, ix model.CondIx, has func(string) featureset.State) model.InBuild {
	c := &f.Conds
	if ix == model.NoCond || int(ix) >= len(c.Op) {
		return model.InBuildIn
	}
	atom := ""
	if c.Op[ix] == model.CondAtom {
		atom = f.Strings.At(c.Atom[ix])
	}
	args := c.Args[ix]
	kids := make([]model.InBuild, 0, args.N)
	for _, k := range c.Children[args.Off : args.Off+args.N] {
		kids = append(kids, holds(f, k, has))
	}
	return featureset.Under(c.Op[ix], atom, kids, has)
}
