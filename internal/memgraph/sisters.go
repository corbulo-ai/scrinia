package memgraph

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Sister tables: the rights of groups and those of projects, two kinds of token, each in a table of its own with nearly the same columns, and each
// with its own code that reads it. What one reader asks and the other doesn't is meant, or was forgotten once.
//
// Two tables are sisters when what they share says more than what they differ in. A column says the more, the fewer tables have it: -log of the
// part of all tables that do. So a key and a date that every table has say nothing, and two tables that share no more than a project aren't
// sisters. One of the columns that they share refers to the same table in both.

// sisterTable is a table of the question.
type sisterTable struct {
	node    uint32
	name    string
	columns map[string]uint32
	reads   []uint32
}

// sisterPair are two sisters, and by how much what they share says more than what they differ in.
type sisterPair struct {
	a, b int
	by   float64
}

// SisterTables answers query.SisterTablesAnswer.
func (r *reader) SisterTables(context.Context) (*query.SisterTablesAnswer, error) {
	gr := r.gr
	ans := &query.SisterTablesAnswer{}
	if gr.persist.rec == nil {
		return ans, nil
	}
	s := &sisters{gr: gr, coll: map[uint32]uint32{}, refs: map[uint32]map[uint32]bool{}, near: map[uint32]map[uint32][]uint32{}, beside: map[uint32]map[uint32]bool{}}
	tables := s.read()
	s.readKeys()
	having := map[string]int{}
	for _, t := range tables {
		for c := range t.columns {
			having[c]++
		}
	}
	pairs := s.pairs(tables, having)
	likeness := map[[2]int]float64{}
	for _, p := range pairs {
		likeness[[2]int{p.a, p.b}] = p.by
	}
	type scored struct {
		row query.SisterTables
		by  float64
		own int // 0: one of the conditions is on another table, on what the row belongs to
	}
	var rows []scored
	for _, g := range groupsOf(pairs) {
		ans.Groups++
		row := query.SisterTables{}
		var read []*sisterTable
		for _, i := range g {
			if len(tables[i].reads) == 0 {
				row.Unread = append(row.Unread, tables[i].name)
			} else {
				read = append(read, tables[i])
			}
		}
		if len(read) < 2 {
			ans.Unread++
			continue
		}
		var other bool
		if row.Tables, other = s.differences(read); row.Tables == nil {
			continue
		}
		for _, c := range slices.Sorted(maps.Keys(read[0].columns)) {
			if !slices.ContainsFunc(read, func(t *sisterTable) bool { _, has := t.columns[c]; return !has }) && 2*having[c] <= len(tables) {
				row.Shared = append(row.Shared, c)
			}
		}
		slices.SortStableFunc(row.Shared, func(c, d string) int { return cmp.Compare(having[c], having[d]) })
		by, n := 0.0, 0.0
		for i, a := range g {
			for _, b := range g[i+1:] {
				by, n = by+likeness[[2]int{a, b}], n+1
			}
		}
		x := scored{row, by / n, 1}
		if other {
			x.own = 0
		}
		rows = append(rows, x)
	}
	slices.SortFunc(rows, func(a, b scored) int {
		return cmp.Or(cmp.Compare(a.own, b.own), cmp.Compare(b.by, a.by), cmp.Compare(a.row.Tables[0].Name, b.row.Tables[0].Name))
	})
	for _, r := range rows {
		ans.Rows = append(ans.Rows, r.row)
	}
	return ans, nil
}

// pairs are the sisters among tables, those most alike first.
func (s *sisters) pairs(tables []*sisterTable, having map[string]int) []sisterPair {
	referring := map[string][]int{} // column → the tables in which it refers to another
	for i, t := range tables {
		for c, n := range t.columns {
			if len(s.refs[n]) > 0 {
				referring[c] = append(referring[c], i)
			}
		}
	}
	weight := func(c string) float64 { return math.Log(float64(len(tables)) / float64(having[c])) }
	done := map[[2]int]bool{}
	var out []sisterPair
	for _, c := range slices.Sorted(maps.Keys(referring)) {
		for i, a := range referring[c] {
			for _, b := range referring[c][i+1:] {
				x, y := tables[a], tables[b]
				if done[[2]int{a, b}] || !s.same(x.columns[c], y.columns[c]) {
					continue
				}
				done[[2]int{a, b}] = true
				by := 0.0
				for _, c := range slices.Sorted(maps.Keys(x.columns)) {
					if _, both := y.columns[c]; both {
						by += weight(c)
					} else {
						by -= weight(c)
					}
				}
				for _, c := range slices.Sorted(maps.Keys(y.columns)) {
					if _, both := x.columns[c]; !both {
						by -= weight(c)
					}
				}
				if by > 0 {
					out = append(out, sisterPair{a, b, by})
				}
			}
		}
	}
	slices.SortFunc(out, func(p, q sisterPair) int {
		return cmp.Or(cmp.Compare(q.by, p.by), cmp.Compare(p.a, q.a), cmp.Compare(p.b, q.b))
	})
	return out
}

// groupsOf puts sisters together, those most alike first: each of a group is a sister of each other one. So a chain of tables, each a little
// different from the one before it, doesn't become one group.
func groupsOf(pairs []sisterPair) [][]int {
	are := map[[2]int]bool{}
	for _, p := range pairs {
		are[[2]int{p.a, p.b}] = true
	}
	in, groups := map[int]int{}, map[int][]int{}
	of := func(i int) []int {
		if _, ok := in[i]; !ok {
			in[i], groups[i] = i, []int{i}
		}
		return groups[in[i]]
	}
	for _, p := range pairs {
		a, b := of(p.a), of(p.b)
		if in[p.a] == in[p.b] {
			continue
		}
		all := true
		for _, x := range a {
			for _, y := range b {
				all = all && are[[2]int{min(x, y), max(x, y)}]
			}
		}
		if !all {
			continue
		}
		into, from := in[p.a], in[p.b]
		groups[into] = append(groups[into], b...)
		for _, y := range b {
			in[y] = into
		}
		delete(groups, from)
	}
	var out [][]int
	for _, k := range slices.Sorted(maps.Keys(groups)) {
		if g := groups[k]; len(g) > 1 {
			slices.Sort(g)
			out = append(out, g)
		}
	}
	return out
}

// differences are the tables of a group with the conditions that some of them are read with and others aren't: on another table (other: there is
// one), or on a column that both have. nil: there are none. A key, a column that refers to one of the tables, and one of the table itself that
// refers to another only say which rows are meant.
func (s *sisters) differences(group []*sisterTable) (out []query.SisterTable, other bool) {
	gr := s.gr
	nodes := map[uint32]bool{}
	for _, t := range group {
		nodes[t.node] = true
	}
	// a condition by its column, one of the table itself by the column's name alone
	asked := make([]map[string][]uint32, len(group))
	beside := make([]map[string]bool, len(group))
	every := map[string]bool{}
	named := func(t *sisterTable, c uint32) string {
		if s.coll[c] != t.node {
			return gr.persistName(c)
		}
		f, _ := gr.persistField(c)
		return gr.persist.rec.Strings.At(gr.persist.rec.FieldName[f])
	}
	for i, t := range group {
		asked[i], beside[i] = map[string][]uint32{}, map[string]bool{}
		for c, calls := range s.comparedBy(t) {
			f, _ := gr.persistField(c)
			if s.keys[f] || s.coll[c] == t.node && len(s.refs[c]) > 0 || s.coll[c] != t.node && nodes[s.coll[c]] || refersToAny(s.refs[c], nodes) {
				continue
			}
			name := named(t, c)
			if s.coll[c] == t.node && t.columns[name] == 0 {
				continue // no column of the schema
			}
			asked[i][name], every[name] = calls, true
		}
		for c := range s.comparedBeside(t) {
			beside[i][named(t, c)] = true
		}
	}
	lacks := func(i int, c string) bool {
		if beside[i][c] {
			return false
		}
		if strings.Contains(c, ".") {
			return true
		}
		_, has := group[i].columns[c]
		return has
	}
	for i, t := range group {
		x := query.SisterTable{Name: t.name, Reads: len(t.reads)}
		for _, c := range slices.Sorted(maps.Keys(t.columns)) {
			if slices.ContainsFunc(group, func(o *sisterTable) bool { _, has := o.columns[c]; return !has }) {
				x.Only = append(x.Only, c)
			}
		}
		for _, c := range slices.Sorted(maps.Keys(every)) {
			if calls := asked[i][c]; len(calls) > 0 {
				differ := false
				for j := range group {
					differ = differ || lacks(j, c)
				}
				if differ {
					a := query.SisterAsk{Column: c}
					for _, v := range calls {
						a.Calls = append(a.Calls, gr.handle(v).String())
					}
					x.Asks = append(x.Asks, a)
					other = other || strings.Contains(c, ".")
				}
			} else if lacks(i, c) {
				x.Lacks = append(x.Lacks, c)
			}
		}
		out = append(out, x)
	}
	if !slices.ContainsFunc(out, func(t query.SisterTable) bool { return len(t.Asks) > 0 }) {
		return nil, false
	}
	return out, other
}

func refersToAny(to, nodes map[uint32]bool) bool {
	for t := range to {
		if nodes[t] {
			return true
		}
	}
	return false
}

// sisters is one run of the question.
type sisters struct {
	gr     *Graph
	keys   map[uint32]bool            // field rows of the record that are a table's key, or are referred to as one: they say which row, not what it must be
	coll   map[uint32]uint32          // column → its table
	refs   map[uint32]map[uint32]bool // column → the tables it refers to
	near   map[uint32]map[uint32][]uint32
	beside map[uint32]map[uint32]bool
}

// read is the tables with their columns and the store calls that read them, by name. Of a table that the schema declares, a column that only a store
// call names is left out.
func (s *sisters) read() []*sisterTable {
	gr, p := s.gr, s.gr.persist.rec
	var out []*sisterTable
	for n, k := range gr.Kinds {
		if k != KindCollection {
			continue
		}
		r, _ := gr.persistColl(uint32(n))
		if p.CollFlags[r]&(model.CollectionDropped|model.CollectionView) != 0 {
			continue
		}
		t := &sisterTable{node: uint32(n), name: gr.persistName(uint32(n)), columns: map[string]uint32{}}
		gr.Fwd.Edges(t.node, FamCollField, func(e uint32) {
			c := gr.Fwd.To[e]
			s.coll[c] = t.node
			f, _ := gr.persistField(c)
			if p.FieldFlags[f]&model.FieldDropped != 0 || p.FieldFlags[f]&model.FieldUndeclared != 0 && p.CollFlags[r]&model.CollectionUndeclared == 0 {
				return
			}
			name := p.Strings.At(p.FieldName[f])
			if strings.ContainsAny(name, " (") {
				return // stands for columns that aren't known
			}
			t.columns[name] = c
		})
		gr.Rev.Edges(t.node, FamStoreTouch, func(e uint32) {
			if v := gr.Rev.To[e]; gr.Rev.Aux[e]&(1<<uint32(model.StoreModeRead)) != 0 && !gr.testCode(gr.Owner[v]) && !slices.Contains(t.reads, v) {
				t.reads = append(t.reads, v)
			}
		})
		out = append(out, t)
	}
	for _, t := range out {
		for _, c := range t.columns {
			s.refs[c] = map[uint32]bool{}
			gr.Fwd.Edges(c, FamStoreRef, func(e uint32) { s.refs[c][s.coll[gr.Fwd.To[e]]] = true })
		}
	}
	slices.SortFunc(out, func(a, b *sisterTable) int { return cmp.Compare(a.name, b.name) })
	return out
}

func (s *sisters) readKeys() {
	p := s.gr.persist.rec
	s.keys = map[uint32]bool{}
	for c, k := range p.ConsKind {
		of := p.ConsFields[c]
		if k == model.ConstraintKindReference {
			of = p.ConsRefs[c]
		} else if k != model.ConstraintKindKey || of.N > 1 { // (user_id, project_id, access_level) is what a right consists of
			continue
		}
		for _, f := range p.ConsField[of.Off : of.Off+of.N] {
			s.keys[f] = true
		}
	}
}

// same reports whether columns a and b refer to one table.
func (s *sisters) same(a, b uint32) bool {
	for t := range s.refs[a] {
		if s.refs[b][t] {
			return true
		}
	}
	return false
}

// comparedBy are the columns that reads of t compare with a value, each with those reads. What a join compares is another column, no value.
func (s *sisters) comparedBy(t *sisterTable) map[uint32][]uint32 {
	if got := s.near[t.node]; got != nil {
		return got
	}
	out := map[uint32][]uint32{}
	for _, v := range t.reads {
		s.compares(v, func(c uint32) {
			if !slices.Contains(out[c], v) {
				out[c] = append(out[c], v)
			}
		})
	}
	s.near[t.node] = out
	return out
}

func (s *sisters) compares(v uint32, found func(c uint32)) {
	gr := s.gr
	tables := map[uint32]bool{}
	gr.Fwd.Edges(v, FamStoreTouch, func(e uint32) { tables[gr.Fwd.To[e]] = true })
	gr.Fwd.Edges(v, FamStoreUse, func(e uint32) {
		c, aux := gr.Fwd.To[e], gr.Fwd.Aux[e]
		if aux&(1<<uint32(model.StoreRoleKey)|1<<uint32(model.StoreRoleFilter)) == 0 || model.StoreValueKind(aux>>12&0xff) == model.StoreValueField {
			return
		}
		if aux&(1<<uint32(model.StoreRoleKey)) == 0 {
			for t := range s.refs[c] {
				if t != s.coll[c] && tables[t] {
					return // it joins the two
				}
			}
		}
		found(c)
	})
}

// comparedBeside are the columns that are compared with a value in the functions that read t: in the read itself, or in one before or after it.
func (s *sisters) comparedBeside(t *sisterTable) map[uint32]bool {
	if got := s.beside[t.node]; got != nil {
		return got
	}
	out, seen := map[uint32]bool{}, map[uint32]bool{}
	for _, v := range t.reads {
		c := s.gr.Owner[v]
		if c == model.NoIndex || seen[c] {
			continue
		}
		seen[c] = true
		if f := s.gr.fns[c]; f != nil && !f.absent {
			for i, k := range f.b.Ops.Kind {
				if k == model.OpCall {
					s.compares(f.value(uint32(i)), func(c uint32) { out[c] = true })
				}
			}
		}
	}
	s.beside[t.node] = out
	return out
}
