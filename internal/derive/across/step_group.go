package across

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// One part unit's work: read the part, its derived blob and its link shards once; group its bodies by function
// (derive.Groups); settle one sub-unit per group, keyed on its bodies, their derived facts, link's rows of their calls
// and the catalogue lookups those rows make; then store the part's across blob.

// runPart is part p's work.
func runPart(ctx context.Context, ru run.Unit, in StepInput, p part) (out []byte, err error) {
	w := &work{max: uint64(capacity.Constant(capacity.AcrossReadWork))} // reading's work: a fuse, never a result
	body, release, err := in.Reader.Read(ctx, ru, p.name, p.refs.Body.Key, p.refs.Body.Addr)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, release()) }()
	var derived *store.Blob
	if p.refs.DerivedAbsent == model.ReasonInvalid {
		d, release, err := in.Reader.Read(ctx, ru, "derived "+p.name, p.refs.Derived.Key, p.refs.Derived.Addr)
		if err != nil {
			return nil, err
		}
		defer func() { err = errors.Join(err, release()) }()
		derived = d
	}
	tabs, closeLinks, err := readShards(ctx, in.Reader, p.refs.Links, w)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.name, err)
	}
	defer func() { err = errors.Join(err, closeLinks()) }()
	links, err := ReadLinks(tabs, func(pkg string) bool { return in.Source.LibraryRuntime(p.unit, pkg) }, w)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.name, err)
	}
	groups, files, err := derive.Groups(body)
	if err != nil {
		return nil, err
	}
	po, err := newPartOutput(body)
	if err != nil {
		return nil, err
	}
	imports, err := partImports(files, po.w)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.name, err)
	}
	if err := po.nameEntries(groups, files, imports, in.Library); err != nil {
		return nil, fmt.Errorf("%s: %w", p.name, err)
	}
	if err := po.fileRouteEntries(groups, files, in.routes(p.unit)); err != nil {
		return nil, fmt.Errorf("%s: %w", p.name, err)
	}
	nr := &nodeReader{ctx: ctx, rd: in.Reader, src: in.Source, reads: po.nodes, w: w, repo: in.repoPaths}
	if err := po.conventionEntries(nr, groups, body, files, imports, in.Source.Path(p.unit), in.Library); err != nil {
		return nil, fmt.Errorf("%s: %w", p.name, err)
	}
	for _, g := range groups {
		w.Add(1)
		gi, err := groupInputs(g, body, derived, p.refs.DerivedAbsent, files[g.File], links, in.Library, nr, w)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", p.name, g.Label, err)
		}
		runs := func(role model.CallableRole) model.EntryRuns { return in.Source.EntryRuns(p.unit, role) }
		if err := po.settle(ctx, ru, p.name, gi, in.Library, in.budget(g.Label), runs); err != nil {
			return nil, err
		}
	}
	if w.Over() {
		return nil, run.Fail(run.ClassInternal, model.ReasonBudget, "%s: reading the part passed the AcrossReadWork fuse", p.name)
	}
	if in.Source.Library(p.unit) {
		po.entries = nil // library code: its callables are no entries of the repository (Source.Library)
	}
	return po.finish(ru, p.name)
}

// readShards views link shards as tables (each checked); close unmaps them.
func readShards(ctx context.Context, rd store.Reader, addrs []store.Addr, w *work) ([]*model.LinkTable, func() error, error) {
	var maps []*store.Mapped
	closeAll := func() error {
		var errs []error
		for _, m := range maps {
			w.Add(1)
			errs = append(errs, m.Close())
		}
		return errors.Join(errs...)
	}
	var tabs []*model.LinkTable
	for _, a := range addrs {
		w.Add(1)
		m, err := rd.Source.Open(ctx, rd.Project, a)
		if err != nil {
			return nil, nil, errors.Join(err, closeAll())
		}
		maps = append(maps, m)
		i, ok := m.First(store.SecLinks)
		if !ok {
			return nil, nil, errors.Join(fmt.Errorf("%w: blob %s holds no links table", store.ErrCorrupt, a), closeAll())
		}
		t := &model.LinkTable{}
		if err := m.View(i, store.SecLinks, t); err != nil {
			return nil, nil, errors.Join(err, closeAll())
		}
		if err := store.CheckLinks(t); err != nil {
			return nil, nil, errors.Join(err, closeAll())
		}
		tabs = append(tabs, t)
	}
	return tabs, closeAll, nil
}

// group is one function group with its inputs and its key.
type group struct {
	derive.FunctionGroup
	fns     []Function
	calls   []Calls
	roles   []model.CallableRole            // per body, what the language's runner calls it as
	lookups map[model.KeyHash]model.KeyHash // lookup key → the rule digest read
	key     run.Key
}

// groupInputs reads group g's bodies, derived facts and call rows, and keys it ("Units and
// keys"): the step's versions and limit, each body's section and derived section (or why it is absent), link's rows
// of its calls (per call op its Open rows, its library callees with their runtime flag) and the digest of every
// catalogue lookup those rows make, hit or miss.
func groupInputs(g derive.FunctionGroup, body, derived *store.Blob, absent model.Reason, f *model.FileFragment, links *Links, lib *Library,
	nr *nodeReader, w *work) (*group, error) {
	v, err := Version()
	if err != nil {
		return nil, err
	}
	gr := &group{FunctionGroup: g, lookups: map[model.KeyHash]model.KeyHash{}}
	ks := [][]byte{[]byte("across group"), v[:], capacity.KeyOf(capacity.AcrossReadWork),
		lib.routerKey[:], {byte(f.Header.Semantics)}}
	// the group's closures by the ordinal their Closure ops' symbols name, keyed (a wiring item names its handler's)
	closures := map[uint32]model.KeyHash{}
	for _, row := range g.Rows {
		w.Add(1)
		if int(row) >= len(f.Callables.Decl) {
			return nil, fmt.Errorf("%w: group %s names callable %d of %d", store.ErrCorrupt, g.Label, row, len(f.Callables.Decl))
		}
		if d := f.Callables.Decl[row]; f.Decls.Kind[d] == model.DeclCallable && model.CallableKind(f.Decls.Sub[d]) == model.CallableClosure {
			closures[f.Decls.Ord[d]] = f.Decls.Key[d]
			ks = append(ks, []byte("closure"), binary.LittleEndian.AppendUint32(nil, f.Decls.Ord[d]), f.Decls.Key[d][:])
		}
	}
	for i, row := range g.Rows {
		w.Add(1)
		b := &model.Body{}
		if err := body.View(g.Secs[i], store.SecBody, b); err != nil {
			return nil, err
		}
		bb, err := body.Section(g.Secs[i])
		if err != nil {
			return nil, err
		}
		d := &model.Derived{Head: model.DerivedHead{Status: model.DeriveAbsent, Reason: absent}}
		db := []byte("derived absent " + absent.String())
		if derived != nil {
			j, ok := derived.Find(store.SecDerived, g.File, row)
			if !ok {
				return nil, fmt.Errorf("%w: no derived facts of body %d/%d", store.ErrCorrupt, g.File, row)
			}
			d = &model.Derived{}
			if err := derived.View(j, store.SecDerived, d); err != nil {
				return nil, err
			}
			if db, err = derived.Section(j); err != nil {
				return nil, err
			}
		}
		key := f.Decls.Key[f.Callables.Decl[row]]
		outside := f.Decls.Flags[f.Callables.Decl[row]]&model.DeclOutside != 0
		c := links.Of(key)
		gr.fns, gr.calls = append(gr.fns, Function{Key: key, Body: b, Derived: d, Sem: f.Header.Semantics, Closures: closures, Outside: outside}), append(gr.calls, c)
		role := model.RoleNone
		if int(row) < len(f.Callables.Role) {
			role = f.Callables.Role[row]
		}
		gr.roles = append(gr.roles, role)
		ks = append(ks, bb, db, gr.callBytes(c, lib, w), []byte{boolByte(outside)})
		// the rule of the named function type of each value the body calls: looked up by the type (hit or miss)
		for i := range b.Ops.Kind {
			w.Add(1)
			if callee, ok := typeCallee(b, i); ok {
				lib.Lookups(callee, gr.lookups)
			}
			if callee, ok := delegatedCallee(b, i); ok { // the wiring rule of a delegating call's builtin (hit or miss)
				lib.Lookups(callee, gr.lookups)
			}
			if callee, ok := memberCallee(b, model.Operand(i)); ok { // a library member read's rule: a provider object (hit or miss)
				lib.Lookups(callee, gr.lookups)
			}
			if m, ok := writtenMember(b, i); ok { // the table rules of the package of a member written (hit or miss)
				_, gr.lookups[catalog.TablesKey(m.Pkg)] = lib.Table(m)
			}
			if len(c.Open[model.OpIx(i)]) > 0 { // the rule of the method an open call names: the code or the variable it names (namedItems)
				if callee, ok := methodCallee(b, i); ok {
					lib.MethodLookups(callee, gr.lookups)
				}
			}
			if _, dispatched := c.Dispatch[model.OpIx(i)]; dispatched { // the rule of an interface method called through its node
				if callee, ok := methodCallee(b, i); ok {
					lib.MethodLookups(callee, gr.lookups)
					// the node's library candidates (read from the interface's node portions, whose digest keys the
					// group): their rules apply at the call, each a candidate's
					cands, digest, err := nr.libraryCandidates(callee)
					if err != nil {
						return nil, err
					}
					op, err := model.U32(i, "call op")
					if err != nil {
						return nil, err
					}
					ks = append(ks, []byte("candidates"), binary.LittleEndian.AppendUint32(nil, op), digest[:])
					for _, lc := range cands {
						w.Add(1)
						lib.Lookups(lc, gr.lookups)
						cc := &gr.calls[len(gr.calls)-1]
						if cc.Candidates == nil {
							cc.Candidates = map[model.OpIx][]catalog.Callee{}
						}
						cc.Candidates[model.OpIx(i)] = append(cc.Candidates[model.OpIx(i)], lc)
					}
				}
			}
		}
	}
	for _, k := range sortedKeys(gr.lookups, w) {
		w.Add(1)
		d := gr.lookups[k]
		ks = append(ks, k[:], d[:])
	}
	gr.key = run.KeyOf(ks...)
	return gr, nil
}

// callBytes are the bytes of a function's call rows the group key reads, in op order; the lookups its library
// callees make are added to the group's.
func (gr *group) callBytes(c Calls, lib *Library, w *work) []byte {
	var out []byte
	u32 := func(x uint32) { out = binary.LittleEndian.AppendUint32(out, x) }
	for _, op := range sortedOps(c.Open, w) {
		w.Add(1)
		for _, r := range c.Open[op] {
			w.Add(1)
			u32(uint32(op))
			out = append(append(out, 'o', byte(r.Reason), byte(r.Gap.Kind)), r.Gap.Ref[:]...)
			if cl, named := c.Callees[r.Gap.Ref]; named && r.Gap.Kind == GapCallee {
				// an UncheckedType row's library callee: value numbering reads its rule (values_calls.go)
				lk := catalog.Key(cl.Name.String())
				lib.Lookups(cl.Name, gr.lookups)
				out = append(append(out, 'n', boolByte(cl.Assumed)), lk[:]...)
			}
		}
	}
	for _, op := range sortedOps(c.Dispatch, w) {
		w.Add(1)
		u32(uint32(op))
		out = append(out, 'd')
	}
	for _, op := range sortedOps(c.Library, w) {
		w.Add(1)
		u32(uint32(op))
		out = append(out, 'l')
	}
	for _, op := range sortedOps(c.Registered, w) { // the methods a library call calls on its operands (registrations)
		w.Add(1)
		for _, r := range c.Registered[op] {
			w.Add(1)
			u32(uint32(op))
			u32(r.Slot)
			u32(r.Name)
			out = append(append(out, 'r', boolByte(r.Reflected)), r.Key[:]...)
		}
	}
	for _, op := range sortedOps(c.Ruled, w) { // the ruled repository callees: their rules' wiring and roles apply
		w.Add(1)
		for _, k := range c.Ruled[op] {
			w.Add(1)
			cl := c.Callees[k]
			lk := catalog.Key(cl.Name.String())
			lib.Lookups(cl.Name, gr.lookups)
			u32(uint32(op))
			out = append(append(append(out, 'v'), k[:]...), lk[:]...)
		}
	}
	for _, op := range sortedOps(c.LibCall, w) {
		w.Add(1)
		for _, k := range c.LibCall[op] {
			w.Add(1)
			cl := c.Callees[k]
			lk := catalog.Key(cl.Name.String())
			lib.Lookups(cl.Name, gr.lookups)
			u32(uint32(op))
			out = append(append(append(out, 'l', boolByte(cl.Runtime), boolByte(cl.Assumed)), k[:]...), lk[:]...)
		}
	}
	return out
}

func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// sortedOps are m's ops in order.
func sortedOps[V any](m map[model.OpIx]V, w *work) []model.OpIx {
	out := make([]model.OpIx, 0, len(m))
	for op := range m {
		w.Add(1)
		out = append(out, op)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// sortedKeys are m's keys in byte order.
func sortedKeys[V any](m map[model.KeyHash]V, w *work) []model.KeyHash {
	out := make([]model.KeyHash, 0, len(m))
	for k := range m {
		w.Add(1)
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return bytes.Compare(out[i][:], out[j][:]) < 0 })
	return out
}

// groupMemory charges a group's memory to its part unit as the group works (run.Unit.Grow): its work units times
// the measured bytes per unit (capacity.AcrossBytesPerWork), taken a step ahead of the work so what the work holds
// is always charged. A step is an eighth of the work charged so far, and at least growStep units: the charge follows
// the work alone, never the claim (a small group charges the same at any claim), stays within an eighth of the work
// above it, and takes O(log) charges for a large group. The last step stops at the work fuse, so a group never charges
// more than its fuse's bytes. A charge that does not fit beside the step's running units waits or yields; a group
// larger than the whole claim runs alone, over the claim (run.Unit.Grow), never stopped by the claim.
type groupMemory struct {
	ctx     context.Context
	ru      run.Unit
	w       *work
	perWork uint64
	charged int64
}

// growStep is the least step of a group's charge, in work units: 65,536 units, 1.2 MiB at the measured
// AcrossBytesPerWork, so a group of a few ops charges about a megabyte once, not a ledger call per op.
const growStep = 1 << 16

// growStop is what a group's counter panics with when charging its memory fails (the run's context ended, or the
// ledger asked the unit to yield: capacity.ErrYield); analyseGroup returns err.
type growStop struct{ err error }

// grow charges the next step of the group's work.
func (m *groupMemory) grow() {
	w := m.w
	units := min(max(w.next/8, growStep), w.max+1-w.next)
	w.next += units
	n := int64(units * m.perWork)
	if err := m.ru.Grow(m.ctx, n); err != nil {
		panic(growStop{err: err})
	}
	m.charged += n
}

// analyseGroup derives a group's bodies with one work counter against budget and stores one section per body, keyed
// by its row, charging the memory its work takes to its part unit (groupMemory) and returning it at the end. A group
// passing its budget is recorded unresolved alone (unresolvedGroup), never a failure. A group the ledger asks to
// yield (every running unit waits for memory and this one holds some an earlier waiter needs) returns what it
// charged and starts over: its derivation is deterministic, so the output is the same.
func analyseGroup(ctx context.Context, ru run.Unit, g *group, lib *Library, budget uint64) ([]byte, error) {
	w := &work{max: uint64(capacity.Constant(capacity.AcrossReadWork))} // each start over is charged
	for {
		w.Add(1)
		out, err := analyseGroupOnce(ctx, ru, g, lib, budget)
		if !errors.Is(err, capacity.ErrYield) {
			return out, err
		}
	}
}

func analyseGroupOnce(ctx context.Context, ru run.Unit, g *group, lib *Library, budget uint64) (out []byte, err error) {
	w := &work{max: budget, stop: true}
	m := &groupMemory{ctx: ctx, ru: ru, w: w, perWork: uint64(capacity.Constant(capacity.AcrossBytesPerWork))}
	w.grow = m.grow
	defer func() {
		if r := recover(); r != nil {
			switch s := r.(type) {
			case budgetStop:
				out, err = unresolvedGroup(g, w.n)
			case growStop:
				out, err = nil, s.err
			default:
				panic(r)
			}
		}
		if m.charged > 0 {
			err = errors.Join(err, ru.Shrink(m.charged))
		}
	}()
	b := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	for i, f := range g.fns {
		w.Add(1)
		x, err := Analyse(f, g.calls[i], lib, w)
		if err != nil {
			return nil, err
		}
		if err := b.Add(store.SecAcross, 0, g.Rows[i], x); err != nil {
			return nil, err
		}
	}
	return b.Bytes()
}

// unresolvedGroup is the output of a group stopped at its work budget after charging charged units: per body an
// Absent record (reason Budget, limit AcrossWork) holding the charge, from which stoppedAt reads it back.
func unresolvedGroup(g *group, charged uint64) ([]byte, error) {
	w := &work{max: uint64(capacity.Constant(capacity.AcrossReadWork))} // a pass over the group's rows
	b := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	for _, r := range g.Rows {
		w.Add(1)
		x := &model.AcrossFacts{Head: model.AcrossHead{Status: model.DeriveAbsent, Reason: model.ReasonBudget,
			Limit: uint8(capacity.AcrossWork), Work: charged}}
		if err := b.Add(store.SecAcross, 0, r, x); err != nil {
			return nil, err
		}
	}
	return b.Bytes()
}

// stoppedAt reads a group's output: the work it charged when it stopped at its budget, or 0 when it completed.
func stoppedAt(out []byte) (uint64, error) {
	b, err := store.Parse(out)
	if err != nil {
		return 0, err
	}
	if len(b.Entries()) == 0 {
		return 0, nil
	}
	var x model.AcrossFacts
	if err := b.View(0, store.SecAcross, &x); err != nil {
		return 0, err
	}
	if h := x.Head; h.Status == model.DeriveAbsent && h.Reason == model.ReasonBudget && h.Limit == uint8(capacity.AcrossWork) {
		return h.Work, nil
	}
	return 0, nil
}

// partImports are the packages the part's files import (typed import declarations), the fact a name rule and a
// convention entry interface qualify a part by.
func partImports(files map[uint32]*model.FileFragment, w *work) ([]string, error) {
	var imports []string
	for _, f := range files {
		w.Add(1)
		for i, k := range f.Decls.Kind {
			w.Add(1)
			if k != model.DeclImport || f.Decls.Target[i] == model.NoSym {
				continue
			}
			t := f.Decls.Target[i]
			if int(t) >= len(f.Syms.Kind) {
				return nil, fmt.Errorf("%w: an import names symbol %d of %d", store.ErrCorrupt, t, len(f.Syms.Kind))
			}
			if f.Syms.Kind[t] == model.SymPackage {
				imports = append(imports, f.Strings.At(f.Syms.Pkg[t]))
			}
		}
	}
	return imports, nil
}

// nameEntries adds the part's guessed entries (catalog.NameRule): each function or method of a file that is not a
// test whose declared name a rule names, when the part's files import (imports) a package the rule names. The part
// records the name rules' digest once (a miss included).
func (po *partOutput) nameEntries(groups []derive.FunctionGroup, files map[uint32]*model.FileFragment, imports []string, lib *Library) error {
	_, d := lib.Names("")
	po.lookups[catalog.NamesKey()] = d
	for _, g := range groups {
		po.w.Add(1)
		f, ok := files[g.File]
		if !ok {
			return fmt.Errorf("%w: group %s names file %d the part does not hold", store.ErrCorrupt, g.Label, g.File)
		}
		if f.Header.Class == model.CodeClassTest {
			continue
		}
		for _, row := range g.Rows {
			po.w.Add(1)
			if int(row) >= len(f.Callables.Decl) {
				return fmt.Errorf("%w: group %s names callable %d of %d", store.ErrCorrupt, g.Label, row, len(f.Callables.Decl))
			}
			decl := f.Callables.Decl[row]
			if f.Decls.Name[decl] == model.NoStr {
				continue
			}
			rules, _ := lib.Names(f.Strings.At(f.Decls.Name[decl]))
			po.addNameEntries(rules, imports, f.Decls.Key[decl], g.File, row)
		}
	}
	return nil
}
