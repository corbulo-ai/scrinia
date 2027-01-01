package memgraph

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The repository's structure, held as nodes and edges (a re-shape of rows the load already reads, no
// program fact computed): a KindFile node per row of the manifest's file table, a KindUnit node per build unit of its
// unit table, a KindModule node per row of its module table, one KindGeneration node; and four families, numbered in this file's fixed range
// 80–89:
//   - FamOwns: a repository callable → each value and block it owns (the Owner column of its node range);
//   - FamInFile: a repository callable → the file it is declared in (its Callables row's file, by unit and ordinal);
//   - FamInUnit: a published file → the build unit owning it (the file row's Unit; a file several units own has a
//     row, and so a node, per unit);
//   - FamRequires: a repository module → each module a requirement row of it takes code from (Requirements From → To, the row's selection completeness and reason).
const (
	FamOwns graphaccess.Family = 80 + iota
	FamInFile
	FamInUnit
	FamRequires
)

func init() {
	Families = append(Families, FamOwns, FamInFile, FamInUnit, FamRequires)
	familyNames[FamOwns] = "owns"
	familyNames[FamInFile] = "in-file"
	familyNames[FamInUnit] = "in-unit"
	familyNames[FamRequires] = "requires"
}

// structureBases places the structure nodes after the first n nodes and returns the node count with them.
func (gr *Graph) structureBases(n uint32) int {
	m := &gr.g.Manifest
	gr.fileBase = n
	gr.unitBase = gr.fileBase + uint32(len(m.Files.Path))
	gr.moduleBase = gr.unitBase + uint32(gr.g.UnitCount())
	gr.genNode = gr.moduleBase + uint32(len(m.Modules.Kind))
	return int(gr.genNode) + 1
}

// structureColumns fills the structure nodes' columns, each repository callable's file node, and the generation's
// absent units. A callable whose (unit, file) no file row names fails the load: its file is an identity mismatch.
func (gr *Graph) structureColumns(ctx context.Context) error {
	for n := gr.fileBase; n <= gr.genNode; n++ { // its own range: the persisted data's nodes follow it
		k := KindFile
		switch {
		case n == gr.genNode:
			k = KindGeneration
		case n >= gr.moduleBase:
			k = KindModule
		case n >= gr.unitBase:
			k = KindUnit
		}
		gr.Kinds[n], gr.Owner[n] = k, model.NoIndex
	}
	t := &gr.g.Manifest.Files
	rowOf := make(map[[2]uint32]uint32, len(t.Path))
	for i := range t.Path {
		if t.Unit[i] != model.NoIndex {
			rowOf[[2]uint32{t.Unit[i], t.File[i]}] = uint32(i)
		}
	}
	gr.fileCallables = map[uint32][]uint32{}
	for c, f := range gr.fns {
		if f == nil {
			continue
		}
		if f.d.Head.Status == model.DeriveComplete && f.d.Head.Lines == 0 {
			return fmt.Errorf("memgraph: callable %d has derived facts that state no lines: its span is not known", c)
		}
		r, ok := rowOf[[2]uint32{gr.cl.Nodes.Unit[c], f.fileOrd}]
		if !ok {
			return fmt.Errorf("memgraph: callable %d is declared in file %d of unit %d, which no file row names", c, f.fileOrd,
				gr.cl.Nodes.Unit[c])
		}
		f.fileNode = gr.fileBase + r
		gr.fileCallables[f.fileNode] = append(gr.fileCallables[f.fileNode], uint32(c))
	}
	gr.unitPaths = make([]string, gr.g.UnitCount())
	for u := range gr.unitPaths {
		p, _, err := gr.g.UnitName(uint32(u))
		if err != nil {
			return fmt.Errorf("memgraph: unit %d: %w", u, err)
		}
		gr.unitPaths[u] = p
	}
	absent, err := gr.absences()
	if err != nil {
		return err
	}
	parts, err := gr.unparsedParts(ctx)
	if err != nil {
		return err
	}
	gr.absentUnits, gr.unparsed = slices.Concat(absent, parts, gr.unreadFiles()), len(parts) > 0 || len(gr.gapFns) > 0
	code := slices.DeleteFunc(slices.Clone(parts), func(a unitAbsence) bool { return a.declares })
	gr.hiddenCode = slices.Concat(code, gr.unparsedBodies())
	gr.linkAbsent, gr.linkAbsentPath = map[uint32]int{}, map[string]int{}
	for i, a := range absent {
		if gr.Kinds[a.node] != KindUnit {
			continue
		}
		if u := a.node - gr.unitBase; gr.g.LinkAbsent(u) != model.ReasonInvalid {
			gr.linkAbsent[u] = i
			gr.linkAbsentPath[gr.unitPaths[u]] = i
		}
	}
	return gr.loadScope()
}

// structureRows appends the structure families' rows to rows, and the similarity layer's member rows.
func (gr *Graph) structureRows(rows []row) ([]row, error) {
	for c, f := range gr.fns {
		if f == nil {
			continue
		}
		for i := uint32(0); i < f.n[0]+f.n[1]; i++ { // the value range, then the block range (localKinds order)
			rows = append(rows, row{from: uint32(c), to: f.off[0] + i, fam: FamOwns})
		}
		rows = append(rows, row{from: uint32(c), to: f.fileNode, fam: FamInFile})
	}
	t := &gr.g.Manifest.Files
	nunits := uint32(gr.g.UnitCount())
	for i := range t.Path {
		if u := t.Unit[i]; u != model.NoIndex {
			if u >= nunits {
				return nil, fmt.Errorf("memgraph: file row %d names unit %d of %d", i, u, nunits)
			}
			rows = append(rows, row{from: gr.fileBase + uint32(i), to: gr.unitBase + u, fam: FamInUnit})
		}
	}
	rq := &gr.g.Manifest.Requirements
	nmod := uint32(len(gr.g.Manifest.Modules.Kind))
	for r := range rq.From {
		if rq.From[r] >= nmod || rq.To[r] >= nmod {
			return nil, fmt.Errorf("memgraph: requirement row %d names module %d → %d of %d", r, rq.From[r], rq.To[r], nmod)
		}
		rows = append(rows, row{from: gr.moduleBase + rq.From[r], to: gr.moduleBase + rq.To[r], fam: FamRequires,
			compl: rq.Compl[r], reason: rq.Reason[r]})
	}
	return gr.similarityRows(rows) // the class nodes' members (similarity.go), stored rows as these are
}

// absentBreaks are one absent break per absent unit (the find completeness rule): a find or a stored-table read over
// a generation with failed units is never complete; only filters them (nil: every one).
func (gr *Graph) absentBreaks(only func(unitAbsence) bool) []ResBreak {
	var out []ResBreak
	for _, a := range gr.absentUnits {
		if only != nil && !only(a) {
			continue
		}
		out = append(out, a.gap())
	}
	return out
}

// absentInto is the absent break of the unit whose link facts are absent that node m stands for a declaration of: a
// declaration node of that unit, or the external node a call into it ends at (model.LinkUnitFailed, named by the
// unit's path). A hop to m reaches no stored fact of that unit past the declaration itself, so the answer is
// incomplete there with the unit's absence, never silently complete.
func (gr *Graph) absentInto(m uint32) (ResBreak, bool) {
	if len(gr.linkAbsent) == 0 {
		return ResBreak{}, false
	}
	i, ok := -1, false
	switch gr.Kinds[m] {
	case KindDecl, KindElems, KindType:
		if d, held := gr.Decl(m); held && d.Unit != model.NoIndex {
			i, ok = gr.linkAbsent[d.Unit]
		}
	case KindCallable:
		if !gr.Fn(m) && int(m) < len(gr.cl.Nodes.Kind) && gr.cl.Nodes.Kind[m] == model.LinkUnitFailed && gr.cl.Nodes.Pkg[m] != model.NoStr {
			i, ok = gr.linkAbsentPath[gr.cl.Strings.At(gr.cl.Nodes.Pkg[m])]
		}
	default:
	}
	if !ok {
		return ResBreak{}, false
	}
	a := gr.absentUnits[i]
	return ResBreak{At: a.node, Kind: "absent", Reason: a.reason, Detail: a.detail, Paths: 1, Far: a.node, NoneStored: true}, true
}

// fileRows are the manifest's file rows of path, in row order, from the path → rows table (shared: never written).
func (gr *Graph) fileRows(path string) []uint32 {
	gr.holdPaths()
	rows := gr.pathRows[path]
	gr.Stats.LookupSteps.Add(int64(len(rows)))
	return rows
}

// absentFor is the absent-node filter of a read of the file rows: the units owning them, and the rows themselves
// (a failure-table row names the failed unit's files exactly: a file no failure names, a module manifest say, carries
// none).
func (gr *Graph) absentFor(rows []uint32) func(unitAbsence) bool {
	t := &gr.g.Manifest.Files
	nodes := map[uint32]bool{}
	for _, r := range rows {
		nodes[gr.fileBase+r] = true
		if t.Unit[r] != model.NoIndex {
			nodes[gr.unitBase+t.Unit[r]] = true
		}
	}
	return func(a unitAbsence) bool {
		if k := gr.Kinds[a.node]; a.files != nil && (k == KindUnit || k == KindCallable) { // absent only through these files: a read of others is whole
			for _, r := range a.files {
				if nodes[gr.fileBase+r] {
					return true
				}
			}
			return false
		}
		return nodes[a.node]
	}
}

// structureID is a structure node's id: "fr:<file row>", "u:<unit>", "md:<module row>", "gen:0".
func (gr *Graph) structureID(n uint32) string {
	switch gr.Kinds[n] {
	case KindGeneration:
		return "gen:0"
	case KindFile:
		return fmt.Sprintf("fr:%d", n-gr.fileBase)
	case KindUnit:
		return fmt.Sprintf("u:%d", n-gr.unitBase)
	default:
		return fmt.Sprintf("md:%d", n-gr.moduleBase)
	}
}

// structureOf is the structure node an id's prefix and number name.
func (gr *Graph) structureOf(prefix string, i uint32) (uint32, bool) {
	base, end := uint32(0), uint32(0)
	switch prefix {
	case "fr":
		base, end = gr.fileBase, gr.unitBase
	case "u":
		base, end = gr.unitBase, gr.moduleBase
	case "md":
		base, end = gr.moduleBase, gr.genNode
	case "gen":
		base, end = gr.genNode, gr.genNode+1
	default:
		return 0, false
	}
	if i >= end-base {
		return 0, false
	}
	return base + i, true
}

// unitName is build unit u's import path with its configuration and variant as stored ("example.com/m/a
// [linux/amd64,prod]"): a language's own run unit names may leave its default variant out; the reader names none.
func (gr *Graph) unitName(u uint32) (string, error) {
	p, cfg, err := gr.g.UnitName(u)
	if err != nil {
		return "", err
	}
	m := &gr.g.Manifest
	if int(u) >= len(m.Units.Variant) || int(m.Units.Variant[u]) >= m.Strings.Len() {
		return "", fmt.Errorf("memgraph: unit %d names no variant", u)
	}
	if v := m.Strings.At(m.Units.Variant[u]); v != "" {
		cfg = strings.TrimPrefix(cfg+","+v, ",")
	}
	if cfg != "" {
		p += " [" + cfg + "]"
	}
	return p, nil
}

// structureName is a structure node's Section name: a file's path, a unit's import path and configuration, a
// module's name and version, the generation's project, repository and commit ("project/repository@commit").
func (gr *Graph) structureName(n uint32) (name, file string, err error) {
	m := &gr.g.Manifest
	switch gr.Kinds[n] {
	case KindGeneration:
		p := gr.g.Pointer
		return p.Project + "/" + p.Repository + "@" + p.Commit, "", nil
	case KindFile:
		p := m.Files.Strings.At(m.Files.Path[n-gr.fileBase])
		return p, p, nil
	case KindUnit:
		name, err := gr.unitName(n - gr.unitBase)
		return name, "", err
	default:
		r := n - gr.moduleBase
		name := m.Strings.At(m.Modules.Name[r])
		if v := m.Modules.Version[r]; v != model.NoStr {
			name += "@" + m.Strings.At(v)
		}
		return name, "", nil
	}
}
