package across

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// partOutput is a part's across blob as its groups settle, with what the unit's output records of them.
type partOutput struct {
	blob    *store.Builder
	lookups map[model.KeyHash]model.KeyHash // every group's catalogue lookups
	counts  run.Counts
	largest struct {
		work  int64
		label string
	}
	entries    []entryRow                  // the part's entries: its bodies' wiring items that register a handler
	nodes      map[[2]string]model.KeyHash // the node portions its entries by implementation read (AcrossNodeReads)
	makers     []makerRow                  // the part's router makers: its items that hand a router to a known callable
	unresolved []unresolvedRow             // the groups stopped at their budget, in group order (AcrossOutput.Unresolved)
	w          *work
}

// unresolvedRow is a group of the part recorded unresolved at its budget: its label and the work it charged.
type unresolvedRow struct {
	label string
	work  uint64
}

// entryRow is one entry of a part before it is sorted and stored (store.EntryPortion).
type entryRow struct {
	entry           model.EntryKind
	runs            model.EntryRuns
	method          model.RequestMethod
	path            string
	hasPath         bool
	callable        model.KeyHash
	compl           model.Completeness
	reason          model.Reason
	rule            model.RuleRef
	basis           model.Basis
	file, row, item uint32
}

// makerRow is one router maker of a part before it is sorted and stored (store.MakerPortion).
type makerRow struct {
	key                 model.KeyHash
	param               uint32
	file, row, op, item uint32
}

// entryKinds are the wiring items that are entries: a handler the outside world invokes is registered.
var entryKinds = map[model.WiringItemKind]bool{model.ItemRoute: true, model.ItemServe: true, model.ItemRegister: true}

// addEntries adds the entries among the wiring items of the body at (file, row).
func (po *partOutput) addEntries(x *model.AcrossFacts, file, row uint32, lib *Library) error {
	t := &x.Wiring
	n := len(t.Op)
	if len(t.Kind) != n || len(t.Method) != n || len(t.Path) != n || len(t.Callable) != n || len(t.Compl) != n ||
		len(t.Reason) != n || len(t.Entry) != n || len(t.Runs) != n || len(t.Framework) != n || len(t.Rule) != n || len(t.SubKind) != n || len(t.SubParam) != n {
		return fmt.Errorf("%w: wiring item columns differ", store.ErrCorrupt)
	}
	for i := range t.Op {
		po.w.Add(1)
		if k := t.SubKind[i]; (k == model.WiringSubCallbackParam || k == model.WiringSubBoth) && t.Callable[i] != (model.KeyHash{}) {
			po.makers = append(po.makers, makerRow{key: t.Callable[i], param: t.SubParam[i], file: file, row: row, op: uint32(t.Op[i]), item: uint32(i)})
		}
		if !entryKinds[t.Kind[i]] || t.Entry[i] == model.EntryInvalid {
			continue // no entry: a kind that makes none, or a registration whose rule names no entry kind (itemEntry)
		}
		ref := model.RuleRef{Framework: t.Framework[i], Rule: t.Rule[i]}
		e := entryRow{entry: t.Entry[i], runs: t.Runs[i], method: t.Method[i], callable: t.Callable[i], compl: t.Compl[i], reason: t.Reason[i],
			rule: ref, basis: lib.Basis(ref), file: file, row: row, item: uint32(i)}
		if s := t.Path[i]; s != model.NoStr {
			if int(s) >= x.Strings.Len() {
				return fmt.Errorf("%w: a wiring item names a path past its strings", store.ErrCorrupt)
			}
			e.path, e.hasPath = x.Strings.At(s), true
		}
		po.entries = append(po.entries, e)
	}
	return nil
}

// roleEntries are the entry kinds of the callables the language's runner calls.
var roleEntries = map[model.CallableRole]model.EntryKind{model.RoleMain: model.EntryMain, model.RoleInit: model.EntryInit,
	model.RoleTestEntry: model.EntryTest, model.RoleBenchmark: model.EntryBenchmark, model.RoleFuzz: model.EntryFuzz,
	model.RoleExample: model.EntryExample}

// addRoleEntry adds the body at (file, row) as an entry when the language's runner calls it (role): the callable
// itself is the entry, with no path and no item; runs is what the language says of that role.
func (po *partOutput) addRoleEntry(role model.CallableRole, key model.KeyHash, file, row uint32, runs func(model.CallableRole) model.EntryRuns) {
	entry, ok := roleEntries[role]
	if !ok {
		return
	}
	po.entries = append(po.entries, entryRow{entry: entry, runs: runs(role), method: model.MethodNone, callable: key,
		compl: model.CompletenessExact, basis: model.BasisTyped, file: file, row: row, item: model.NoIndex})
}

// addNameEntries adds the body at (file, row), declared under name, as a guessed entry of each name rule whose
// imports the part has (owner O21-1): basis name heuristic, never exact — the callable is a
// candidate, Open with ReasonOutsideCode (the wiring that would make it an entry is not in the code), no item.
func (po *partOutput) addNameEntries(rules []*catalog.NameRule, imports []string, key model.KeyHash, file, row uint32) {
	for _, r := range rules {
		po.w.Add(1)
		if !slices.ContainsFunc(imports, r.Imported) {
			continue
		}
		po.entries = append(po.entries, entryRow{entry: r.Entry, runs: model.RunsUnstated, method: model.MethodNone, callable: key,
			compl: model.CompletenessOpen, reason: model.ReasonOutsideCode, rule: r.RuleRef(), basis: model.BasisNameHeuristic,
			file: file, row: row, item: model.NoIndex})
	}
}

// addConvention adds an entry of kind entry by implementation of rule: callable (zero when none can be
// named) at (file, row) — row NoIndex when no body states it — basis Convention, never exact: Open with reason. A row
// the part already holds is not added twice.
func (po *partOutput) addConvention(rule *catalog.EntryInterface, entry model.EntryKind, callable model.KeyHash, reason model.Reason,
	file, row uint32) {
	e := entryRow{entry: entry, runs: model.RunsUnstated, method: model.MethodNone, callable: callable, compl: model.CompletenessOpen,
		reason: reason, rule: rule.RuleRef(), basis: model.BasisConvention, file: file, row: row, item: model.NoIndex}
	for _, x := range po.entries {
		po.w.Add(1)
		if x == e {
			return
		}
	}
	po.entries = append(po.entries, e)
}

// addOpenKinds adds one row of rule per kind of entry its methods are, naming no callable, Open with reason: which
// methods of which type the framework calls is not stated.
func (po *partOutput) addOpenKinds(rule *catalog.EntryInterface, reason model.Reason, file, row uint32) {
	for _, k := range rule.Kinds() {
		po.w.Add(1)
		po.addConvention(rule, k, model.KeyHash{}, reason, file, row)
	}
}

// entryPortion writes the part's entries in the portion's order: path (an absent path first), method, file, row,
// item.
func (po *partOutput) entryPortion(p *store.EntryPortion) {
	es := po.entries
	sort.Slice(es, func(i, j int) bool {
		a, b := &es[i], &es[j]
		switch {
		case a.hasPath != b.hasPath:
			return !a.hasPath
		case a.path != b.path:
			return a.path < b.path
		case a.method != b.method:
			return a.method < b.method
		case a.file != b.file:
			return a.file < b.file
		case a.row != b.row:
			return a.row < b.row
		case a.item != b.item:
			return a.item < b.item
		case a.entry != b.entry:
			return a.entry < b.entry
		case a.basis != b.basis:
			return a.basis < b.basis
		case a.callable != b.callable: // entries by implementation: several callables at one file and row
			return bytes.Compare(a.callable[:], b.callable[:]) < 0
		}
		return a.reason < b.reason
	})
	in := model.NewInterner(&p.Strings)
	for i := range es {
		po.w.Add(1)
		e := &es[i]
		path := model.NoStr
		if e.hasPath {
			path = in.Intern(e.path)
		}
		p.Entry, p.Runs = append(p.Entry, e.entry), append(p.Runs, e.runs)
		p.Method, p.Path = append(p.Method, e.method), append(p.Path, path)
		p.Callable, p.Compl, p.Reason = append(p.Callable, e.callable), append(p.Compl, e.compl), append(p.Reason, e.reason)
		p.Framework, p.Rule, p.Basis = append(p.Framework, e.rule.Framework), append(p.Rule, e.rule.Rule), append(p.Basis, e.basis)
		p.File, p.Row, p.Item = append(p.File, e.file), append(p.Row, e.row), append(p.Item, e.item)
	}
}

// newPartOutput starts the across blob of body part: it names the part it derives, so two parts with identical
// bodies (a package and its test variant) have distinct across blobs, each owned by one unit.
func newPartOutput(body *store.Blob) (*partOutput, error) {
	po := &partOutput{blob: store.NewBuilder(store.KindAcross, store.NewStamps(0)),
		lookups: map[model.KeyHash]model.KeyHash{}, nodes: map[[2]string]model.KeyHash{}, counts: run.Counts{}, w: &work{max: uint64(capacity.Constant(capacity.AcrossReadWork))}}
	pa := store.AddrOf(body.Bytes())
	return po, po.blob.Add(store.SecAcrossOf, 0, 0, &store.AcrossOf{Part: pa})
}

// settle settles group g as a sub-unit under its work budget and adds its sections. A group stopped at the budget
// is recorded unresolved alone: its output is an Absent record per body (reason Budget), counted by label in the
// coverage, and the run report has a limit hit; never a failure. A failed group gets an Absent record per body naming
// the failure (never silent).
func (po *partOutput) settle(ctx context.Context, ru run.Unit, unit string, g *group, lib *Library, budget uint64,
	runs func(model.CallableRole) model.EntryRuns) error {
	id := run.UnitID{Step: model.StageAcross, Kind: run.UnitFunction, Name: "across " + unit + " " + g.Label}
	holds := func(out []byte) (bool, error) {
		at, err := stoppedAt(out)
		return at == 0 || stopHolds(at, budget), err
	}
	res, err := ru.SubReuse(id, g.key, holds, func() ([]byte, error) { return analyseGroup(ctx, ru, g, lib, budget) })
	if err != nil {
		return err
	}
	for k, d := range g.lookups {
		po.w.Add(1)
		po.lookups[k] = d
	}
	po.counts.Add(run.CountAcrossGroups, "", 1)
	if res.State == run.StateFailed {
		po.counts.Add(run.CountAcrossGroupsFailed, res.Err.Reason.String(), 1)
		for _, r := range g.Rows {
			po.w.Add(1)
			x := &model.AcrossFacts{Head: model.AcrossHead{Status: model.DeriveAbsent, Reason: res.Err.Reason}}
			if err := po.blob.Add(store.SecAcross, g.File, r, x); err != nil {
				return err
			}
		}
		return nil
	}
	stopped, err := stoppedAt(res.Output)
	if err != nil {
		return err
	}
	if stopped != 0 {
		// The AcrossWork fuse stopped the group: a defect of the index, reported as a fuse trip. The output depends on
		// the budget, not only on the group's key: the part's output records the charge (AcrossOutput.Unresolved).
		ru.LimitHit(capacity.AcrossWork, run.OutcomeFuseDefect)
		po.counts.Add(run.CountAcrossUnresolved, g.Label, 1)
		po.unresolved = append(po.unresolved, unresolvedRow{label: g.Label, work: stopped})
	}
	b, err := store.Parse(res.Output)
	if err != nil {
		return err
	}
	if len(b.Entries()) != len(g.Rows) {
		return fmt.Errorf("%w: group %s has %d bodies but %d across sections", store.ErrCorrupt, g.Label, len(g.Rows), len(b.Entries()))
	}
	work := int64(0)
	for i := range b.Entries() {
		po.w.Add(1)
		// in this code's layout: a group reused from an earlier run keeps the layout that wrote it (store.Blob.OwnSection)
		e, data, err := b.OwnSection(i)
		if err != nil {
			return err
		}
		var x model.AcrossFacts
		if err := b.View(i, store.SecAcross, &x); err != nil {
			return err
		}
		work += int64(x.Head.Work)
		if err := po.addEntries(&x, g.File, g.Rows[i], lib); err != nil {
			return err
		}
		if i < len(g.roles) && i < len(g.fns) {
			po.addRoleEntry(g.roles[i], g.fns[i].Key, g.File, g.Rows[i], runs)
		}
		// A group with the same inputs elsewhere (another file or row) shares the cached output: its sections are in
		// row order, and each is this group's body at the same position.
		e.File, e.Key = g.File, g.Rows[i]
		po.blob.AddRaw(e, data)
	}
	if stopped == 0 && (work > po.largest.work || po.largest.label == "") {
		po.largest.work, po.largest.label = work, g.Label
	}
	return nil
}

// finish settles the part's across blob as a Publish sub-unit (store.SettleBlob) and returns the unit's output: the
// blob's reference, the lookups and the counters.
func (po *partOutput) finish(ru run.Unit, unit string) ([]byte, error) {
	data, err := po.blob.Bytes()
	if err != nil {
		return nil, err
	}
	head, err := store.SettleBlob(ru, run.UnitID{Step: model.StagePublish, Kind: run.UnitPart, Name: "across facts " + unit}, data)
	if err != nil {
		return nil, err
	}
	o := &store.AcrossOutput{Head: head}
	for _, k := range sortedKeys(po.lookups, po.w) {
		po.w.Add(1)
		o.Lookups.Key, o.Lookups.Digest = append(o.Lookups.Key, k), append(o.Lookups.Digest, po.lookups[k])
	}
	if po.largest.label != "" {
		po.counts.Add(run.CountAcrossWorkMax, po.largest.label, po.largest.work)
	}
	if err := countBlob(po.counts, data, po.w); err != nil {
		return nil, err
	}
	rows, err := store.CounterRowsOf(po.counts, model.NewInterner(&o.Strings))
	if err != nil {
		return nil, err
	}
	o.Counts = rows
	po.entryPortion(&o.Entries)
	po.makerPortion(&o.Makers)
	reads := make([][2]string, 0, len(po.nodes))
	for k := range po.nodes {
		po.w.Add(1)
		reads = append(reads, k)
	}
	sort.Slice(reads, func(i, j int) bool {
		return reads[i][0] < reads[j][0] || reads[i][0] == reads[j][0] && reads[i][1] < reads[j][1]
	})
	in := model.NewInterner(&o.Strings)
	for _, k := range reads {
		po.w.Add(1)
		n := &o.Nodes
		n.Pkg, n.Type, n.Digest = append(n.Pkg, in.Intern(k[0])), append(n.Type, in.Intern(k[1])), append(n.Digest, po.nodes[k])
	}
	for _, u := range po.unresolved {
		po.w.Add(1)
		o.Unresolved.Group, o.Unresolved.Work = append(o.Unresolved.Group, in.Intern(u.label)), append(o.Unresolved.Work, u.work)
	}
	out := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	if err := out.Add(store.SecAcrossOutput, 0, 0, o); err != nil {
		return nil, err
	}
	return out.Bytes()
}

// makerPortion writes the part's router makers in the portion's order: key, file, row, item.
func (po *partOutput) makerPortion(p *store.MakerPortion) {
	ms := po.makers
	sort.Slice(ms, func(i, j int) bool {
		a, b := &ms[i], &ms[j]
		switch c := bytes.Compare(a.key[:], b.key[:]); {
		case c != 0:
			return c < 0
		case a.file != b.file:
			return a.file < b.file
		case a.row != b.row:
			return a.row < b.row
		}
		return a.item < b.item
	})
	for i := range ms {
		po.w.Add(1)
		m := &ms[i]
		p.Key, p.Param, p.File = append(p.Key, m.key), append(p.Param, m.param), append(p.File, m.file)
		p.Row, p.Op, p.Item = append(p.Row, m.row), append(p.Op, model.OpIx(m.op)), append(p.Item, m.item)
	}
}
