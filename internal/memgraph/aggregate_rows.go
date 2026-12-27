package memgraph

import (
	"encoding/hex"
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// aggRows are table's stored rows of unit u's aggregate portion p, in stored order.
func (gr *Graph) aggRows(table string, u uint32, p *model.AggregatePortion) ([]*aggRow, error) {
	str := func(i model.StrIx) (string, error) {
		if i == model.NoStr {
			return "", nil
		}
		if int(i) >= p.Strings.Len() {
			return "", fmt.Errorf("memgraph: unit %d's aggregate portion names string %d of %d", u, i, p.Strings.Len())
		}
		return p.Strings.At(i), nil
	}
	cls := func(c model.CodeClass) aggCol { return keyCol("codeClass", c.String()) }
	// a row's language by its name in the generation's language table, as the held language attribute names a
	// file's ("" where no language or format claims the files)
	lang := func(l model.LanguageID) aggCol { return keyCol("fileLanguage", gr.langNames[l]) }
	var out []*aggRow
	switch table {
	case query.AggFiles:
		t := &p.Files
		for i := range t.Lang {
			out = append(out, &aggRow{u: u, count: counted(t.Files[i]), cols: []aggCol{lang(t.Lang[i]), cls(t.Class[i]),
				numCol("files", t.Files[i]), numCol("fileLines", t.Lines[i]), numCol("fileNonBlank", t.NonBlank[i])}})
		}
	case query.AggCalls:
		t := &p.Calls
		for i := range t.Lang {
			out = append(out, &aggRow{u: u, count: counted(t.Sites[i]), cols: []aggCol{lang(t.Lang[i]), cls(t.Class[i]), keyCol("callKind", t.Kind[i].String()),
				numCol("calls", t.Calls[i]), numCol("sites", t.Sites[i])}})
		}
	case query.AggMetrics:
		t := &p.Metrics
		for i := range t.Class {
			r := &aggRow{u: u, count: counted(1), cols: []aggCol{cls(t.Class[i]), keyCol("metricKind", t.Kind[i].String()),
				numCol("metricParams", uint64(t.Params[i])), numCol("metricFanOut", uint64(t.FanOut[i]))}}
			if err := gr.aggCallable(r, uint32(i)); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
	case query.AggEdges:
		t := &p.Edges
		for i := range t.Class {
			if int(t.Target[i]) >= len(p.Units.Path) {
				return nil, fmt.Errorf("memgraph: unit %d's unit edge row %d names unit row %d of %d", u, i, t.Target[i], len(p.Units.Path))
			}
			path, err := str(p.Units.Path[t.Target[i]])
			if err != nil {
				return nil, err
			}
			variant, err := str(p.Units.Variant[t.Target[i]])
			if err != nil {
				return nil, err
			}
			typ, err := str(t.NodeType[i])
			if err != nil {
				return nil, err
			}
			node := ""
			if t.Node[i] != (model.KeyHash{}) {
				node = hex.EncodeToString(t.Node[i][:])
			}
			// the row names its target as a unit is named: the import path, never the identity of a path two
			// directories declare (model.PackageID), whose directory is the index's own and holds a NUL
			target := model.PackageImportPath(path)
			if variant != "" {
				target += " [" + variant + "]"
			}
			n := uint64(t.Off[i+1] - t.Off[i])
			r := &aggRow{u: u, count: counted(n), cols: []aggCol{cls(t.Class[i]), keyCol("target", target), keyCol("targetNode", node),
				keyCol("targetType", typ), numCol("exactSites", t.Exact[i]), numCol("dispatchSites", t.Dispatch[i]),
				numCol("imported", uint64(t.Imported[i]))}}
			if t.Node[i] == (model.KeyHash{}) && p.Units.Kind[t.Target[i]] == model.LinkUnitRepo {
				config, err := str(p.Units.Config[t.Target[i]])
				if err != nil {
					return nil, err
				}
				dir, err := str(p.Units.Dir[t.Target[i]])
				if err != nil {
					return nil, err
				}
				if tu, ok := gr.unitByIdentity()[unitIdentity{model.PackageImportPath(path), config, variant, dir}]; ok {
					r.to = []uint32{gr.unitBase + tu}
				} else {
					r.unpublished = true
				}
			}
			for s := t.Off[i]; s < t.Off[i+1]; s++ {
				if err := gr.aggSite(r, p.EdgeSites.Callable[s], p.EdgeSites.Op[s]); err != nil {
					return nil, err
				}
			}
			out = append(out, r)
		}
	case query.AggEffects:
		t := &p.Effects
		for i := range t.Class {
			lib, err := str(t.Library[i])
			if err != nil {
				return nil, err
			}
			r := &aggRow{u: u, count: counted(t.Sites[i]), cols: []aggCol{cls(t.Class[i]), keyCol("label", t.Kind[i].String()),
				keyCol("library", lib), numCol("sites", t.Sites[i]), numCol("callables", t.Callables[i]), numCol("openSites", t.Open[i])}}
			for s := t.Off[i]; s < t.Off[i+1]; s++ {
				if err := gr.aggSite(r, p.EffectSites.Callable[s], p.EffectSites.Op[s]); err != nil {
					return nil, err
				}
			}
			out = append(out, r)
		}
	case query.AggUnclassified:
		t := &p.Unclassified
		for i := range t.Class {
			lib, err := str(t.Library[i])
			if err != nil {
				return nil, err
			}
			out = append(out, &aggRow{u: u, count: counted(t.Sites[i]), cols: []aggCol{cls(t.Class[i]), keyCol("library", lib),
				numCol("sites", t.Sites[i])}})
		}
	case query.AggKeyReads:
		t := &p.KeyReads
		for i := range t.Class {
			text, err := str(t.Text[i])
			if err != nil {
				return nil, err
			}
			lib, err := str(t.Library[i])
			if err != nil {
				return nil, err
			}
			param := ""
			if t.Param[i] != model.NoIndex {
				param = "param " + strconv.FormatUint(uint64(t.Param[i]), 10)
			}
			r := &aggRow{u: u, count: counted(1), cols: []aggCol{cls(t.Class[i]), keyCol("keyState", t.State[i].String()),
				keyCol("keyText", text), keyCol("keyParam", param), keyCol("library", lib), numCol("openSites", uint64(t.Open[i]))}}
			if err := gr.aggSite(r, t.Callable[i], t.Op[i]); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
	case query.AggTagKeys:
		t := &p.TagKeys
		for i := range t.Class {
			if t.TagRoleOf(i) != model.TagName {
				continue // a prefix names no variable
			}
			text, err := str(t.Key[i])
			if err != nil {
				return nil, err
			}
			r := &aggRow{u: u, count: counted(1), cols: []aggCol{cls(t.Class[i]), keyCol("tagText", text)}}
			n, ok := gr.Decls[DeclKey{Unit: u, Key: t.Field[i], Plane: KindDecl}]
			if !ok {
				return nil, fmt.Errorf("memgraph: unit %d's tag-key row %d names a field declaration the unit does not hold", u, i)
			}
			r.members = append(r.members, n)
			out = append(out, r)
		}
	case query.AggTests:
		t := &p.Tests
		for i := range t.Callable {
			r := &aggRow{u: u, count: counted(1), cols: []aggCol{keyCol("testRole", t.Role[i].String()),
				numCol("testAsserts", uint64(t.Asserts[i])), numCol("testDoubles", uint64(t.Doubles[i])), numCol("testSleeps", uint64(t.Sleeps[i]))}}
			if err := gr.aggCallable(r, t.Callable[i]); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
	case query.AggCounts:
		c := &p.Counts
		out = append(out, &aggRow{u: u, cols: []aggCol{numCol("unitExported", c.Exported), numCol("unitTestFiles", c.TestFiles),
			numCol("unitTestFilesWithoutCase", c.TestFilesWithoutCase), numCol("unitTestCases", c.TestCases)}})
	default:
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("aggregate: %q is no table", table))
	}
	return out, nil
}

// aggCallable adds the callable of unit-wide index i of row r's unit to r's members: absent when its facts are
// absent; a row naming no callable the unit holds is an index defect.
func (gr *Graph) aggCallable(r *aggRow, i uint32) error {
	c, ok := gr.callableAt[[2]uint32{r.u, i}]
	if !ok {
		return fmt.Errorf("memgraph: unit %d's aggregate row names callable %d, which the unit does not hold with a body", r.u, i)
	}
	if gr.fns[c].absent {
		r.absent = true
		return nil
	}
	r.members = append(r.members, c)
	return nil
}

// aggSite adds op op of the callable of unit-wide index i of row r's unit to r's members (aggCallable's rules; an op
// the body does not have is an index defect).
func (gr *Graph) aggSite(r *aggRow, i, op uint32) error {
	c, ok := gr.callableAt[[2]uint32{r.u, i}]
	if !ok {
		return fmt.Errorf("memgraph: unit %d's aggregate site names callable %d, which the unit does not hold with a body", r.u, i)
	}
	f := gr.fns[c]
	if f.absent {
		r.absent = true
		return nil
	}
	if op >= uint32(len(f.b.Ops.Kind)) {
		return fmt.Errorf("memgraph: unit %d's aggregate site names op %d of callable %s, which has %d", r.u, op, gr.NodeID(c), len(f.b.Ops.Kind))
	}
	r.members = append(r.members, f.value(op))
	return nil
}

// unitIdentity is what names a build unit across the generation's tables: its import path, configuration, variant
// and directory.
type unitIdentity struct{ path, config, variant, dir string }

// unitByIdentity are the published units by identity (the manifest's unit table), built once.
func (gr *Graph) unitByIdentity() map[unitIdentity]uint32 {
	gr.unitIdentOnce.Do(func() {
		m := &gr.g.Manifest
		gr.unitIdent = make(map[unitIdentity]uint32, len(m.Units.ImportPath))
		for u := range m.Units.ImportPath {
			gr.unitIdent[unitIdentity{model.PackageImportPath(m.Strings.At(m.Units.ImportPath[u])), m.Strings.At(m.Units.Config[u]),
				m.Strings.At(m.Units.Variant[u]), m.Strings.At(m.Units.Dir[u])}] = uint32(u)
		}
	})
	return gr.unitIdent
}
