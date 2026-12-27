package store

import "github.com/corbulo-ai/scrinia/internal/model"

// EntryPortion is one part's entries (primitive W1): each wiring item of its functions that registers a handler the
// outside world invokes — a route, a served handler, a keyed registration — with its route, and each callable the
// language's runner calls (the program's entry point, a package initialiser, a test), sorted by path (an absent
// path first), method, file, row and item. The item is the entry: it exists whether or not its handler
// resolves. Callable is the handler's declaration where the item names one known callable; zero otherwise (the
// handler is continued by hops from the item's Handler set, or the item is Open: Compl and Reason say which).
type EntryPortion struct {
	Entry     []model.EntryKind // how the outside world invokes it: an HTTP route, a registration's kind, the language runner's (main, init, a test)
	Runs      []model.EntryRuns // whether its activations may run at once
	Method    []model.RequestMethod
	Path      []model.StrIx // the item's path; NoStr when it is no constant at the registration
	Callable  []model.KeyHash
	Compl     []model.Completeness
	Reason    []model.Reason
	Framework []model.FrameworkID // the rule's catalogue package
	Rule      []uint32            // the rule's number in it
	// Basis is the evidence the row rests on: BasisCatalogue for a registration a catalogue rule types, BasisTyped
	// for a callable the language's runner calls, BasisConvention for an entry by implementation (catalog.EntryInterface;
	// Item is NoIndex, Row NoIndex when no body states it: File is the interface's), BasisNameHeuristic for a guess by
	// a declared name (a lead, never exact: catalog.NameRule; Item is NoIndex). A consumer states the bases it accepts.
	Basis   []model.Basis
	File    []uint32 // the registering function's file: its ordinal in the unit
	Row     []uint32 `none:"index"` // the registering body's row in the file (the key of its sections); NoIndex when no body states the entry
	Item    []uint32 // the item's row in the body's AcrossWiring
	Strings model.Strings
}

// EntryTable is every entry of the generation (in the manifest): the parts' entry portions merged by path, method
// and unit, each row with its unit, its part and the class of the registering function's file.
type EntryTable struct {
	Entry     []model.EntryKind // how the outside world invokes it: an HTTP route, a registration's kind, the language runner's (main, init, a test)
	Runs      []model.EntryRuns // whether its activations may run at once
	Method    []model.RequestMethod
	Path      []model.StrIx
	Callable  []model.KeyHash
	Compl     []model.Completeness
	Reason    []model.Reason
	Framework []model.FrameworkID // the rule's catalogue package
	Rule      []uint32            // the rule's number in it
	Basis     []model.Basis       // the evidence the row rests on (EntryPortion.Basis)
	Unit      []uint32
	Part      []uint32 // row of PartTable
	File      []uint32
	Row       []uint32
	Item      []uint32
	Class     []model.CodeClass // the registering function's file class (test, generated, vendored, …)
	Strings   model.Strings
}

// Len is the portion's rows, or an error when its columns differ or a row names no file's string.
func (p *EntryPortion) Len() (int, error) {
	n := len(p.Entry)
	if len(p.Runs) != n || len(p.Method) != n || len(p.Path) != n || len(p.Callable) != n || len(p.Compl) != n || len(p.Reason) != n ||
		len(p.Framework) != n || len(p.Rule) != n || len(p.Basis) != n || len(p.File) != n || len(p.Row) != n || len(p.Item) != n {
		return 0, corrupt("entry portion columns differ")
	}
	for _, s := range p.Path {
		if s != model.NoStr && int(s) >= p.Strings.Len() {
			return 0, corrupt("an entry names a path past its strings")
		}
	}
	return n, nil
}

// path is row i's path; ok false when it has none.
func (p *EntryPortion) path(i int) (string, bool) {
	if p.Path[i] == model.NoStr {
		return "", false
	}
	return p.Strings.At(p.Path[i]), true
}

// entryTable merges the parts' entry portions by path (an absent path first), method, then unit, part and the
// portion's own order (a bounded merge): entries[unit][part] is a part's portion, nil when it has none.
func entryTable(recs []published, partBase []uint32, entries [][]*EntryPortion, t *EntryTable) error {
	type run struct {
		p          *EntryPortion
		unit, part int
	}
	var runs []run
	var lens []int
	for ui := range entries {
		for k, p := range entries[ui] {
			if p == nil {
				continue
			}
			n, err := p.Len()
			if err != nil {
				return err
			}
			runs, lens = append(runs, run{p: p, unit: ui, part: k}), append(lens, n)
		}
	}
	var ferr error
	fail := func(err error) {
		if err != nil && ferr == nil {
			ferr = err
		}
	}
	in := model.NewInterner(&t.Strings)
	merge(lens, func(a, b cursor) bool {
		pa, pb := runs[a.run].p, runs[b.run].p
		sa, oka := pa.path(a.row)
		sb, okb := pb.path(b.row)
		switch {
		case oka != okb:
			return !oka
		case sa != sb:
			return sa < sb
		case pa.Method[a.row] != pb.Method[b.row]:
			return pa.Method[a.row] < pb.Method[b.row]
		case a.run != b.run:
			return a.run < b.run
		}
		return a.row < b.row
	}, func(c cursor) {
		r := runs[c.run]
		p, i := r.p, c.row
		path := model.NoStr
		if s, ok := p.path(i); ok {
			path = in.Intern(s)
		}
		files := &recs[r.unit].Rec.Files
		if int(p.File[i]) >= len(files.Class) {
			fail(corrupt("an entry of unit %d names file %d of %d", r.unit, p.File[i], len(files.Class)))
			return
		}
		unit, err := u32(r.unit, "units")
		fail(err)
		part, err := u32(r.part, "parts")
		fail(err)
		t.Entry, t.Runs = append(t.Entry, p.Entry[i]), append(t.Runs, p.Runs[i])
		t.Method, t.Path = append(t.Method, p.Method[i]), append(t.Path, path)
		t.Callable, t.Compl, t.Reason = append(t.Callable, p.Callable[i]), append(t.Compl, p.Compl[i]), append(t.Reason, p.Reason[i])
		t.Framework, t.Rule, t.Basis = append(t.Framework, p.Framework[i]), append(t.Rule, p.Rule[i]), append(t.Basis, p.Basis[i])
		t.Unit, t.Part = append(t.Unit, unit), append(t.Part, partBase[r.unit]+part)
		t.File, t.Row, t.Item = append(t.File, p.File[i]), append(t.Row, p.Row[i]), append(t.Item, p.Item[i])
		t.Class = append(t.Class, files.Class[p.File[i]])
	})
	return ferr
}
