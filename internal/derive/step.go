package derive

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// limits are the limits a derive part reads: the work fuse of a function group; noReturnLimits a never-returns
// unit's.
var (
	limits         = []capacity.LimitID{capacity.MaxDeriveWork}
	noReturnLimits = []capacity.LimitID{capacity.NoReturnWork}
)

// maxWork is the derive budget of one function group (capacity.MaxDeriveWork); tests lower it.
var maxWork = uint64(capacity.Constant(capacity.MaxDeriveWork))

// noReturnWork is the work fuse of one never-returns unit (capacity.NoReturnWork); tests lower it.
var noReturnWork = uint64(capacity.Constant(capacity.NoReturnWork))

// Step plans the Derive step. Units 0..n-1 are the never-returns units (noreturn.go): one per group of build units
// that name each other's declarations in a cycle (a single build unit when there is no cycle, which is the common
// case), each depending on the never-returns units of the units its members' code names (store.UnitRecord.Imports),
// so they run in import order. Then one unit per body part, depending on its build unit's never-returns unit and
// keyed on the part's address and the never-returns facts its calls name; its work maps the part once and settles
// one sub-unit per function group, then caches the part's derived blob as a Publish sub-unit. Its output is a
// store.DerivedRecord (the blob's address and key, and counters). base is the catalogue's never-returning callees,
// catches its callees that stop the panics raised inside their call (a part's key names them: they cover its calls).
// A part unit's cached output is reused only while present reports its derived blob in the store or settled in the
// run cache with its address (store.Reader.Present); one whose blob is neither is derived again.
// It returns the step, n, and per build unit (in units' order) its never-returns unit (a row of 0..n-1).
func Step(units []store.Unit, rd store.Reader, present func(key, addr store.Addr) (bool, error), base NoReturn, ruled Ruled,
	catches Catches) (st run.Step, n int, groupOf []int, err error) {
	v, err := Version()
	if err != nil {
		return run.Step{}, 0, nil, fmt.Errorf("derive version: %w", err)
	}
	cv := capacity.KeyOf(limits...)
	st = run.Step{Stage: model.StageDerive, Memory: capacity.ResolveMemory}
	// A named unit without a record (its resolve failed) is no dependency: the language translates a call into it
	// as an opaque call (its callee unknown, MissingDependency), which cuts nothing; the pipeline counts it.
	t, s := store.IdentityTable(units)
	imports := make([][]int, len(units))
	for i, u := range units {
		imports[i], _ = u.Imports(t, s)
	}
	baseDigest := append(base.canonical(), ruled.canonical()...)
	nr, groupOf, pos := noReturnUnits(units, imports, rd, base, ruled, v)
	st.Units = append(st.Units, nr...)
	for i, u := range units {
		for k, a := range u.Rec.Parts.Addr {
			u, k, a := u, k, a
			key := u.Rec.Parts.Key[k]
			// A part whose build unit's never-returns unit failed knows the catalogue's callees only: every other
			// static call it makes has an unknown status, with that failure's reason.
			partOf := func(deps []run.Result) (*model.NoReturnPartFacts, error) {
				if len(deps) != 1 {
					return nil, fmt.Errorf("%s: %d never-returns dependencies", u.Name, len(deps))
				}
				if deps[0].State == run.StateFailed {
					return nil, nil
				}
				return partFacts(deps[0].Output, pos[i], k)
			}
			st.Units = append(st.Units, run.Spec{
				ID:      run.UnitID{Step: model.StageDerive, Kind: run.UnitPart, Name: fmt.Sprintf("%s#%d", u.Name, k)},
				Deps:    []int{groupOf[i]},
				Cost:    int64(u.Rec.Parts.Size[k]) * 4,
				Library: u.Rec.Head.Origin == model.CodeOriginLibrary,
				Key: func(deps []run.Result) (run.Key, error) {
					f, err := partOf(deps)
					if err != nil {
						return run.Key{}, err
					}
					ks := [][]byte{[]byte("derive part"), v[:], cv, a[:]}
					if f == nil {
						ks = append(ks, []byte("never-returns failed "+deps[0].Err.Reason.String()), baseDigest)
					} else {
						ks = append(ks, f.Digest[:])
					}
					ks = append(ks, catches.canonical())
					return run.KeyOf(ks...), nil
				},
				Work: func(ctx context.Context, ru run.Unit, deps []run.Result) ([]byte, error) {
					f, err := partOf(deps)
					if err != nil {
						return nil, err
					}
					part, release, err := rd.Read(ctx, ru, fmt.Sprintf("%s#%d", u.Name, k), key, a)
					if err != nil {
						return nil, err
					}
					var fs facts
					if f == nil {
						fs, err = catalogueOnly(part, base, ruled, deps[0].Err.Reason)
					} else {
						fs = factSet(f)
					}
					fs.catches = catches
					if err == nil {
						var out []byte
						out, err = derivePart(ru, u.Name, k, part, v, fs)
						return out, errors.Join(err, release())
					}
					return nil, errors.Join(err, release())
				},
				Reuse: func(output []byte) (run.ReuseCheck, error) {
					r, err := Counts(output)
					if err != nil {
						return run.ReuseCheck{}, err
					}
					ok, err := present(r.Head.Key, r.Head.Addr)
					return run.GoneUnless(ok, nil), err
				},
			})
		}
	}
	return st, len(nr), groupOf, nil
}

// catalogueOnly is the facts of a part whose build unit's never-returns unit failed: the catalogue's callees its
// calls name, every other static callee unknown with reason, and the deferred library callees the catalogue has a
// rule of, which do not recover.
func catalogueOnly(part *store.Blob, base NoReturn, ruled Ruled, reason model.Reason) (facts, error) {
	fs := newFacts()
	for i, e := range part.Entries() {
		if e.Kind != store.SecBody {
			continue
		}
		var b model.Body
		if err := part.View(i, store.SecBody, &b); err != nil {
			return fs, err
		}
		for op := range b.Ops.Kind {
			if d, ok := deferredStatic(&b, op); ok && ruled[d] {
				fs.recover[d] = false
			}
			c, ok := StaticCallee(&b, op)
			switch {
			case !ok:
			case base[c] != model.LeaveInvalid:
				fs.known[c] = base[c]
			default:
				fs.unknown[c] = reason
			}
		}
	}
	return fs, nil
}

// group is one function group of a part with its bodies' inputs and the facts they name (facts.named), which the
// inputs carry and the group's key digests.
type group struct {
	FunctionGroup
	ins   []Input
	facts facts
}

func derivePart(ru run.Unit, unit string, k int, part *store.Blob, v [32]byte, set facts) ([]byte, error) {
	groups, err := groupsOf(part, set)
	if err != nil {
		return nil, err
	}
	cv := capacity.KeyOf(limits...)
	out := store.NewBuilder(store.KindDerived, store.NewStamps(0))
	// The blob names the part it derives, so two parts with identical bodies (a package and its test variant)
	// have distinct derived blobs, each owned by one unit.
	pa := store.AddrOf(part.Bytes())
	if err := out.Add(store.SecDerivedOf, 0, 0, &store.DerivedOf{Part: pa}); err != nil {
		return nil, err
	}
	groupMax := int64(0)
	for _, g := range groups {
		digest, err := g.facts.canonical()
		if err != nil {
			return nil, err
		}
		parts := [][]byte{[]byte("derive group"), v[:], cv, digest}
		for i, s := range g.Secs {
			b, err := part.Section(s)
			if err != nil {
				return nil, err
			}
			parts = append(parts, []byte(strconv.Itoa(int(g.ins[i].Ord))+" "+strconv.Quote(g.ins[i].Name)+" "+strconv.Itoa(int(g.ins[i].Lines))+" "+strconv.Itoa(int(g.ins[i].Nesting))+
				" "+strconv.Itoa(int(g.ins[i].Sem))), b)
			for _, c := range g.ins[i].Cond {
				parts = append(parts, c[:])
			}
		}
		key := run.KeyOf(parts...)
		id := run.UnitID{Step: model.StageDerive, Kind: run.UnitFunction, Name: unit + " " + g.Label}
		res, err := ru.Sub(id, key, func() ([]byte, error) { return deriveGroup(g) })
		if err != nil {
			return nil, err
		}
		work, err := addGroup(out, g, res, ru)
		if err != nil {
			return nil, err
		}
		groupMax = max(groupMax, work)
	}
	data, err := out.Bytes()
	if err != nil {
		return nil, err
	}
	ref, err := store.SettleBlob(ru, run.UnitID{Step: model.StagePublish, Kind: run.UnitPart, Name: fmt.Sprintf("derived %s#%d", unit, k)}, data)
	if err != nil {
		return nil, err
	}
	return record(data, ref.Key, groupMax)
}

// FunctionGroup is one function group of a body part: a callable and every closure nested in it (its declaration's
// parent chain), in the part's section order. Rows are its bodies' rows of file File, Secs their sections in the
// part, Label the group's name (file:callable).
type FunctionGroup struct {
	File  uint32
	Rows  []uint32
	Secs  []int
	Label string
}

// Groups groups a part's bodies by function (the one grouping derive per function and derive across share); it
// returns the part's declaration fragments by file too.
func Groups(part *store.Blob) ([]FunctionGroup, map[uint32]*model.FileFragment, error) {
	files := map[uint32]*model.FileFragment{}
	for i, e := range part.Entries() {
		if e.Kind == store.SecFile {
			var f model.FileFragment
			if err := part.View(i, store.SecFile, &f); err != nil {
				return nil, nil, err
			}
			files[e.File] = &f
		}
	}
	byRoot := map[[2]uint32]int{}
	var out []FunctionGroup
	for i, e := range part.Entries() {
		if e.Kind != store.SecBody {
			continue
		}
		f, ok := files[e.File]
		if !ok || int(e.Key) >= len(f.Callables.Decl) {
			return nil, nil, fmt.Errorf("%w: body %d/%d has no declaration", store.ErrCorrupt, e.File, e.Key)
		}
		root := rootDecl(f, f.Callables.Decl[e.Key])
		g, ok := byRoot[[2]uint32{e.File, uint32(root)}]
		if !ok {
			label := fmt.Sprintf("file %d row %d", e.File, e.Key)
			if name := f.Decls.Name[root]; name != model.NoStr {
				label = f.Strings.At(name)
			}
			g = len(out)
			byRoot[[2]uint32{e.File, uint32(root)}] = g
			out = append(out, FunctionGroup{File: e.File, Label: f.Strings.At(f.Header.Path) + ":" + label})
		}
		out[g].Rows, out[g].Secs = append(out[g].Rows, e.Key), append(out[g].Secs, i)
	}
	return out, files, nil
}

// groupsOf is a part's function groups with their inputs: each closure's ordinal and line span.
func groupsOf(part *store.Blob, set facts) ([]*group, error) {
	fgs, files, err := Groups(part)
	if err != nil {
		return nil, err
	}
	out := make([]*group, len(fgs))
	for n, fg := range fgs {
		g := &group{FunctionGroup: fg}
		f := files[fg.File]
		for i, row := range fg.Rows {
			var b model.Body
			if err := part.View(fg.Secs[i], store.SecBody, &b); err != nil {
				return nil, err
			}
			d, ord, name := f.Callables.Decl[row], uint32(0), ""
			if model.CallableKind(f.Decls.Sub[d]) == model.CallableClosure {
				ord = f.Decls.Ord[d]
				if n := f.Decls.Name[d]; n != model.NoStr {
					name = f.Strings.At(n)
				}
			}
			cond, err := declConjuncts(f, d)
			if err != nil {
				return nil, err
			}
			g.ins = append(g.ins, Input{Body: &b, Ord: ord, Name: name, Lines: model.CallableLines(f, int(row)),
				Nesting: f.Callables.Nesting[row], Cond: cond, Sem: f.Header.Semantics})
		}
		// The group derives from the facts its bodies name alone: its cached output is shared by every group of its
		// key in any part, so it may read nothing of the part's other facts.
		bodies := make([]*model.Body, len(g.ins))
		for i := range g.ins {
			bodies[i] = g.ins[i].Body
		}
		g.facts = set.named(bodies)
		for i := range g.ins {
			x := &g.ins[i]
			x.NoReturn, x.Unknown, x.Conds = g.facts.known, g.facts.unknown, g.facts.cond
			x.Recover, x.RecoverAlways, x.Catches = g.facts.recover, g.facts.always, g.facts.catches
		}
		out[n] = g
	}
	return out, nil
}

// derivePanics, when set by a test, runs before each group's derivation with the group's label (failure
// injection, T2).
var derivePanics func(label string)

// deriveGroup derives a group and stores one section per body, keyed by its position in the group: the output is
// cached under the group's key and shared by every group with that key (identical bodies at other rows, files or
// parts), so it holds nothing the key does not name; addGroup keys each section by this group's row.
func deriveGroup(g *group) ([]byte, error) {
	if derivePanics != nil {
		derivePanics(g.Label)
	}
	ds, err := Group(g.ins, maxWork, uint8(capacity.MaxDeriveWork))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", g.Label, err)
	}
	if len(ds) > 0 && ds[0].Head.Status == model.DeriveAbsent && ds[0].Head.Reason == model.ReasonBudget {
		// A fuse trip is a defect of the index: the group's sub-unit fails alone; addGroup stores its bodies'
		// derived facts Absent with the reason (never partial).
		return nil, run.Fail(run.ClassInternal, model.ReasonBudget, "%s: the derivation passed the MaxDeriveWork fuse", g.Label)
	}
	b := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	for i, d := range ds {
		if err := b.Add(store.SecDerived, 0, uint32(i), d); err != nil {
			return nil, err
		}
	}
	return b.Bytes()
}

// addGroup copies a settled group's sections into the derived part, or, when the group failed, an absent record
// per body naming the failure (never silent). It returns the group's work.
func addGroup(out *store.Builder, g *group, res run.Result, ru run.Unit) (int64, error) {
	if res.State == run.StateFailed {
		limit := uint8(0)
		if res.Err.Reason == model.ReasonBudget {
			// The MaxDeriveWork fuse stopped the group: a defect of the index, reported as a fuse trip.
			limit = uint8(capacity.MaxDeriveWork)
			ru.LimitHit(capacity.MaxDeriveWork, run.OutcomeFuseDefect)
		}
		for _, r := range g.Rows {
			if err := out.Add(store.SecDerived, g.File, r, Absent(res.Err.Reason, limit)); err != nil {
				return 0, err
			}
		}
		return 0, nil
	}
	b, err := store.Parse(res.Output)
	if err != nil {
		return 0, err
	}
	work := int64(0)
	if len(b.Entries()) != len(g.Rows) {
		return 0, fmt.Errorf("%w: group %s has %d bodies but %d derived sections", store.ErrCorrupt, g.Label, len(g.Rows), len(b.Entries()))
	}
	for i := range b.Entries() {
		// in this code's layout: a group reused from an earlier run keeps the layout that wrote it (store.Blob.OwnSection)
		e, data, err := b.OwnSection(i)
		if err != nil {
			return 0, err
		}
		// A group with the same bodies elsewhere (another file, row or part) shares the cached output: its sections
		// are in the group's order, each keyed by its position, and each is this group's body at that position.
		e.File, e.Key = g.File, g.Rows[i]
		out.AddRaw(e, data)
		var d model.Derived
		if err := b.View(i, store.SecDerived, &d); err != nil {
			return 0, err
		}
		work += int64(d.Head.Work)
	}
	return work, nil
}
