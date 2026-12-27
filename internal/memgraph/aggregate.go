package memgraph

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// aggregate(unit summaries) ("Stored aggregate exposure"): one stored
// per-unit table of the units' aggregate portions (gr.aggs, held at load) answered as a Section, never a table. Each
// stored row is a group node made by the one group implementation (addGroups): its columns are attributes, the sites
// the row stores are its member edges (EffectSites, EdgeSites, KeyReads, the callables of TestShapes and
// FunctionMetrics, the field declarations of TagKeys), its unit its keyed-by edge, and its count the sites the row
// counts as stored. Fold adds one generation group per row key (the row's key columns without its unit), its member
// edges the unit groups of that key and its columns theirs summed: the same groups a group over a find of the same
// sites makes. Nothing is counted again from the held graph.
//
// A unit whose aggregate portion is absent has no rows: an absent break at its unit node, never an error and never
// a zero; the absences of the units read (absentBreaks) are carried as a find over them carries them. A stored site
// whose callable's facts are absent is no member: an absent break at its unit, the count still the stored one.

// The attributes of an aggregate's groups, each a stored column (group-only: no held node carries one).
const (
	aggAttrTable = "table" // the table the group reads
)

func init() {
	none := func(*Graph, uint32) (uint32, bool) { return 0, false }
	noKeys := func(*Graph, uint32, func(string)) {}
	noEach := func(*Graph, uint32, func(uint32)) {}
	group := kinds(KindGroup)
	key := func(name string) *heldAttr { return &heldAttr{Name: name, Carriers: group, Keys: noKeys} }
	num := func(name string) *heldAttr { return &heldAttr{Name: name, Carriers: group, Num: none} }
	registerAttrs(key(aggAttrTable),
		&heldAttr{Name: "codeClass", Carriers: group, Vocab: enumVocab(model.CodeClassValues()), Each: noEach,
			Valid: func(v uint32) bool { return model.CodeClass(v).Valid() }},
		key("fileLanguage"), num("files"), num("fileLines"), num("fileNonBlank"),
		&heldAttr{Name: "callKind", Carriers: group, Vocab: enumVocab(model.CallCensusKindValues()), Each: noEach,
			Valid: func(v uint32) bool { return model.CallCensusKind(v).Valid() }},
		num("calls"), num("sites"),
		&heldAttr{Name: "metricKind", Carriers: group, Vocab: enumVocab(model.CallableKindValues()), Each: noEach,
			Valid: func(v uint32) bool { return model.CallableKind(v).Valid() }},
		num("metricParams"), num("metricFanOut"),
		key("target"), key("targetNode"), key("targetType"), num("exactSites"), num("dispatchSites"), num("imported"),
		&heldAttr{Name: "label", Carriers: group, Vocab: enumVocab(model.LabelKindValues()), Each: noEach,
			Valid: func(v uint32) bool { return model.LabelKind(v).Valid() }},
		key("library"), num("callables"), num("openSites"),
		&heldAttr{Name: "keyState", Carriers: group, Vocab: enumVocab(model.KeyStateValues()), Each: noEach,
			Valid: func(v uint32) bool { return model.KeyState(v).Valid() }},
		key("keyText"), key("keyParam"), key("tagText"),
		&heldAttr{Name: "testRole", Carriers: group, Vocab: enumVocab(model.CallableRoleValues()), Each: noEach,
			Valid: func(v uint32) bool { return model.CallableRole(v).Valid() }},
		num("testAsserts"), num("testDoubles"), num("testSleeps"),
		num("unitExported"), num("unitTestFiles"), num("unitTestFilesWithoutCase"), num("unitTestCases"),
	)
}

// Aggregate is aggregate(unit summaries) (query.Reader.Aggregate).
func (r *reader) Aggregate(ctx context.Context, a query.AggregateSpec) (*query.Section, error) {
	return r.gr.aggregate(ctx, a)
}

// aggCol is one column of a row: a key column (its text: part of the row's key) or a numeric column (summed by the
// fold).
type aggCol struct {
	name  string
	text  string
	num   uint64
	isNum bool
}

// aggRow is one stored row of unit u: its key and numeric columns, the sites it stores (member nodes; absent: some
// stored site's callable has absent facts), and the sites it counts (count; nil: one row counting no one thing).
type aggRow struct {
	u  uint32
	to []uint32 // a unit edge row: the repository unit node it reaches (none for a dispatch or fallback node)
	// unpublished: a unit edge row reaching a repository unit the generation does not publish (its target unknown)
	unpublished bool
	cols        []aggCol
	members     []uint32
	absent      bool
	count       *uint64
}

func keyCol(name, text string) aggCol     { return aggCol{name: name, text: text} }
func numCol(name string, v uint64) aggCol { return aggCol{name: name, num: v, isNum: true} }
func counted(n uint64) *uint64            { return &n }

// keyText is the row's key as shown: its non-empty key columns' texts ("total" for a row of none: the unit's fixed
// counts); keyID the key itself, every key column's text in column order.
func (r *aggRow) keyText() string {
	var parts []string
	for _, c := range r.cols {
		if !c.isNum && c.text != "" {
			parts = append(parts, c.text)
		}
	}
	if len(parts) == 0 {
		return "total"
	}
	return strings.Join(parts, " ")
}

func (r *aggRow) keyID() string {
	var parts []string
	for _, c := range r.cols {
		if !c.isNum {
			parts = append(parts, c.name+"="+c.text)
		}
	}
	return strings.Join(parts, "\x00")
}

func (gr *Graph) aggregate(ctx context.Context, a query.AggregateSpec) (*query.Section, error) {
	if err := a.Check(); err != nil {
		return nil, err
	}
	var units []uint32
	if a.UnitNode != "" {
		n, err := gr.nodeOfHandle(a.UnitNode)
		if err != nil {
			return nil, err
		}
		if gr.Kinds[n] != KindUnit {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("aggregate: %s is no unit", gr.NodeID(n)))
		}
		units = []uint32{n - gr.unitBase}
	}
	for u, p := range gr.unitPaths {
		if a.UnitNode == "" && (a.Unit == "" || p == a.Unit) {
			units = append(units, uint32(u))
		}
	}
	if a.Unit != "" && len(units) == 0 {
		return nil, query.Refuse(query.UnknownSubject, fmt.Errorf("aggregate: no unit of package %q", a.Unit))
	}
	spec, err := json.Marshal(a)
	if err != nil {
		return nil, fmt.Errorf("memgraph: encoding an aggregate spec: %w", err)
	}
	sum := sha256.Sum256([]byte(string(query.AskAggregate) + "\x00" + string(spec)))
	out := &query.Section{Query: query.Query{Ask: query.AskAggregate, Name: string(query.AskAggregate), Hash: hex.EncodeToString(sum[:]),
		Starts: []string{}, Generation: gr.g.Pointer.Manifest, Filters: query.Filters{NodeKinds: []query.NodeKind{}, EdgeKinds: []string{}},
		Aggregate: &a}, Nodes: []query.Node{}, Edges: []query.Edge{}, Result: []string{}, Breaks: []query.Break{}, Frontier: []query.Frontier{}}

	// the absences of the units read, as a find over them carries them
	var only func(unitAbsence) bool
	if a.Unit != "" || a.UnitNode != "" {
		scope := map[uint32]bool{gr.genNode: true}
		files := &gr.g.Manifest.Files
		for _, u := range units {
			scope[gr.unitBase+u] = true
		}
		for r, u := range files.Unit {
			if u != model.NoIndex && scope[gr.unitBase+u] {
				scope[gr.fileBase+uint32(r)] = true
			}
		}
		only = func(x unitAbsence) bool { return scope[x.node] }
	}
	broken := map[uint32]bool{}
	brk := func(b ResBreak) {
		if !broken[b.At] {
			broken[b.At] = true
			out.Breaks = append(out.Breaks, gr.sectionBreak(b))
		}
	}
	for _, b := range gr.absentBreaks(only) {
		brk(b)
	}
	var rows []*aggRow
	for _, u := range units {
		un := gr.unitBase + u
		p := gr.aggs[u]
		if p == nil {
			brk(ResBreak{At: un, Kind: "absent", Reason: absentOr(gr.aggWhy[u]), Detail: "absent: the unit's aggregate portion",
				Paths: 1, Far: un, NoneStored: true})
			continue
		}
		rs, err := gr.aggRows(a.Table, u, p)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			if r.unpublished {
				brk(ResBreak{At: un, Kind: "absent", Reason: model.ReasonInternalFailure, Paths: 1, Far: un, NoneStored: true,
					Detail: "absent: a unit edge row of the unit reaches a repository unit the generation does not publish"})
			}
			if r.absent {
				brk(ResBreak{At: un, Kind: "absent", Reason: model.ReasonInternalFailure, Paths: 1, Far: un, NoneStored: true,
					Detail: "absent: a stored site of the unit's " + a.Table + " rows is in a callable whose facts are absent: the row's members are fewer than its count"})
			}
		}
		rows = append(rows, rs...)
	}
	out.Complete = len(out.Breaks) == 0

	// the member nodes and the nodes a break stands at, placed once
	have := map[uint32]bool{}
	place := func(n uint32) error {
		if have[n] {
			return nil
		}
		have[n] = true
		nd, err := gr.place(ctx, n)
		if err != nil {
			return err
		}
		nd.Attrs = gr.sortedAttrs(nd.Attrs)
		out.Nodes = append(out.Nodes, nd)
		return nil
	}
	for _, r := range rows {
		for _, m := range r.members {
			if err := place(m); err != nil {
				return nil, err
			}
		}
	}
	for n := range broken {
		if err := place(n); err != nil {
			return nil, err
		}
	}
	unitNames := map[uint32]string{}
	groups := make([]*grouping, len(rows))
	for i, r := range rows {
		un := gr.unitBase + r.u
		if _, ok := unitNames[un]; !ok {
			nd, err := gr.placed(ctx, un)
			if err != nil {
				return nil, err
			}
			unitNames[un] = nd.Name
		}
		gp := &grouping{key: groupKey{text: unitNames[un] + " " + r.keyText(), node: un, hasNode: true}, count: r.count,
			noCount: r.count == nil, attrs: append(aggAttrs(r.cols), query.Attr{Name: aggAttrTable, Value: a.Table}), to: r.to}
		for _, m := range r.members {
			gp.members = append(gp.members, gr.NodeID(m))
		}
		groups[i] = gp
	}
	if err := gr.addGroups(ctx, out, a.Table, 1, groups); err != nil {
		return nil, err
	}
	if a.Fold {
		folds, err := foldRows(a.Table, rows, out.Result)
		if err != nil {
			return nil, err
		}
		units := len(out.Result)
		if err := gr.addGroups(ctx, out, a.Table+" -fold", 2, folds); err != nil {
			return nil, err
		}
		if a.Totals {
			out.Result = out.Result[units:]
		}
	}
	query.Order(out)
	return out, nil
}

// foldRows are the generation groups of rows (whose unit groups are ids, in row order): one per row key, its members
// the unit groups of that key, its numeric columns and count their sums; ordered by count, descending (a table
// counting no one thing: by key), then by key.
func foldRows(table string, rows []*aggRow, ids []string) ([]*grouping, error) {
	byKey := map[string]*grouping{}
	var keyOrder []string
	sums := map[string][]aggCol{}
	for i, r := range rows {
		k := r.keyID()
		gp := byKey[k]
		if gp == nil {
			gp = &grouping{key: groupKey{id: k, text: r.keyText()}, noCount: r.count == nil}
			if !gp.noCount {
				gp.count = counted(0)
			}
			byKey[k] = gp
			keyOrder = append(keyOrder, k)
			sums[k] = slices.Clone(r.cols)
		} else {
			for c := range r.cols {
				if r.cols[c].name != sums[k][c].name {
					return nil, fmt.Errorf("memgraph: aggregate %s: rows of key %q have columns %s and %s", table, k, r.cols[c].name, sums[k][c].name)
				}
				sums[k][c].num += r.cols[c].num
			}
		}
		if r.count != nil {
			*gp.count += *r.count
		}
		gp.members = append(gp.members, ids[i])
	}
	out := make([]*grouping, 0, len(keyOrder))
	for _, k := range keyOrder {
		gp := byKey[k]
		gp.attrs = append(aggAttrs(sums[k]), query.Attr{Name: aggAttrTable, Value: table})
		out = append(out, gp)
	}
	slices.SortFunc(out, func(a, b *grouping) int {
		if a.count != nil && b.count != nil {
			if c := cmp.Compare(*b.count, *a.count); c != 0 {
				return c
			}
		}
		return cmp.Or(cmp.Compare(a.key.text, b.key.text), cmp.Compare(a.key.id, b.key.id))
	})
	return out, nil
}

// aggAttrs are columns as group attributes.
func aggAttrs(cols []aggCol) []query.Attr {
	out := make([]query.Attr, 0, len(cols))
	for _, c := range cols {
		v := c.text
		if c.isNum {
			v = strconv.FormatUint(c.num, 10)
		}
		out = append(out, query.Attr{Name: c.name, Value: v})
	}
	return out
}
