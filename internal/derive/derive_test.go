package derive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

var prov = model.Prov(model.BasisTyped, model.CompletenessExact)

// rng is a deterministic generator (splitmix64): test inputs are reproducible from the seed.
type rng struct{ s uint64 }

func newRng(seed uint64) *rng { return &rng{s: seed} }

func (r *rng) Intn(n int) int {
	r.s += 0x9e3779b97f4a7c15
	z := r.s
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return int((z ^ (z >> 31)) % uint64(n))
}

// typed gives builders of one int type with valid provenance on every op.
type typed struct {
	b   *model.BodyBuilder
	h   model.OpHead
	typ model.TypeIx
}

func newTyped() *typed {
	b := model.NewBodyBuilder()
	ti := b.AddType(model.TypeSpec{Kind: model.TypeBasic, Basic: model.BasicInt, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1})
	return &typed{b: b, h: model.OpHead{Type: ti, Prov: prov}, typ: ti}
}

func (x *typed) eff() model.OpHead { h := x.h; h.Type = model.NoType; return h }

// randomBody builds a body of n blocks over three locals: each block defines, assigns or uses locals at random,
// then jumps, branches or returns to random blocks (loops, joins, irreducible cycles and unreachable blocks all
// occur).
func randomBody(t *testing.T, r *rng, n int) *model.Body {
	t.Helper()
	x := newTyped()
	b, head, eff := x.b, x.h, x.eff()
	locals := make([]model.LocalIx, 3)
	for i := range locals {
		locals[i] = b.AddLocal(b.String(fmt.Sprintf("l%d", i)), x.typ, model.LocalVar, 0, model.Site{})
	}
	lit := b.AddLit(model.LitInt, 1, model.NoStr)
	blocks := make([]model.BlockIx, n)
	for i := range blocks {
		blocks[i] = b.NewBlock()
	}
	for i, blk := range blocks {
		b.StartBlock(blk)
		if i == 0 {
			for _, l := range locals {
				b.Define(eff, model.AssignCopy, l, b.Literal(head, lit, model.NoSym))
			}
		}
		for k := r.Intn(4); k > 0; k-- {
			l := locals[r.Intn(len(locals))]
			switch r.Intn(3) {
			case 0:
				b.Assign(eff, model.AssignCopy, l, b.Literal(head, lit, model.NoSym))
			default:
				b.Use(head, l)
			}
		}
		to := func() model.BlockIx { return blocks[r.Intn(n)] }
		switch r.Intn(5) {
		case 0:
			b.Return(model.Site{}, prov)
		case 1, 2:
			b.Branch(model.Site{}, prov, b.Use(head, locals[0]), to(), to())
		default:
			b.Jump(model.Site{}, prov, model.EdgeCNext, to())
		}
	}
	body, err := b.Finish()
	require.NoError(t, err)
	return body
}

// A group whose work passes the budget stores an absent record for every body, naming the budget and the limit
// (ruling 2 of the slice-4 review): never a partial result, never silence.
func TestBudgetAbsentForWholeGroup(t *testing.T) {
	r := newRng(1)
	in := []Input{{Body: randomBody(t, r, 12)}, {Body: randomBody(t, r, 12), Ord: 1}}
	full := mustGroup(t, in, 1<<40, 0)
	need := uint64(full[0].Head.Work) + uint64(full[1].Head.Work)
	require.Positive(t, need)
	ds := mustGroup(t, in, need-1, uint8(capacity.MaxDeriveWork))
	for _, d := range ds {
		require.Equal(t, model.DeriveAbsent, d.Head.Status)
		require.Equal(t, model.ReasonBudget, d.Head.Reason)
		require.Equal(t, uint8(capacity.MaxDeriveWork), d.Head.Limit)
	}
	ds = mustGroup(t, in, need, uint8(capacity.MaxDeriveWork))
	require.Equal(t, model.DeriveComplete, ds[1].Head.Status)
}

// Work grows near-linearly with body size on long straight-line chains, deep nesting and wide joins: doubling
// the size at most doubles the work per op, plus a log factor's worth of slack.
func TestDeriveCostGrowth(t *testing.T) {
	shapes := map[string]func(n int) *model.Body{
		"chain":    func(n int) *model.Body { return chainBody(t, n, false) },
		"diamonds": func(n int) *model.Body { return chainBody(t, n, true) },
	}
	for name, mk := range shapes {
		var prev float64
		for _, n := range []int{500, 1000, 2000, 4000} {
			body := mk(n)
			d := mustGroup(t, []Input{{Body: body}}, 1<<40, 0)[0]
			require.Equal(t, model.DeriveComplete, d.Head.Status, name)
			per := float64(d.Head.Work) / float64(len(body.Ops.Kind))
			if prev > 0 {
				require.Less(t, per, prev*1.5, "%s: work per op %0.1f at %d after %0.1f", name, per, n, prev)
			}
			prev = per
		}
	}
}

// chainBody is n blocks in sequence assigning and using one local; with diamonds, each step is an if/else join.
func chainBody(t *testing.T, n int, diamonds bool) *model.Body {
	t.Helper()
	x := newTyped()
	b, head, eff := x.b, x.h, x.eff()
	l := b.AddLocal(b.String("x"), x.typ, model.LocalVar, 0, model.Site{})
	lit := b.AddLit(model.LitInt, 1, model.NoStr)
	cur := b.NewBlock()
	b.StartBlock(cur)
	b.Define(eff, model.AssignCopy, l, b.Literal(head, lit, model.NoSym))
	for i := 0; i < n; i++ {
		next := b.NewBlock()
		if diamonds {
			th, el := b.NewBlock(), b.NewBlock()
			b.Branch(model.Site{}, prov, b.Use(head, l), th, el)
			for _, x := range []model.BlockIx{th, el} {
				b.StartBlock(x)
				b.Assign(eff, model.AssignCopy, l, b.Literal(head, lit, model.NoSym))
				b.Jump(model.Site{}, prov, model.EdgeCNext, next)
			}
		} else {
			b.Use(head, l)
			b.Jump(model.Site{}, prov, model.EdgeCNext, next)
		}
		b.StartBlock(next)
	}
	b.Return(model.Site{}, prov, b.Use(head, l))
	body, err := b.Finish()
	require.NoError(t, err)
	return body
}

// fakeUnit settles sub-units like the executor: a panicking work function fails that sub-unit alone with an
// internal failure (the executor's own panic handling is covered by run's T2 tests).
type fakeUnit struct {
	cached map[run.Key][]byte
	limits int
	fuses  []capacity.LimitID // limits reported with OutcomeFuseDefect
	failed []run.Result       // sub-units that failed
}

func (u *fakeUnit) ID() run.UnitID                      { return run.UnitID{} }
func (u *fakeUnit) Profile() *run.Profile               { return nil }
func (u *fakeUnit) Charge(capacity.LimitID, int64) bool { return true }
func (u *fakeUnit) LimitHit(l capacity.LimitID, o run.LimitOutcome) {
	u.limits++
	if o == run.OutcomeFuseDefect {
		u.fuses = append(u.fuses, l)
	}
}
func (u *fakeUnit) Cached(_ model.Stage, k run.Key) ([]byte, bool, error) {
	b, ok := u.cached[k]
	return b, ok, nil
}
func (u *fakeUnit) Wrote(run.Counter, int64) error  { return nil }
func (*fakeUnit) Grow(context.Context, int64) error { return errors.New("fakeUnit: no memory ledger") }
func (*fakeUnit) Shrink(int64) error                { return errors.New("fakeUnit: no memory ledger") }
func (u *fakeUnit) SubReuse(id run.UnitID, key run.Key, _ func([]byte) (bool, error), work func() ([]byte, error)) (run.Result, error) {
	return u.Sub(id, key, work)
}
func (u *fakeUnit) Sub(id run.UnitID, key run.Key, work func() ([]byte, error)) (res run.Result, err error) {
	res.ID = id
	defer func() {
		if p := recover(); p != nil {
			res = run.Result{ID: id, State: run.StateFailed, Err: &run.UnitError{Class: run.ClassInternal,
				Reason: model.ReasonInternalFailure, Message: fmt.Sprint(p)}}
			err = nil
		}
	}()
	out, werr := work()
	var ue *run.UnitError
	if errors.As(werr, &ue) {
		res = run.Result{ID: id, State: run.StateFailed, Err: ue}
		u.failed = append(u.failed, res)
		return res, nil
	}
	if werr != nil {
		return res, werr
	}
	res.State, res.Output = run.StateDone, out
	u.cached[key] = out
	return res, nil
}

// partOf builds a body part of one file holding the given top-level callables (no closures).
func partOf(t *testing.T, bodies []*model.Body) []byte {
	t.Helper()
	fb := model.NewFileBuilder(model.FileHeader{Class: model.CodeClassSource, Cond: model.NoCond, Access: model.DeclaredAccessStated}, []uint32{0})
	fb.SetPath("a.src", "p")
	for i := range bodies {
		d := fb.AddDecl(model.DeclSpec{Kind: model.DeclCallable, Sub: uint8(model.CallableFunction), Parent: model.NoDecl,
			Name: fb.String(fmt.Sprintf("f%d", i)), Recv: model.NoStr, Type: model.NoType, Cond: model.NoCond,
			Value: model.NoLit, Target: model.NoSym, Site: model.Site{Start: 0, End: 1}, Prov: prov})
		fb.AddCallable(d, 0, model.Hash{}, model.Hash{}, model.RoleNone, 0)
	}
	f, err := fb.Finish()
	require.NoError(t, err)
	bl := store.NewBuilder(store.KindBody, store.NewStamps(1))
	require.NoError(t, bl.Add(store.SecFile, 0, 0, f))
	for i, b := range bodies {
		require.NoError(t, bl.Add(store.SecBody, 0, uint32(i), b))
	}
	out, err := bl.Bytes()
	require.NoError(t, err)
	return out
}

// A group whose derivation panics stores absent records (InternalFailure) for its bodies alone; the other groups
// of the part are derived, and the part unit completes.
func TestDerivePanicFailsOneGroup(t *testing.T) {
	r := newRng(3)
	bodies := []*model.Body{randomBody(t, r, 5), randomBody(t, r, 5), randomBody(t, r, 5)}
	part := partOf(t, bodies)
	key := store.AddrOf(part)
	u := &fakeUnit{cached: map[run.Key][]byte{run.Key(key): part}}
	v, err := Version()
	require.NoError(t, err)
	derivePanics = func(label string) {
		if label == "a.src:f1" {
			panic("injected")
		}
	}
	defer func() { derivePanics = nil }()
	pb, err := store.Parse(part)
	require.NoError(t, err)
	out, err := derivePart(u, "u", 0, pb, v, facts{})
	require.NoError(t, err)
	rec, err := Counts(out)
	require.NoError(t, err)
	blob, ok := u.cached[run.Key(rec.Head.Key)]
	require.True(t, ok)
	b, err := store.Parse(blob)
	require.NoError(t, err)
	states := map[uint32]model.DerivedHead{}
	for i, e := range b.Entries() {
		if e.Kind != store.SecDerived {
			continue
		}
		var d model.Derived
		require.NoError(t, b.View(i, store.SecDerived, &d))
		states[e.Key] = d.Head
	}
	require.Len(t, states, 3)
	require.Equal(t, model.DeriveComplete, states[0].Status)
	require.Equal(t, model.DeriveAbsent, states[1].Status)
	require.Equal(t, model.ReasonInternalFailure, states[1].Reason)
	require.Equal(t, model.DeriveComplete, states[2].Status)
	counts, err := rec.Counts.Counts(&rec.Strings)
	require.NoError(t, err)
	require.Equal(t, int64(1), counts[run.CountKey{Counter: run.CountBodiesAbsent, Detail: model.ReasonInternalFailure.String()}])
}

// Two function groups with identical bodies share one cached derivation, and each keeps its own rows: the derived
// sections are keyed by the group's rows, not by the rows of the group that settled the cache first.
func TestIdenticalGroupsKeepTheirRows(t *testing.T) {
	r := newRng(5)
	body := randomBody(t, r, 4)
	part := partOf(t, []*model.Body{body, body})
	u := &fakeUnit{cached: map[run.Key][]byte{}}
	v, err := Version()
	require.NoError(t, err)
	pb, err := store.Parse(part)
	require.NoError(t, err)
	out, err := derivePart(u, "u", 0, pb, v, facts{})
	require.NoError(t, err)
	rec, err := Counts(out)
	require.NoError(t, err)
	b, err := store.Parse(u.cached[run.Key(rec.Head.Key)])
	require.NoError(t, err)
	var rows []uint32
	for _, e := range b.Entries() {
		if e.Kind == store.SecDerived {
			rows = append(rows, e.Key)
		}
	}
	require.Equal(t, []uint32{0, 1}, rows)
}

// A function group's cached derivation is shared by every group with the same key (identical bodies in another
// file, row or part), so its bytes may hold only what the key names: the same body at row 1 of one part and row 0
// of another settles byte-identical group outputs, whichever settles first (R6: width-independent output).
func TestGroupOutputIndependentOfRow(t *testing.T) {
	r := newRng(7)
	body, other := randomBody(t, r, 4), randomBody(t, r, 3)
	groupOutputs := func(bodies []*model.Body) map[run.Key][]byte {
		u := &fakeUnit{cached: map[run.Key][]byte{}}
		v, err := Version()
		require.NoError(t, err)
		pb, err := store.Parse(partOf(t, bodies))
		require.NoError(t, err)
		_, err = derivePart(u, "u", 0, pb, v, facts{})
		require.NoError(t, err)
		return u.cached
	}
	atRow1, atRow0 := groupOutputs([]*model.Body{other, body}), groupOutputs([]*model.Body{body})
	shared := 0
	for k, b := range atRow0 {
		if a, ok := atRow1[k]; ok {
			shared++
			require.True(t, bytes.Equal(a, b), "group output under key %x differs between rows", k[:4])
		}
	}
	require.Equal(t, 1, shared, "the body's group is the one key both parts settle")
}

// mustGroup is Group for a test whose bodies fit their stored widths.
func mustGroup(t *testing.T, in []Input, maxWork uint64, limit uint8) []*model.Derived {
	t.Helper()
	ds, err := Group(in, maxWork, limit)
	require.NoError(t, err)
	return ds
}

// mustOne is one for a test whose body fits its stored widths.
func mustOne(t *testing.T, x Input, sib siblings, w *work) *model.Derived {
	t.Helper()
	d, err := one(x, sib, w)
	require.NoError(t, err)
	return d
}

// A function group's cached derivation is shared by every group with the same key, and its key names only the facts
// of the callees the group's bodies call (facts.digest), so its output may depend on no other fact of its part: the
// same body in a part whose facts name an unrelated never-returning callee, and in a part with no facts, settles
// byte-identical group outputs. Which part settles the shared key first depends on the run's schedule (its width),
// so a dependence makes a width-1 and a width-8 generation differ (the body's Work counted its ops in
// one part and not the other).
func TestGroupOutputIndependentOfPartFacts(t *testing.T) {
	r := newRng(11)
	body := randomBody(t, r, 4)
	unrelated := newFacts()
	unrelated.known[model.KeyHash{0xfe, 0xed}] = model.LeaveProcessExit
	unrelated.unknown[model.KeyHash{0xbe, 0xef}] = model.ReasonMissingDependency
	unrelated.catches[model.KeyHash{0xca, 0xfe}] = true
	groupOutputs := func(fs facts) map[run.Key][]byte {
		u := &fakeUnit{cached: map[run.Key][]byte{}}
		v, err := Version()
		require.NoError(t, err)
		pb, err := store.Parse(partOf(t, []*model.Body{body}))
		require.NoError(t, err)
		_, err = derivePart(u, "u", 0, pb, v, fs)
		require.NoError(t, err)
		return u.cached
	}
	none, other := groupOutputs(newFacts()), groupOutputs(unrelated)
	shared := 0
	for k, b := range none {
		if a, ok := other[k]; ok && len(a) > 0 {
			shared++
			require.True(t, bytes.Equal(a, b), "group output under key %x differs with the part's unrelated facts", k[:4])
		}
	}
	require.NotZero(t, shared, "the body's group settles one key in both parts")
}
