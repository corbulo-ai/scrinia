package memgraph

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/featureset"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// overflowBuildsSince is the first model version that records in which builds a package's code checks overflow
// (model.PackageBuilds) and marks every operation they decide.
const overflowBuildsSince = 260

// OverflowBuilds are the builds of the code node handle stands in and whether each checks integer overflow there
// (query.Reader OverflowBuilds), as stored for its unit alone, else for its module's package.
func (r *reader) OverflowBuilds(_ context.Context, handle string) ([]query.OverflowBuild, bool, error) {
	recorded := r.gr.g.Pointer.Model >= overflowBuildsSince
	nodes, err := r.nodes([]string{handle})
	if err != nil {
		return nil, false, err
	}
	gr := r.gr
	n := nodes[0]
	if gr.Kinds[n] != KindCallable && gr.Owner[n] != model.NoIndex {
		n = gr.Owner[n]
	}
	module, ok := gr.moduleOf(n)
	if !ok || gr.Kinds[n] != KindCallable {
		return nil, recorded, nil
	}
	m := &gr.g.Manifest
	t, unit := &m.Packages, m.Units.ImportPath[gr.cl.Nodes.Unit[n]]
	from := sort.Search(len(t.Module), func(i int) bool { return t.Module[i] >= module })
	var own, pkg []query.OverflowBuild
	for i := from; i < len(t.Module) && t.Module[i] == module; i++ {
		if t.Unit[i] != model.NoStr && t.Unit[i] != unit {
			continue
		}
		b, err := overflowRow(m, i)
		if err != nil {
			return nil, false, err
		}
		if t.Unit[i] == unit {
			own = append(own, b)
		} else {
			pkg = append(pkg, b)
		}
	}
	if len(own) > 0 {
		return own, recorded, nil
	}
	return pkg, recorded, nil
}

// overflowRow is row i of the packages' builds.
func overflowRow(m *store.ManifestRecord, i int) (query.OverflowBuild, error) {
	t := &m.Packages
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return m.Strings.At(x)
	}
	root := t.Root[i]
	if int(root) >= len(m.Modules.Manifest) {
		return query.OverflowBuild{}, fmt.Errorf("memgraph: a package's build names module row %d of %d", root, len(m.Modules.Manifest))
	}
	b := query.OverflowBuild{Workspace: path.Dir(str(m.Modules.Manifest[root])), Profile: str(t.Profile[i]), Host: t.Host[i] != 0,
		Checks: t.Overflow[i] != 0, Default: t.Default[i] != 0, Path: str(t.File[i]), Line: t.Line[i]}
	if why := t.Reason[i]; why != model.ReasonInvalid {
		b.Open, b.Elsewhere = why.String(), why == model.ReasonNotBuilt
	}
	return b, nil
}

// programBuilds are the builds of the programs started, by row of r's Starts.
func (gr *Graph) programBuilds(r *model.StartRecord) (map[uint32]*query.ProgramBuild, error) {
	m, t := &gr.g.Manifest, &r.Builds
	sets := readFeatureSets(r)
	out := map[uint32]*query.ProgramBuild{}
	rows := make([]*query.ProgramBuild, len(t.Start))
	dir := func(row uint32) (string, error) {
		if int(row) >= len(m.Modules.Manifest) || m.Modules.Manifest[row] == model.NoStr {
			return "", fmt.Errorf("memgraph: the build of a program names module row %d, which states no manifest", row)
		}
		return path.Dir(m.Strings.At(m.Modules.Manifest[row])), nil
	}
	for i, start := range t.Start {
		b := &query.ProgramBuild{Place: fmt.Sprintf("%s:%d", r.Strings.At(t.Path[i]), t.Line[i]), Profile: r.Strings.At(t.Profile[i])}
		var err error
		if b.Package, err = dir(t.Module[i]); err != nil {
			return nil, err
		}
		if b.Workspace, err = dir(t.Root[i]); err != nil {
			return nil, err
		}
		if set := t.Set[i]; set != model.NoIndex {
			b.FeaturesKnown = true
			of := sets[set][featureset.Part{Module: t.Module[i]}]
			for _, f := range slices.Sorted(maps.Keys(of)) {
				switch {
				case f == "":
				case of[f] == featureset.On:
					b.Features = append(b.Features, f)
				default:
					b.MayFeatures = append(b.MayFeatures, f)
				}
			}
		}
		p := &m.Packages
		for j := sort.Search(len(p.Module), func(j int) bool { return p.Module[j] >= t.Module[i] }); j < len(p.Module) && p.Module[j] == t.Module[i]; j++ {
			if p.Root[j] != t.Root[i] || p.Unit[j] != model.NoStr || p.Host[j] != 0 || p.Reason[j] == model.ReasonNotBuilt || m.Strings.At(p.Profile[j]) != b.Profile {
				continue
			}
			o, err := overflowRow(m, j)
			if err != nil {
				return nil, err
			}
			if t.Changed[i] != 0 && o.Open == "" {
				o.Open = model.ReasonConfiguration.String()
			} else if o.Open != "" {
				b.Gaps = append(b.Gaps, query.StartGap{Reason: o.Open, Place: b.Place, Read: "whether the configuration " + b.Profile + " checks overflow in the package " + b.Package})
			}
			b.Overflow = &o
		}
		if b.Overflow == nil {
			b.Gaps = append(b.Gaps, query.StartGap{Reason: model.ReasonConfiguration.String(), Place: b.Place, Read: "the configuration " + b.Profile + ": no file of the workspace " + b.Workspace + " that was read states it"})
		}
		rows[i], out[start] = b, b
	}
	o := &r.Otherwise
	for i, b := range o.Build {
		rows[b].Gaps = append(rows[b].Gaps, query.StartGap{Reason: o.Reason[i].String(), Place: fmt.Sprintf("%s:%d", r.Strings.At(o.At[i]), o.Line[i]), Read: r.Strings.At(o.Read[i])})
	}
	return out, nil
}
