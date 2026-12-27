package lang

import (
	"errors"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// sumFrame is the reading of one body: the summarised callable's, or a closure's it makes.
type sumFrame struct {
	z        *OpSummarizer
	sumAcc   *sumAcc
	code     *SummaryCode
	body     *model.Body
	parent   *sumFrame
	params   []sumValue
	recv     sumValue
	captures []*sumValue          // a closure's: the cells of its parent's locals, by capture position
	later    bool                 // the body may run after the summarised callable returned
	quiet    bool                 // the reading of a bound variable's code (opsummary_bound.go): it records no row of any summary
	bound    map[uint32]*sumValue // the cells of the captures bound once read so far, by capture position (nil: not bound)

	vals    []sumValue
	locals  []*sumValue
	slots   map[model.OpIx][]sumValue // the result slots of a call beyond the first
	ret     []sumValue
	returns bool
	needed  []bool
	changed bool
	emit    bool
	cur     model.OpIx // the op being read
	err     error
}

// errSummaryNoFixedPoint is the failure of a body whose value sets did not settle: a defect of this package.
var errSummaryNoFixedPoint = errors.New("the body's values did not settle")

// run reads the body until no value grows, then once more recording the summary's rows (when emit is set).
func (f *sumFrame) run() error {
	b := f.body
	emit := (f.emit || f.parent == nil) && !f.quiet
	f.emit = false
	f.vals, f.locals = make([]sumValue, len(b.Ops.Kind)), make([]*sumValue, len(b.Locals.Name))
	for i := range f.locals {
		f.locals[i] = &sumValue{}
	}
	f.slots = map[model.OpIx][]sumValue{}
	f.needed = neededSummaryOps(b)
	for pass := 0; ; pass++ {
		f.changed = false
		f.pass()
		if f.err != nil {
			return f.err
		}
		if !f.changed {
			break
		}
		if pass > 4*len(b.Ops.Kind)+64 {
			return errSummaryNoFixedPoint
		}
	}
	if emit {
		f.emit = true
		f.pass()
	}
	return f.err
}

// mark records that a value of this frame grew.
func (f *sumFrame) mark() { f.changed = true }

// markCell records that local cell c grew: in this frame, and in every frame it runs inside when c is a cell a
// closure shares with its parent (the parent reads the cell too, and reads its body again).
func (f *sumFrame) markCell(c *sumValue) {
	f.changed = true
	f.sumAcc.cellVer[c]++ // a reading of a closure that could read c no longer stands (sumReading.current)
	for _, s := range f.captures {
		if s == c {
			for x := f.parent; x != nil; x = x.parent {
				x.changed = true
			}
			return
		}
	}
}

// set gives op i the value v.
func (f *sumFrame) set(i model.OpIx, v sumValue, how model.FlowHow) {
	if f.vals[i].grow(v, how) {
		f.mark()
	}
}

// at is the value of operand v (none for an absent operand).
func (f *sumFrame) at(v model.ValIx) sumValue {
	if uint32(v) >= uint32(len(f.vals)) {
		return sumValue{}
	}
	return f.vals[v]
}

// pass reads every op and every exit once.
func (f *sumFrame) pass() {
	b := f.body
	f.ret = nil
	for i := range b.Ops.Kind {
		f.op(model.OpIx(i))
		if f.emit && b.Ops.Panics[i] != 0 {
			f.sumAcc.sum.Panics = true
		}
	}
	f.cur = nestedSite // what an exit hands on is invoked after it
	for blk, exit := range b.Blocks.Exit {
		sp := b.Blocks.Args[blk]
		args := b.Operands[sp.Off : sp.Off+sp.N]
		switch exit {
		case model.ExitReturn:
			f.returns = true
			for slot, a := range args {
				for len(f.ret) <= slot {
					f.ret = append(f.ret, sumValue{})
				}
				v := f.at(model.ValIx(a))
				f.ret[slot].grow(v, model.HowCopy)
				f.escape(v)
			}
		case model.ExitPanic:
			if f.emit {
				f.sumAcc.sum.Panics = true
			}
		case model.ExitInvalid, model.ExitJump, model.ExitBranch, model.ExitSelect, model.ExitNoReturn:
		}
	}
}

// site is the op an invocation read now stands at: the op being read, or nestedSite in a closure.
func (f *sumFrame) site() model.OpIx {
	if f.parent != nil {
		return nestedSite
	}
	return f.cur
}

// op reads op i.
func (f *sumFrame) op(i model.OpIx) {
	f.cur = i
	b := f.body
	o := &b.Ops
	switch o.Kind[i] {
	case model.OpParam:
		p, _ := b.AsParam(i)
		v := sumValue{}
		switch {
		case p.Sub() == model.ParamReceiver:
			v = f.recv
		case int(p.Position()) < len(f.params):
			v = f.params[p.Position()]
		}
		f.set(i, v, model.HowCopy)
		f.store(p.Local(), v)
	case model.OpCaptureIn:
		c, _ := b.AsCaptureIn(i)
		if int(c.Local()) >= len(f.locals) {
			break
		}
		switch {
		case int(c.Position()) < len(f.captures):
			f.locals[c.Local()] = f.captures[c.Position()] // the parent's cell itself: a write on either side is seen on both
		case f.body == f.code.Body:
			cell, ok := f.bound[c.Position()]
			if !ok {
				var err error
				if cell, err = f.z.boundCell(f.code, c.Position()); err != nil {
					if f.err == nil {
						f.err = err
					}
					return
				}
				if f.bound == nil {
					f.bound = map[uint32]*sumValue{}
				}
				f.bound[c.Position()] = cell // one cell for every pass of this reading
			}
			if cell == nil {
				return // a capture not bound once: its value is not established
			}
			f.locals[c.Local()] = cell
		default:
			return
		}
		f.set(i, *f.locals[c.Local()], model.HowCopy)
	case model.OpDefine, model.OpAssign:
		f.store(model.LocalIx(o.A[i]), f.at(model.ValIx(o.B[i])))
	case model.OpUse:
		if l := o.A[i]; int(l) < len(f.locals) {
			f.set(i, *f.locals[l], model.HowCopy)
		}
	case model.OpFieldRead:
		r, _ := b.AsFieldRead(i)
		base := f.at(r.Base())
		f.read(i, base)
		name := f.symName(r.Field())
		if f.constructedMethod(r) {
			f.set(i, sumValue{fns: []sumFn{{static: true, name: name}}}, model.HowCopy)
		}
		for in := range base.in {
			if f.vals[i].of == nil {
				f.vals[i].of = map[sumMember]bool{}
			}
			if m := (sumMember{in: in, name: name}); !f.vals[i].of[m] {
				f.vals[i].of[m] = true
				f.mark()
			}
		}
	case model.OpLoad, model.OpExtract, model.OpTypeAssert:
		v := f.at(model.ValIx(o.A[i]))
		if o.Kind[i] == model.OpExtract {
			if s := f.slots[model.OpIx(o.A[i])]; int(o.B[i]) < len(s) && o.B[i] > 0 {
				v = s[o.B[i]]
			}
		}
		f.set(i, v, model.HowCopy)
	case model.OpElemRead, model.OpSlice:
		f.read(i, f.at(model.ValIx(o.A[i])))
		model.ValueOperands(b, int(i), func(v model.OpIx, _ uint32) { f.set(i, f.at(v), model.HowDerived) })
	case model.OpMerge:
		model.ValueOperands(b, int(i), func(v model.OpIx, _ uint32) { f.set(i, f.at(v), model.HowCopy) })
	case model.OpFieldWrite, model.OpElemWrite, model.OpStore, model.OpCopyMembers, model.OpCopyElems, model.OpAppend, model.OpInvalidate,
		model.OpGlobalWrite, model.OpChanSend:
		f.write(i)
	case model.OpClosure:
		c, _ := b.AsClosure(i)
		key := f.closureKey(c.Callable())
		g := sumFn{closure: key, body: f.code.Closures[key], code: f.code}
		v := sumValue{}
		for _, l := range c.Captures() {
			if int(l) < len(f.locals) {
				g.captures = append(g.captures, f.locals[l])
				v.grow(*f.locals[l], model.HowDerived) // a function made over a value is computed from it
			}
		}
		v.fns, v.may = []sumFn{g}, nil // a call of it runs its body, not what it captured
		f.set(i, v, model.HowCopy)
	case model.OpFuncRef:
		r, _ := b.AsFuncRef(i)
		name, runs := f.refers(r)
		if runs == RunsOwn {
			f.set(i, sumValue{of: map[sumMember]bool{{in: model.InputReceiver, name: name}: true}}, model.HowCopy)
			break
		}
		f.set(i, sumValue{fns: []sumFn{{static: true, outside: runs == RunsOutside, name: name}}}, model.HowCopy)
	case model.OpCall:
		f.call(i)
	case model.OpOpaqueValue, model.OpOpaqueStmt, model.OpOpaqueCall:
		f.opaque(i)
	case model.OpInvalid, model.OpLiteral, model.OpZero, model.OpGlobalRead, model.OpOperator,
		model.OpConvert, model.OpConstructObject, model.OpConstructCollection, model.OpChanMake, model.OpAddrLocal, model.OpAddrGlobal,
		model.OpAddrField, model.OpAddrElem, model.OpIterNext, model.OpIterKey, model.OpIterElem, model.OpRecover, model.OpChanRecv,
		model.OpChanClose, model.OpCleanup, model.OpAwait, model.OpYield, model.OpCatch, model.OpIterDerived:
		// computed from its value operands: a part of one, an operation on them, what one settles to
		model.ValueOperands(b, int(i), func(v model.OpIx, _ uint32) { f.set(i, f.at(v), model.HowDerived) })
	}
}

// constructedMethod reports whether field read r reads a member of the object a construction op yields, of a class
// the front end established (new F() makes an F: the object's type is the class, and the read's symbol names the
// member of that class). Then the member is the class's own: a call of it is a call of the class's method of that
// name, read from the library's code like any static callee (a class declaring no such method opens the summary
// there, as before). Read from any other object, which code a member holds is not established (an instance of a
// subclass, a member replaced).
func (f *sumFrame) constructedMethod(r model.FieldReadView) bool {
	b := f.body
	s, base := r.Field(), r.Base()
	if int(s) >= len(b.Syms.Kind) || b.Syms.Recv[s] == model.NoStr || b.Syms.Pkg[s] == model.NoStr {
		return false
	}
	if k := b.Syms.Kind[s]; k != model.SymMethod && k != model.SymField {
		return false
	}
	if uint32(base) >= uint32(len(b.Ops.Kind)) || b.Ops.Kind[base] != model.OpConstructObject {
		return false
	}
	t := b.Ops.Type[base]
	return t != model.NoType && int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypeNamed
}

// read gives op i a part read from base: computed from what base is computed from, and memory of the inputs base
// is memory of.
func (f *sumFrame) read(i model.OpIx, base sumValue) {
	f.set(i, base, model.HowDerived)
	if f.vals[i].part(base) {
		f.mark()
	}
}

// store adds v to local l's cell.
func (f *sumFrame) store(l model.LocalIx, v sumValue) {
	if int(l) < len(f.locals) && f.locals[l].grow(v, model.HowCopy) {
		f.markCell(f.locals[l])
	}
}

// write reads a write op: its first value operand is the object written, the others what is stored. Memory below
// an input is a write of the summary (from each input the stored values carry, or from none); an object the
// library made then holds what was stored (it is computed from it). A stored closure may run later.
func (f *sumFrame) write(i model.OpIx) {
	var base model.OpIx
	var stored sumValue
	first := true
	model.ValueOperands(f.body, int(i), func(v model.OpIx, _ uint32) {
		if first && f.body.Ops.Kind[i] != model.OpGlobalWrite {
			base, first = v, false
			return
		}
		stored.grow(f.at(v), model.HowCopy)
	})
	f.escape(stored)
	if first {
		return // a write of a library global: no memory of an input
	}
	target := f.vals[base]
	if len(target.below) == 0 {
		f.taint(base, stored)
	} else if f.emit {
		for below := range target.below {
			f.wrote(below, stored)
		}
	}
	if s, ok := model.OpSchemaOf(f.body.Ops.Kind[i]); ok && s.Result {
		f.set(i, target, model.HowDerived)
		f.set(i, stored, model.HowDerived)
	}
}

// wrote records a write below input below of the values stored carries.
func (f *sumFrame) wrote(below int32, stored sumValue) {
	if len(stored.in) == 0 {
		f.sumAcc.writes[SummaryWrite{Below: below, From: model.InputNone}] = true
	}
	for from := range stored.in {
		f.sumAcc.writes[SummaryWrite{Below: below, From: from}] = true
	}
}

// taint makes the object op base yields hold stored: the object, and the local it was read from, are computed from it.
func (f *sumFrame) taint(base model.OpIx, stored sumValue) {
	f.set(base, stored, model.HowDerived)
	if f.body.Ops.Kind[base] == model.OpUse {
		if l := f.body.Ops.A[base]; int(l) < len(f.locals) && f.locals[l].grow(stored, model.HowDerived) {
			f.markCell(f.locals[l])
		}
	}
}

// opaque reads a not-modelled op: the summary is open with the record's reason; its value is computed from its
// inputs.
func (f *sumFrame) opaque(i model.OpIx) {
	b := f.body
	if rec := b.Ops.A[i]; f.emit && int(rec) < len(b.Opaques.Reason) {
		f.sumAcc.opened(b.Opaques.Reason[rec], "")
	}
	model.ValueOperands(b, int(i), func(v model.OpIx, _ uint32) { f.set(i, f.at(v), model.HowDerived) })
}

// refers is the callable reference r runs, and whose code it is.
func (f *sumFrame) refers(r model.FuncRefView) (CalleeName, SummaryRun) {
	name := f.symName(r.Target())
	if d, ok := f.z.src.(SummaryDispatch); ok {
		return d.Runs(f.code.Name, f.body, r, name)
	}
	return name, RunsNamed
}

// symName is symbol s of the body as a callee's identity.
func (f *sumFrame) symName(s model.SymIx) CalleeName {
	y := &f.body.Syms
	if int(s) >= len(y.Name) {
		return CalleeName{}
	}
	at := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return f.body.Strings.At(x)
	}
	name := at(y.Name[s])
	if int(s) < len(y.Overload) && y.Overload[s] != model.NoStr {
		name = at(y.Overload[s]) // one overload of its name: the identity it is keyed by, as link names it (target.callee)
	}
	return CalleeName{Pkg: at(y.Pkg[s]), Recv: at(y.Recv[s]), Name: name}
}

// closureKey is symbol s of the body as the name of a closure.
func (f *sumFrame) closureKey(s model.SymIx) SummaryClosure {
	n := f.symName(s)
	k := SummaryClosure{Pkg: n.Pkg, Recv: n.Recv, Name: n.Name}
	if int(s) < len(f.body.Syms.Ord) {
		k.Ord = f.body.Syms.Ord[s]
	}
	return k
}
