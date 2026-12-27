package link

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// A unit's parameter-class portion (PortionStep): what the parameter classes (ParamStep) read of one unit, from its
// first-round link output and its bodies alone, so an edit redoes the portion of the unit it changed and no other.
// Per direct call of a repository callable it holds the form of each argument bound by position (the classes the
// body makes it of, as the body names them, the caller's own parameters it is, or open); the creations of a
// callable's value; the handings of such a value to a library call whose catalogue rule invokes it (the rule
// registrations: the call, its rules and the argument are all the unit's own); the member calls and member reads on
// a parameter; and each body's positional parameter count. What a unit's facts cannot hold stays with ParamStep:
// which callee unit a call names (canonical positions), whether a class's package is the repository's (the
// generation's modules), which callables a library rule invokes (every unit's registrations), the callers the call
// layer closes, and the nominal overrides (the merged hierarchy's linearisation: params_overrides.go).

// paramPortion is one unit's portion. Rows name bodies and callees by their index in Bodies and Callees; rows are in
// the order of the unit's link call rows, member rows and arities in body key order, then op order.
type paramPortion struct {
	Bodies    []model.KeyHash `json:"b,omitempty"`
	Callees   []calleeRef     `json:"e,omitempty"`
	Fallback  bool            `json:"f,omitempty"` // a call names a fallback node or the opaque sink
	Calls     []argCall       `json:"c,omitempty"`
	Creations []creationRow   `json:"n,omitempty"`
	Regs      []regRow        `json:"g,omitempty"`
	Members   []memberRow     `json:"m,omitempty"` // member calls on a parameter (read only when Fallback)
	Reads     []memberRow     `json:"r,omitempty"` // member reads on a parameter, not the callee of a call
	Arity     []arityRow      `json:"a,omitempty"` // bodies declaring a positional parameter
}

// calleeRef is a callable a row names: its link unit's identity and its key.
type calleeRef struct {
	Unit OverrideUnit  `json:"u"`
	Key  model.KeyHash `json:"k"`
}

// argCall is a direct call (static, exact, of a repository callable) of body Body at op Op, and per position the
// form of the argument bound to it (argAt): Args stops at the first position no argument is bound to by position.
// NoBody: the call's body is not among the unit's linkable bodies.
type argCall struct {
	Body   uint32    `json:"b"`
	Op     uint32    `json:"o"`
	Callee uint32    `json:"e"`
	NoBody bool      `json:"x,omitempty"`
	Args   []argForm `json:"a,omitempty"`
}

// argForm is a valueForm as stored.
type argForm struct {
	Classes []className `json:"c,omitempty"`
	Params  []uint32    `json:"p,omitempty"`
	Open    bool        `json:"o,omitempty"`
}

// creationRow is the creation, at op Op of body Body, of callable Callee's value.
type creationRow struct {
	Body   uint32 `json:"b"`
	Op     uint32 `json:"o"`
	Callee uint32 `json:"e"`
}

// regRow is one handing of callable Callee's value, created at op Op of body Body, to a library call whose rule
// invokes it: the class the invocation passes each parameter (nil: none stated) and the error handler parameter count
// of the rule's wiring (0: none).
type regRow struct {
	Body        uint32               `json:"b"`
	Op          uint32               `json:"o"`
	Callee      uint32               `json:"e"`
	Passed      []*catalog.ClassName `json:"p,omitempty"`
	ErrorParams uint8                `json:"x,omitempty"`
}

// memberRow is a member named Name, called or read at op Op of body Body on the body's parameter at Pos.
type memberRow struct {
	Body uint32 `json:"b"`
	Op   uint32 `json:"o"`
	Pos  uint32 `json:"p"`
	Name string `json:"n"`
}

// arityRow is body Body's count of positional parameters.
type arityRow struct {
	Body   uint32 `json:"b"`
	Params uint32 `json:"p"`
}

// PortionStep plans the parameter-class portions over the first round's link outputs (links): a unit per build unit
// whose link unit did not fail, keyed by its link output, its bodies and the versions it requires of external
// packages (its catalogue lookups: a changed rule redoes its link unit, whose output records the rules' digests).
func PortionStep(in Input, links []run.Result) (run.Step, error) {
	st, err := stamp()
	if err != nil {
		return run.Step{}, err
	}
	if len(links) != len(in.Units) {
		return run.Step{}, fmt.Errorf("%d units but %d link results", len(in.Units), len(links))
	}
	out := run.Step{Stage: model.StageLink, Phase: "param portions", Memory: capacity.ResolveMemory}
	for i := range in.Units {
		i, u := i, &in.Units[i]
		out.Units = append(out.Units, run.Spec{
			ID:      run.UnitID{Step: model.StageLink, Kind: run.UnitBuildUnit, Name: "params " + u.Name},
			Cost:    unitCost(u),
			Library: isLibrary(u),
			Key: func([]run.Result) (run.Key, error) {
				if links[i].State == run.StateFailed {
					return run.KeyOf(append([][]byte{[]byte("link param portion, link failed"), []byte(links[i].Err.Reason.String())}, partsOf(u)...)...), nil
				}
				parts := append(append([][]byte{[]byte("link param portion"), links[i].Output}, st...), partsOf(u)...)
				req, _ := requiredOf(&u.Rec)
				pkgs := make([]string, 0, len(req))
				for p := range req {
					pkgs = append(pkgs, p)
				}
				sort.Strings(pkgs)
				for _, p := range pkgs {
					parts = append(parts, []byte(p), []byte(req[p]))
				}
				return run.KeyOf(parts...), nil
			},
			Work: func(ctx context.Context, ru run.Unit, _ []run.Result) ([]byte, error) {
				if links[i].State == run.StateFailed {
					return nil, run.Fail(run.ClassInternal, model.ReasonInternalFailure, "%s: its link unit failed (%v)", u.Name, links[i].Err.Reason)
				}
				p, err := paramPortionOf(ctx, ru, in, i, links[i].Output)
				if err != nil {
					return nil, err
				}
				return putPortion(ctx, ru, in.Reader, p)
			},
			Reuse: func(out []byte) (run.ReuseCheck, error) {
				a, err := portionAddr(out)
				if err != nil {
					return run.ReuseCheck{}, err
				}
				hs := blobsHeld(a)
				ok, err := has(in.Reader, hs)
				return run.GoneUnless(ok, hs), err
			},
			Holds: func(out []byte) ([][32]byte, error) {
				a, err := portionAddr(out)
				if err != nil {
					return nil, err
				}
				return blobsHeld(a), nil
			},
		})
	}
	return out, nil
}

// putPortion stores portion p, its facts verbatim as the one section of a unit-output blob (store.KindUnitOutputs,
// store.SecUnitOutput: content-addressed, an unchanged portion is not rewritten), and returns the unit's output: the
// blob's address. The output is a fixed head, so the run holds O(units) of the step whatever the rows.
func putPortion(ctx context.Context, ru run.Unit, rd store.Reader, p *paramPortion) ([]byte, error) {
	facts, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	b := store.NewBuilder(store.KindUnitOutputs, store.NewStamps(0))
	b.AddRaw(store.Entry{Kind: store.SecUnitOutput, CRC: crc32.Checksum(facts, crc32.MakeTable(crc32.Castagnoli))}, facts)
	data, err := b.Bytes()
	if err != nil {
		return nil, err
	}
	a := store.AddrOf(data)
	found, err := rd.Source.Has(ctx, rd.Project, a)
	if err != nil {
		return nil, &run.ToolError{Err: err}
	}
	if !found {
		if err := rd.Source.Put(ctx, rd.Project, a, bytes.NewReader(data)); err != nil {
			return nil, &run.ToolError{Err: err}
		}
		// what this run wrote is its report's, never the unit's output (run.Unit.Wrote)
		if err := errors.Join(ru.Wrote(run.CountLinkBlobsWritten, 1), ru.Wrote(run.CountLinkBytesWritten, int64(len(data)))); err != nil {
			return nil, err
		}
	}
	return a[:], nil
}

// portionAddr is the blob address a PortionStep output names.
func portionAddr(out []byte) (store.Addr, error) {
	var a store.Addr
	if len(out) != len(a) {
		return a, fmt.Errorf("%w: a parameter-class portion output of %d bytes", store.ErrCorrupt, len(out))
	}
	copy(a[:], out)
	return a, nil
}

// readPortion reads the portion a PortionStep output names.
func readPortion(ctx context.Context, rd store.Reader, out []byte) (*paramPortion, error) {
	a, err := portionAddr(out)
	if err != nil {
		return nil, err
	}
	m, err := rd.Source.Open(ctx, rd.Project, a)
	if err != nil {
		return nil, &run.ToolError{Err: fmt.Errorf("opening parameter-class portion %s: %w", a, err)}
	}
	i, ok := m.First(store.SecUnitOutput)
	if !ok {
		return nil, errors.Join(fmt.Errorf("%w: parameter-class portion %s without its section", store.ErrCorrupt, a), m.Close())
	}
	facts, err := m.Section(i)
	if err != nil {
		return nil, errors.Join(err, m.Close())
	}
	var p paramPortion
	if err := json.Unmarshal(facts, &p); err != nil {
		return nil, errors.Join(fmt.Errorf("%w: parameter-class portion %s: %w", store.ErrCorrupt, a, err), m.Close())
	}
	return &p, m.Close()
}

// paramPortionBuilder assembles one unit's portion.
type paramPortionBuilder struct {
	p       *paramPortion
	bodies  map[model.KeyHash]uint32
	callees map[calleeRef]uint32
}

func (b *paramPortionBuilder) body(k model.KeyHash) uint32 {
	if x, ok := b.bodies[k]; ok {
		return x
	}
	x := uint32(len(b.p.Bodies))
	b.p.Bodies = append(b.p.Bodies, k)
	b.bodies[k] = x
	return x
}

func (b *paramPortionBuilder) callee(c calleeRef) uint32 {
	if x, ok := b.callees[c]; ok {
		return x
	}
	x := uint32(len(b.p.Callees))
	b.p.Callees = append(b.p.Callees, c)
	b.callees[c] = x
	return x
}

// paramPortionOf builds unit u's portion from its link output out and its bodies.
func paramPortionOf(ctx context.Context, ru run.Unit, in Input, u int, out []byte) (p *paramPortion, err error) {
	fns, _, release, err := unitBodies(ctx, ru, in.Reader, &in.Units[u])
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, release()) }()
	bs := make(map[model.KeyHash]*fn, len(fns))
	for _, f := range fns {
		bs[f.key] = f
	}
	forms := map[model.KeyHash]*bodyForms{}
	formsOf := func(f *fn) *bodyForms {
		bf, ok := forms[f.key]
		if !ok {
			bf = newBodyForms(f)
			forms[f.key] = bf
		}
		return bf
	}
	b := &paramPortionBuilder{p: &paramPortion{}, bodies: map[model.KeyHash]uint32{}, callees: map[calleeRef]uint32{}}
	v, err := openLink(ctx, in.Reader, out)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", in.Units[u].Name, err)
	}
	o := v.tables
	c := &o.Calls
	var names map[nameKey]declName
	var libSites []libSite
	created := map[callOp]uint32{} // a creation op → the callable whose value it makes
	for i, k := range c.Kind {
		id := unitAt(&o.Units, &o.Strings, c.Dst[i].Unit)
		if id.kind == model.LinkUnitFallback || id.kind == model.LinkUnitOpaque {
			// a call naming a fallback node or the opaque sink: a member call on an untyped value may be one
			b.p.Fallback = true
			continue
		}
		if k != model.EdgeKStatic || c.Src[i].Unit != 0 {
			continue
		}
		at := callOp{body: c.Src[i].Key, op: c.Src[i].Sub}
		if c.Aux[i]&model.AuxCreation != 0 {
			e := b.callee(calleeRef{Unit: overrideUnit(id), Key: c.Dst[i].Key})
			created[at] = e
			b.p.Creations = append(b.p.Creations, creationRow{Body: b.body(at.body), Op: at.op, Callee: e})
			continue
		}
		if id.kind == model.LinkUnitLibrary && c.Aux[i]&(model.AuxAlternative|model.AuxImplicit|model.AuxIterate) == 0 {
			if names == nil {
				names = outputNames(o)
			}
			if callee, ok := libraryCallee(names, nameKey{c.Dst[i].Unit, c.Dst[i].Key}, id.path); ok {
				libSites = append(libSites, libSite{site: callSite{unit: u, body: at.body, op: at.op}, callee: callee})
			}
			continue
		}
		if c.Prov[i].Compl != model.CompletenessExact || c.Aux[i]&(model.AuxAlternative|model.AuxImplicit|model.AuxIterate) != 0 {
			continue
		}
		ac := argCall{Body: b.body(at.body), Op: at.op, Callee: b.callee(calleeRef{Unit: overrideUnit(id), Key: c.Dst[i].Key})}
		if f := bs[at.body]; f == nil {
			ac.NoBody = true
		} else {
			bf := formsOf(f)
			for pos := uint32(0); ; pos++ {
				arg, ok := argAt(f, at.op, pos)
				if !ok {
					break
				}
				vf := bf.of(arg)
				ac.Args = append(ac.Args, argForm{Classes: vf.classes, Params: vf.params, Open: vf.open})
			}
		}
		b.p.Calls = append(b.p.Calls, ac)
	}
	if err := v.close(); err != nil {
		return nil, err
	}
	required, _ := requiredOf(&in.Units[u].Rec)
	b.p.Regs = ruleRegistrations(in.Catalog, required, bs, libSites, created, b)
	keys := make([]model.KeyHash, 0, len(bs))
	for k := range bs {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, c int) bool { return string(keys[a][:]) < string(keys[c][:]) })
	for _, k := range keys {
		f := bs[k]
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		bf := formsOf(f)
		ops := &f.body.Ops
		if b.p.Fallback {
			for i := range ops.Kind {
				name, recv, ok := memberCallSite(f, i)
				if !ok {
					continue
				}
				if pos, ok := bf.paramPos(recv); ok {
					b.p.Members = append(b.p.Members, memberRow{Body: b.body(k), Op: uint32(i), Pos: pos, Name: name})
				}
			}
		}
		callees := map[uint32]bool{} // the member reads a call calls: member calls (memberCallSite), not reads
		for i, kind := range ops.Kind {
			if kind == model.OpCall && ops.IndirectCall(i) {
				callees[uint32(ops.A[i])] = true
			}
		}
		for i := range ops.Kind {
			name, base, ok := memberReadSite(f, i)
			if !ok || callees[uint32(i)] {
				continue
			}
			if pos, ok := bf.paramPos(base); ok {
				b.p.Reads = append(b.p.Reads, memberRow{Body: b.body(k), Op: uint32(i), Pos: pos, Name: name})
			}
		}
		if n := positionalParams(f); n > 0 {
			b.p.Arity = append(b.p.Arity, arityRow{Body: b.body(k), Params: n})
		}
	}
	return b.p, nil
}
