package link

import (
	"context"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// censusKind is the census kind of a call row: what it reaches, from its edge kind, its creation flag and the kind
// of the unit its callee end names. A row to the opaque sink is opaque whatever its edge kind; the creation of a
// function value is no call; a static row is external when its declaration is outside the repository.
func censusKind(kind model.EdgeKind, aux uint32, dst model.LinkUnitKind) (model.CallCensusKind, error) {
	switch {
	case dst == model.LinkUnitOpaque:
		return model.CallCensusOpaque, nil
	case aux&model.AuxCreation != 0:
		return model.CallCensusCreation, nil
	case kind == model.EdgeKInterface:
		return model.CallCensusInterface, nil
	case kind == model.EdgeKFuncValue || kind == model.EdgeKFallback:
		return model.CallCensusValue, nil
	case kind == model.EdgeKStatic && (dst == model.LinkUnitLibrary || dst == model.LinkUnitMissing):
		return model.CallCensusExternal, nil
	case kind == model.EdgeKStatic && (dst == model.LinkUnitRepo || dst == model.LinkUnitFailed):
		return model.CallCensusStatic, nil
	}
	return model.CallCensusInvalid, fmt.Errorf("%w: a call row of kind %v into a unit of kind %v has no census kind", store.ErrCorrupt, kind, dst)
}

// aggregate builds the unit's aggregate portion from its own publication record and link rows: its file rows (every
// file of the unit by class) and its call census rows (every call row of its output, and the distinct call ops
// they leave, by the class of the file its calling body is in and by census kind), under its own identity. Nothing of another unit is read.
func (l *linker) aggregate() (*model.AggregatePortion, error) {
	lang := model.LanguageID(l.rec.Head.Lang)
	type fileKey struct{ class model.CodeClass }
	files := map[fileKey][3]uint64{}
	fs := &l.rec.Files
	for i, c := range fs.Class {
		v := files[fileKey{c}]
		files[fileKey{c}] = [3]uint64{v[0] + 1, v[1] + uint64(fs.Lines[i]), v[2] + uint64(fs.NonBlank[i])}
	}
	type callKey struct {
		class model.CodeClass
		kind  model.CallCensusKind
	}
	type site struct {
		callKey
		body model.KeyHash
		op   uint32
	}
	calls, sites, seen := map[callKey]uint64{}, map[callKey]uint64{}, map[site]bool{}
	c := &l.out.Calls
	for i, k := range c.Kind {
		if !callKinds[k] {
			continue // a library's call by reflection (registeredMethods): the census counts the library call op
		}
		cf, ok := l.agg.callables[c.Src[i].Key]
		file := cf.file
		if !ok || c.Src[i].Unit != 0 || int(file) >= len(fs.Class) {
			return nil, fmt.Errorf("%w: a call row leaves no body of the unit's files", store.ErrCorrupt)
		}
		ck, err := censusKind(k, c.Aux[i], l.out.Units.Kind[c.Dst[i].Unit])
		if err != nil {
			return nil, err
		}
		key := callKey{fs.Class[file], ck}
		calls[key]++
		if st := (site{key, c.Src[i].Key, c.Src[i].Sub}); !seen[st] {
			seen[st] = true
			sites[key]++
		}
	}
	metrics, err := l.functionMetrics(fs.Class)
	if err != nil {
		return nil, err
	}
	p := &model.AggregatePortion{Metrics: *metrics}
	in := model.NewInterner(&p.Strings)
	ut := newUnitTable(&p.Units, in)
	ut.row(l.lk.unitID(l.self))
	edges, edgeSites, err := l.unitEdges(fs.Class, ut)
	if err != nil {
		return nil, err
	}
	p.Edges, p.EdgeSites = *edges, *edgeSites
	if err := l.effects(fs.Class, p, in); err != nil {
		return nil, err
	}
	l.tests(fs.Class, p)
	l.demandRows(p, in)
	fks := make([]fileKey, 0, len(files))
	for k := range files {
		fks = append(fks, k)
	}
	sort.Slice(fks, func(i, j int) bool { return fks[i].class < fks[j].class })
	for _, k := range fks {
		v, t := files[k], &p.Files
		t.Lang, t.Class = append(t.Lang, lang), append(t.Class, k.class)
		t.Files, t.Lines, t.NonBlank = append(t.Files, v[0]), append(t.Lines, v[1]), append(t.NonBlank, v[2])
	}
	cks := make([]callKey, 0, len(calls))
	for k := range calls {
		cks = append(cks, k)
	}
	sort.Slice(cks, func(i, j int) bool {
		if cks[i].class != cks[j].class {
			return cks[i].class < cks[j].class
		}
		return cks[i].kind < cks[j].kind
	})
	for _, k := range cks {
		t := &p.Calls
		t.Lang, t.Class, t.Kind = append(t.Lang, lang), append(t.Class, k.class), append(t.Kind, k.kind)
		t.Calls, t.Sites = append(t.Calls, calls[k]), append(t.Sites, sites[k])
	}
	return p, nil
}

// putAggregate writes the unit's aggregate portion and returns its address.
func (l *linker) putAggregate(ctx context.Context, rd store.Reader) (store.Addr, error) {
	p, err := l.aggregate()
	if err != nil {
		return store.Addr{}, err
	}
	data, err := store.AggregateBlob(p)
	if err != nil {
		return store.Addr{}, err
	}
	return l.put(ctx, rd, store.KindAggregate, data)
}

// functionMetrics builds the unit's function metric rows, one per callable in unit-wide callable order: the class of
// its file (classes, by file ordinal), its kind, the parameters its signature declares and its fan-out, the distinct
// repository callables its static call rows reach exactly. A creation row is no call, and a call whose name has
// several declarations under different conditions has no one target: neither is counted.
func (l *linker) functionMetrics(classes []model.CodeClass) (*model.FunctionMetrics, error) {
	type callee struct {
		unit uint32
		key  model.KeyHash
	}
	fan := map[model.KeyHash]map[callee]bool{}
	c := &l.out.Calls
	for i, k := range c.Kind {
		if k != model.EdgeKStatic || c.Aux[i]&(model.AuxCreation|model.AuxAlternative) != 0 ||
			l.out.Units.Kind[c.Dst[i].Unit] != model.LinkUnitRepo || c.Prov[i].Compl != model.CompletenessExact {
			continue
		}
		src := c.Src[i].Key
		if fan[src] == nil {
			fan[src] = map[callee]bool{}
		}
		fan[src][callee{c.Dst[i].Unit, c.Dst[i].Key}] = true
	}
	m := &model.FunctionMetrics{}
	for _, key := range l.out.Callables.Key {
		f, ok := l.agg.callables[key]
		if !ok || int(f.file) >= len(classes) {
			return nil, fmt.Errorf("%w: a callable of the unit has no body in its files", store.ErrCorrupt)
		}
		m.Class, m.Kind = append(m.Class, classes[f.file]), append(m.Kind, f.kind)
		m.Params, m.FanOut = append(m.Params, f.params), append(m.FanOut, uint32(len(fan[key])))
	}
	return m, nil
}

// testRoles are the roles of the callables a test runner calls: the unit's test cases.
var testRoles = map[model.CallableRole]bool{model.RoleTestEntry: true, model.RoleBenchmark: true, model.RoleFuzz: true, model.RoleExample: true}

// tests builds the unit's test shape rows and fixed counts: per callable the test runner calls by its declaration
// and per callable of a test file, the ops a catalogue rule labels as an assertion, a test double or a sleep in its
// body and in the closures declared inside it, at any depth (TestShapeBodiesNested: a test's subtests and the
// callbacks it registers are part of it); the production functions callable from outside the repository; the test
// files, those declaring no callable the runner calls by its declaration, and those callables.
func (l *linker) tests(classes []model.CodeClass, p *model.AggregatePortion) {
	type labelled struct{ asserts, doubles, sleeps uint32 }
	own := map[model.KeyHash]*labelled{}
	type labelOp struct {
		callable model.KeyHash
		op       uint32
		kind     model.LabelKind
	}
	seen := map[labelOp]bool{} // an op two rules label alike counts once
	lb := &l.out.Labels
	for i, k := range lb.Kind {
		if k != model.LabelAssert && k != model.LabelTestDouble && k != model.LabelSleep {
			continue
		}
		lo := labelOp{lb.Callable[i], lb.Op[i], k}
		if seen[lo] {
			continue
		}
		seen[lo] = true
		s := own[lb.Callable[i]]
		if s == nil {
			s = &labelled{}
			own[lb.Callable[i]] = s
		}
		if k == model.LabelAssert {
			s.asserts++
		}
		if k == model.LabelTestDouble {
			s.doubles++
		}
		if k == model.LabelSleep {
			s.sleeps++
		}
	}
	// a closure's labelled ops count for every callable it is declared inside: each body's own counts are added to
	// its enclosing callables, up the chain of parents (a chain ends at a callable that is no closure)
	nested := make(map[model.KeyHash]labelled, len(own))
	for key, s := range own {
		for k, hops := key, 0; k != (model.KeyHash{}) && hops <= len(l.agg.callables); hops++ {
			n := nested[k]
			n.asserts, n.doubles, n.sleeps = n.asserts+s.asserts, n.doubles+s.doubles, n.sleeps+s.sleeps
			nested[k] = n
			k = l.agg.callables[k].parent
		}
	}
	p.Tests.Bodies = model.TestShapeBodiesNested
	withCase := map[uint32]bool{}
	for i, key := range l.out.Callables.Key {
		f := l.agg.callables[key]
		inTestFile := int(f.file) < len(classes) && classes[f.file] == model.CodeClassTest
		if int(f.file) < len(classes) && classes[f.file] == model.CodeClassSource && writtenFunction(f.kind) && l.out.Callables.Flags[i]&model.CallableOutside != 0 {
			p.Counts.Exported++
		}
		runner := testRoles[f.role]
		if runner {
			withCase[f.file] = true
			p.Counts.TestCases++
		}
		if !runner && !inTestFile {
			continue
		}
		role := f.role
		if !runner {
			role = model.RoleNone
		}
		t := &p.Tests
		s := nested[key]
		t.Callable, t.Role = append(t.Callable, uint32(i)), append(t.Role, role)
		t.Asserts, t.Doubles, t.Sleeps = append(t.Asserts, s.asserts), append(t.Doubles, s.doubles), append(t.Sleeps, s.sleeps)
	}
	for file, class := range classes {
		if class != model.CodeClassTest {
			continue
		}
		p.Counts.TestFiles++
		if !withCase[uint32(file)] {
			p.Counts.TestFilesWithoutCase++
		}
	}
}

// writtenFunction reports whether a callable of this kind is a function someone wrote: a declared function, method,
// function literal or init function.
func writtenFunction(kind model.CallableKind) bool {
	return kind == model.CallableFunction || kind == model.CallableMethod || kind == model.CallableClosure || kind == model.CallableInitFunc
}
