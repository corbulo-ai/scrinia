package memgraph

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// FamEffectOperand is an effect call's value → each operand the catalogue rule gives a role (AcrossFacts.Effects:
// the call op, its operand slot read by Body.CallOperand), Aux the EffectRole, Slot the operand slot (N3, ticket
// 2.12), or, for a role on a declared cell below the operand, the call's read of that cell (EndRead). A role the rule states with no operand (EffectUnstated) has no edge; the call's labels still hold.
const FamEffectOperand graphaccess.Family = 73

// madeSizes are the roles saying what an object has until a size is set on it.
var madeSizes = []model.EffectRole{model.EffectSizeUnlimited, model.EffectSizeAutomatic, model.EffectSizeNeverLimited}

// waitRoles are the roles with no operand that say how long a call, or what is given what it makes, waits.
var waitRoles = []model.EffectRole{model.EffectWaitUnlimited, model.EffectWaitConnect, model.EffectWaitSilence, model.EffectWaitOwner,
	model.EffectWaitCandidate, model.EffectLimitNone, model.EffectWaitNothing, model.EffectWaitCopied}

// statedRoles is the attribute name of a call holding which of roles its callee's rule states with no operand.
func statedRoles(name string, roles []model.EffectRole) *heldAttr {
	return &heldAttr{Name: name, Carriers: kinds(KindValue), Vocab: func() map[string]uint32 {
		out := map[string]uint32{}
		for _, r := range roles {
			out[r.String()] = uint32(r)
		}
		return out
	},
		Valid: func(v uint32) bool { return slices.Contains(roles, model.EffectRole(v)) },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			f, i, ok := gr.opOf(n)
			if !ok || f.x == nil || f.b.Ops.Kind[i] != model.OpCall {
				return
			}
			e := &f.x.Effects
			r, _ := slices.BinarySearch(e.Call, model.OpIx(i))
			for ; r < len(e.Call) && e.Call[r] == model.OpIx(i); r++ {
				if e.Operand[r] == model.NoIndex && slices.Contains(roles, e.Role[r]) {
					visit(uint32(e.Role[r]))
				}
			}
		}}
}

func init() {
	Families = append(Families, FamEffectOperand)
	familyNames[FamEffectOperand] = "effect-operand"
	registerAttrs(&heldAttr{Name: "labels", Carriers: kinds(KindValue), Vocab: enumVocab(model.LabelKindValues()),
		Valid: func(v uint32) bool { return model.LabelKind(v).Valid() },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] != KindValue {
				return
			}
			for _, k := range gr.labels[n] {
				visit(uint32(k))
			}
		},
		Open: func(gr *Graph, n uint32, vals []uint32) *undecided {
			if u := gr.labelsTextOpen(n, vals); u != nil {
				return u
			}
			return gr.labelsOpen(n)
		}})
	// madeSize: what the object a call makes has until a size is set on it, by the callee's rule (a role stated with no
	// operand: AcrossFacts.Effects, rows in op order). Absent where the rule states none.
	registerAttrs(statedRoles("madeSize", madeSizes))
	// waits: what the call's rule states with no operand of how long it, or what is given what it makes, waits.
	registerAttrs(statedRoles("waits", waitRoles))
	// oneObject: whether an object of a function's origin sets is one run-time object per activation (ObjSingle); no for
	// one that stands for several (made in a loop).
	registerAttrs(&heldAttr{Name: "oneObject", Carriers: kinds(KindObject), Vocab: yesNo, Valid: yesNoValid,
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] != KindObject {
				return
			}
			f, ok := gr.fnAt(n)
			if !ok || f.x == nil {
				return
			}
			if m := n - f.off[3]; m < uint32(len(f.x.Objects.Flags)) {
				visit(yesNoOf(f.x.Objects.Flags[m]&model.ObjSingle != 0))
			}
		}})
	// effectsNotStated: yes on each value of a callable whose derived or across facts are absent (FlagAbsent, read
	// at load from the stored facts' status): its labels, its effect directions (writes, reads) and its callees'
	// panics are not stated, so none shown is not known, never "none". Absent on every other value.
	registerAttrs(&heldAttr{Name: "effectsNotStated", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid,
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] == KindValue && gr.Flags[n]&FlagAbsent != 0 {
				visit(yesNoOf(true))
			}
		}})
	// sourceLabels are the catalogue labels of the library call a value is the result of: a call's own labels, and,
	// for the Extract of a result slot the call reads from outside the program (a PassExternal row), its call's.
	// A multi-result call's result is its Extract of that slot (columns.go), so the bytes os.ReadFile reads are an
	// external source where they are extracted, as a one-result call's value is; labels stay the call's own (N3).
	registerAttrs(&heldAttr{Name: "sourceLabels", Carriers: kinds(KindValue), Vocab: enumVocab(model.LabelKindValues()),
		Valid: func(v uint32) bool { return model.LabelKind(v).Valid() },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] != KindValue {
				return
			}
			src := n
			if c, ok := gr.externalOf[n]; ok {
				src = c
			}
			for _, k := range gr.labels[src] {
				visit(uint32(k))
			}
		}})
}

// holdExternalExtracts records, for each Extract of a result slot a library row of f states as read from outside
// the program, the value of its call (externalOf).
func (gr *Graph) holdExternalExtracts(f *fnInfo) {
	l, o := &f.x.Library, &f.b.Ops
	external := map[[2]uint32]bool{} // (call op, result slot)
	for r := range l.Call {
		if l.End[r] == model.EndResult && l.Pass[r] == model.PassExternal {
			external[[2]uint32{uint32(l.Call[r]), l.To[r]}] = true
		}
	}
	if len(external) == 0 {
		return
	}
	for i, k := range o.Kind {
		if call := uint32(o.A[i]); k == model.OpExtract && external[[2]uint32{call, uint32(o.B[i])}] {
			gr.externalOf[f.value(uint32(i))] = f.value(call)
		}
	}
}

func effectRoleValues() map[string]uint32 { return enumVocab(model.EffectRoleValues())() }

// effectRows appends callable f's effect-operand rows.
func effectRows(out []row, f *fnInfo) []row {
	e := &f.x.Effects
	nops := uint32(len(f.b.Ops.Kind))
	for r, c := range e.Call {
		if e.Operand[r] == model.NoIndex || uint32(c) >= nops {
			continue
		}
		v, ok := f.b.CallOperand(c, e.Operand[r])
		if !ok || uint32(v) >= nops {
			continue // a slot the call's operands do not hold (a packed element of a spread slice): no operand op
		}
		to := f.value(uint32(v))
		if e.Field[r] != model.NoStr {
			p, cell, read := roleCell(f, uint32(c), e.Operand[r], catalog.Key("field:"+f.x.Strings.At(e.Field[r])))
			if cell && !read {
				continue // the cell the role names below the operand has no read of its own at the call: never the operand
			}
			if cell {
				to = p
			}
		}
		out = append(out, row{from: f.value(uint32(c)), to: to, fam: FamEffectOperand, aux: uint32(e.Role[r]), slot: e.Operand[r]})
	}
	return out
}

// roleCell is the KindLibPassed node of the declared cell field that library call op c of f reads below operand slot from
// for its own use (EndRead); cell false where the call reads no such cell, read false where its read has no one variable.
func roleCell(f *fnInfo, c, from uint32, field model.KeyHash) (node uint32, cell, read bool) {
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, c)
	for n := lo; n < hi; n++ {
		if l.End[n] == model.EndRead && l.From[n] == from && l.Field[n] == field {
			node, read = f.passedNode(c, from, l.Pass[n], n)
			return node, true, read
		}
	}
	return 0, false, false
}

// roleField is the name of the real field of a library type that passed node n reads for its call's own use (EndRead): the
// last part of the cell's name, as the rule's role names it (catalog.Cell: a cell that is no field has a "#").
func (gr *Graph) roleField(n uint32) (string, bool) {
	f, ok := gr.fnAt(n)
	if !ok {
		return "", false
	}
	p := f.passed[n-f.off[8]]
	l, e := &f.x.Library, &f.x.Effects
	if p.row < 0 || l.End[p.row] != model.EndRead {
		return "", false
	}
	r, _ := slices.BinarySearch(e.Call, model.OpIx(p.call))
	for ; r < len(e.Call) && uint32(e.Call[r]) == p.call; r++ {
		if e.Operand[r] != p.from || e.Field[r] == model.NoStr {
			continue
		}
		cell := f.x.Strings.At(e.Field[r])
		if i := strings.LastIndexByte(cell, '.'); i >= 0 && !strings.Contains(cell, "#") && catalog.Key("field:"+cell) == l.Field[p.row] {
			return cell[i+1:], true
		}
	}
	return "", false
}

// readAggregates reads every unit's aggregate portion once, before the node columns are made: a unit whose portion
// is absent (its aggregate step failed, a stored reason) holds none, and is counted. Every tag-key row's field
// declaration is interned as a node here, as constantRows interns the package constants: a tagged field that no
// code reads or writes is reached by no edge, yet its row names it (a field with no accessors, never a missing node).
func (gr *Graph) readAggregates(ctx context.Context) error {
	gr.aggs = make([]*model.AggregatePortion, gr.g.UnitCount())
	gr.aggWhy = map[uint32]model.Reason{}
	for u := range gr.aggs {
		p, err := gr.g.Aggregate(ctx, uint32(u))
		var abs *store.AbsentError
		if errors.As(err, &abs) {
			gr.Stats.AggregatesAbsent++
			gr.aggWhy[uint32(u)] = abs.Reason
			continue
		}
		if err != nil {
			return fmt.Errorf("memgraph: aggregate portion of unit %d: %w", u, err)
		}
		if err := checkAggregateCounts(u, p); err != nil {
			return err
		}
		gr.aggs[u] = p
		for _, f := range p.TagKeys.Field {
			gr.intern(DeclKey{Unit: uint32(u), Key: f, Plane: KindDecl})
		}
	}
	return nil
}

// holdAggregates holds the aggregate portions readAggregates read (the N3 labels and the N5 per-callable rows).
func (gr *Graph) holdAggregates() {
	gr.callableAt = map[[2]uint32]uint32{}
	for c := range gr.cl.Nodes.Unit {
		if gr.Fn(uint32(c)) {
			gr.callableAt[[2]uint32{gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c]}] = uint32(c)
		}
	}
	gr.labels, gr.externalOf, gr.syncAt = map[uint32][]model.LabelKind{}, map[uint32]uint32{}, map[uint32]bool{}
	gr.labelsUndecided = map[uint32][]model.LabelKind{}
	gr.access = map[uint32][]labelAccess{}
	gr.keyReads, gr.tagKeys = map[uint32][]string{}, map[uint32][]string{}
	gr.tagDefaults, gr.tagDefaultsOpen, gr.tagPrefixes = map[uint32][]string{}, map[uint32]bool{}, map[uint32][]string{}
	for u, p := range gr.aggs {
		if p == nil {
			continue
		}
		gr.holdUnitRows(uint32(u), p)
		er := &p.Effects
		for r, k := range er.Kind {
			for s := er.Off[r]; s < er.Off[r+1]; s++ {
				if v, ok := gr.opNode(uint32(u), p.EffectSites.Callable[s], p.EffectSites.Op[s]); ok {
					gr.addLabel(v, k)
					gr.syncAt[v] = gr.syncAt[v] || gr.synchronises(v, k)
				}
			}
		}
	}
	for c, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		e := &f.x.Effects
		l, known := gr.languageOf(uint32(c))
		bio := known && gr.langBlockingIO[l]
		for r, call := range e.Call {
			if e.Role[r] == model.EffectLabelOpen && uint32(call) < uint32(len(f.b.Ops.Kind)) {
				v := f.value(uint32(call))
				if !slices.Contains(gr.labelsUndecided[v], e.Label[r]) {
					gr.labelsUndecided[v] = append(gr.labelsUndecided[v], e.Label[r])
				}
				continue // the row's label is the one not decided, never one the call carries
			}
			if e.Label[r] != model.LabelInvalid && uint32(call) < uint32(len(f.b.Ops.Kind)) {
				gr.addLabel(f.value(uint32(call)), e.Label[r])
				if bio && blockingLabels[e.Label[r]] {
					gr.addLabel(f.value(uint32(call)), model.LabelBlocking)
				}
			}
		}
		if bio {
			for r, op := range f.x.Events.Op {
				if blockingEvents[f.x.Events.Kind[r]] && uint32(op) < uint32(len(f.b.Ops.Kind)) {
					gr.addLabel(f.value(uint32(op)), model.LabelBlocking)
				}
			}
		}
		// a spawn statement (Go's go) is effect Spawn as a library call that runs a callable concurrently is: the
		// stored call mode states it, so the effect is the one question for both
		o := &f.b.Ops
		polled := pollingArms(f.b)
		for i, k := range o.Kind {
			if (k == model.OpCall || k == model.OpOpaqueCall) && model.CallMode(o.Sub[i]) == model.CallSpawn {
				gr.addLabel(f.value(uint32(i)), model.LabelSpawn)
			}
			// a channel send, receive or range step waits for a partner (an unbuffered channel) or for room or a value
			// (a buffered one), unless it is an arm of a select with a default arm, which then runs instead
			chanOp := k == model.OpChanSend || k == model.OpChanRecv || k == model.OpIterNext && model.IterSource(o.Sub[i]) == model.IterChannel
			if chanOp && !polled[uint32(i)] {
				gr.addLabel(f.value(uint32(i)), model.LabelBlocking)
			}
		}
		gr.holdExternalExtracts(f)
		gr.holdAccess(f)
	}
}

// opNode is the value node of op op of unit u's callable of unit-wide index i.
func (gr *Graph) opNode(u, i, op uint32) (uint32, bool) {
	c, ok := gr.callableAt[[2]uint32{u, i}]
	if !ok {
		return 0, false
	}
	f := gr.fns[c]
	if f == nil || f.absent || op >= uint32(len(f.b.Ops.Kind)) {
		return 0, false
	}
	return f.value(op), true
}

func (gr *Graph) addLabel(v uint32, k model.LabelKind) {
	for _, x := range gr.labels[v] {
		if x == k {
			return
		}
	}
	gr.labels[v] = append(gr.labels[v], k)
}

// labelsTextOpen is why a label vals ask (nil: any) is not decided at call n: a text label rule gives it where the
// operand naming the event is written with its literal, and at n that operand is no literal (EffectLabelOpen rows,
// derive across from catalog.TextLabel): the call may carry it or not.
func (gr *Graph) labelsTextOpen(n uint32, vals []uint32) *undecided {
	for _, k := range gr.labelsUndecided[n] {
		if vals == nil || containsU32(vals, uint32(k)) {
			return &undecided{kind: "not_modelled", reason: model.ReasonDynamicCode,
				detail: "the name the call's " + k.String() + " effect is decided by is not a literal at the call"}
		}
	}
	return nil
}

// labelsOpen is why the labels of value n are an open set: n is a call of a language whose unruled library calls
// leave effects open (store.LanguageTable.UnruledOpen, lang.UnruledCallsOpen), into library code no catalogue rule
// describes (noRule: an across gap with no library rows) and labelled by none, so an effect question is undecided
// there (no_rule), never "no effect", even of a kind the language's coverage lists (gql effect_coverage.go answers a
// kind it lists none of, per language; this, per call).
func (gr *Graph) labelsOpen(n uint32) *undecided {
	if gr.Kinds[n] != KindValue || len(gr.labels[n]) > 0 || gr.Op[n] != model.OpCall {
		return nil
	}
	if c := gr.Owner[n]; c == model.NoIndex || int(c) >= len(gr.fns) || gr.fns[c] == nil || !gr.noRule(gr.fns[c], gr.Local(n)) {
		return nil
	}
	if l, ok := gr.languageOf(n); !ok || !gr.langUnruledOpen[l] {
		return nil
	}
	return &undecided{kind: "no_rule", reason: gr.callOpenReason(n),
		detail: "a call into library code no catalogue rule describes: its effects are not known"}
}

// pollingArms are the communication ops of body b's selects that have a default arm: the first op of each SelectArm
// successor of a select block whose successors end with a Default edge. Such an op never waits.
func pollingArms(b *model.Body) map[uint32]bool {
	var out map[uint32]bool
	for blk, ex := range b.Blocks.Exit {
		if ex != model.ExitSelect {
			continue
		}
		sp := b.Blocks.Succs[blk]
		if sp.N == 0 || b.Succs.Kind[sp.Off+sp.N-1] != model.EdgeCDefault {
			continue
		}
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			if b.Succs.Kind[j] != model.EdgeCSelectArm {
				continue
			}
			if arm := b.Blocks.Ops[b.Succs.To[j]]; arm.N > 0 {
				if out == nil {
					out = map[uint32]bool{}
				}
				out[arm.Off] = true
			}
		}
	}
	return out
}

// In a language whose library calls return when their work is done (store.LanguageTable.BlockingIO), a call blocks its
// caller (LabelBlocking) where its rule says it waits: a sleep, a network or store operation (blockingLabels), taking
// a lock (not trying to) or waiting for a group, a done signal or a resource (blockingEvents). In a language whose such
// calls return a promise or future (JavaScript, TypeScript, async Rust) the rule's own LabelBlocking alone says so.
var (
	blockingLabels = map[model.LabelKind]bool{model.LabelSleep: true, model.LabelNetwork: true, model.LabelStore: true}
	blockingEvents = map[model.EventKind]bool{model.EventLockAcquire: true, model.EventRLockAcquire: true, model.EventJoin: true,
		model.EventAcquire: true}
)

// synchronises reports whether call value v, labelled k, orders another goroutine's earlier writes before what
// follows it: a label of syncLabels, an atomic operation only where it observes a value (observes).
func (gr *Graph) synchronises(v uint32, k model.LabelKind) bool {
	return syncLabels[k] && (k != model.LabelAtomic || gr.observes(v))
}

// observes reports whether call value v yields a value (a type other than none or the empty tuple of a call with no
// results): an atomic operation that yields none (a store) observes no other goroutine's write, so nothing another
// goroutine wrote before is ordered before what follows it (the Go memory model: an atomic operation is synchronized
// after the one whose effect it observes).
func (gr *Graph) observes(v uint32) bool {
	f, i, ok := gr.opOf(v)
	if !ok || int(i) >= len(f.b.Ops.Type) {
		return true
	}
	t := f.b.Ops.Type[i]
	if t == model.NoType {
		return false
	}
	ty := &f.b.Types
	return int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeTuple || ty.Members[t].N > 0
}
