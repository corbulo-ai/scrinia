package across

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Which uses of a value give it to other code. An object created here is private
// at a site only when every use of it that reaches the site is one listed here as unable to give it away; a use that
// is not listed gives it away. TestEveryUseIsDecided holds the table to the model: every value slot of every op kind
// has an entry.

// use is what an op does with the value in one of its operand slots.
type use uint8

const (
	useUndecided use = iota // no entry: the value is given away
	useGives                // other code has the value from the op on
	useKeeps                // the op can give the value to nobody: it reads it, or its own value or a cell the index follows has it
	useStated               // useKeeps unless which code the op runs for its operand is not established (openCode)
	useMember               // an access of a member: runsAccessor decides
	useKey                  // a value that selects a cell: plainKey decides
	useCall                 // a call's operand: callGives decides
	useBound                // the receiver of a function reference: given when the reference binds it
	useAwaited              // an awaited value: given unless its fulfilled value is what is read (readsFulfilled)
	useIterated             // the source of an iteration: given when the iteration calls it
)

// extraSlot is a kind's entry for the values of its Extra operands.
const extraSlot = 3

// uses is the table: per op kind, what the op does with the values in its A, B and C slots and its Extra operands. A
// slot that holds no value (model.OpSchema) has no entry. The storage of the locals a closure captures is given by the
// closure (exposingSets): a capture is a local, no value slot.
var uses = [...][4]use{
	model.OpDefine:      {1: useKeeps}, // a local has it: its later uses are uses of the same object
	model.OpAssign:      {1: useKeeps},
	model.OpGlobalWrite: {1: useGives}, // a package variable is everybody's
	// a value written into an object is what that object's cells hold: raise gives it away with the object
	model.OpFieldRead:  {0: useMember},
	model.OpFieldWrite: {0: useMember, 2: useMember}, // a setter has the value as well
	model.OpElemRead:   {0: useMember, 1: useKey},
	model.OpElemWrite:  {0: useMember, 1: useKey, 2: useMember},
	model.OpStore:      {0: useKeeps, 1: useKeeps},
	model.OpLoad:       {0: useKeeps}, // reads through an address
	model.OpAddrField:  {0: useKeeps}, // its value is an interior object, and giving that away gives its parents (upward)
	model.OpAddrElem:   {0: useKeeps, 1: useKey},
	model.OpInvalidate: {0: useKeeps, 1: useKey}, // removes elements
	// the op's own value is the operand, a part of it, or holds it: the value's uses decide
	model.OpSlice:               {0: useKeeps, 1: useKey, 2: useKey, extraSlot: useKey},
	model.OpAppend:              {0: useKeeps, extraSlot: useKeeps},
	model.OpCopyElems:           {0: useKeeps, 1: useKeeps}, // element by element, from one collection's cells into another's
	model.OpExtract:             {0: useKeeps},
	model.OpMerge:               {extraSlot: useKeeps},
	model.OpTypeAssert:          {0: useKeeps},
	model.OpConstructCollection: {0: useKey, 1: useKey, extraSlot: useKeeps}, // the elements are written into the collection's cells
	model.OpChanMake:            {0: useKey},
	model.OpOperator:            {0: useStated, 1: useStated, extraSlot: useStated},
	model.OpConvert:             {0: useStated},
	model.OpCall:                {0: useCall, 1: useCall, extraSlot: useCall},
	model.OpOpaqueCall:          {1: useCall, extraSlot: useCall},
	model.OpFuncRef:             {1: useBound},
	model.OpIterNext:            {0: useIterated},
	model.OpIterKey:             {0: useKeeps}, // the operand is the iteration's step, whose source IterNext has
	model.OpIterElem:            {0: useKeeps},
	model.OpIterDerived:         {0: useKeeps},              // an object's member names, a string's code points: the language computes them
	model.OpChanSend:            {0: useKeeps, 1: useGives}, // who receives has the value; the channel is had by who had it
	model.OpChanRecv:            {0: useKeeps},
	model.OpChanClose:           {0: useKeeps},
	model.OpAwait:               {0: useAwaited},
	model.OpYield:               {0: useGives}, // who resumes the generator has it
	// a member copy writes every member of its destination (Dst) from the same member of its source: a read of a
	// destination member after it reads the copy op (its other-code node), where the reader carries the member's key on
	// to the source. The source's members are read, by their getters where they have one
	model.OpCopyMembers: {0: useGives, 1: useMember},
	model.OpOpaqueValue: {extraSlot: useGives},
	model.OpOpaqueStmt:  {extraSlot: useGives},
}

// useOf is the table's entry for the value in slot of an op of kind k.
func useOf(k model.OpKind, slot uint32) use {
	if int(k) >= len(uses) {
		return useUndecided
	}
	return uses[k][min(slot, extraSlot)]
}

// exposes are the operands op i gives to other code: every value operand, but for those its use keeps here (uses).
func (a *fn) exposes(i int) []model.Operand {
	var xs []model.Operand
	runs := a.runsCode(i) // the callable its operand's type chooses has every operand
	model.ValueOperands(a.b, i, func(v model.OpIx, slot uint32) {
		a.w.Add(1)
		if runs || a.gives(i, model.Operand(v), slot) {
			xs = append(xs, model.Operand(v))
		}
	})
	if a.b.Ops.Kind[i] == model.OpCall && a.keeps[i] != nil {
		for n, x := range a.b.PackedElems(model.OpIx(i)) {
			a.w.Add(1)
			if a.heldGiven(i, model.PackedSlot(uint32(len(a.extra(i))), uint32(n))) {
				xs = append(xs, x)
			}
		}
	}
	return xs
}

// gives reports whether op i, running no callable its operand's type chooses, gives value v in slot to other code.
func (a *fn) gives(i int, v model.Operand, slot uint32) bool {
	ops := &a.b.Ops
	switch useOf(ops.Kind[i], slot) {
	case useKeeps:
		return false
	case useStated, useMember, useIterated:
		return a.runsOwn(i)
	case useKey:
		return !a.plainKey(v)
	case useCall:
		return a.callGives(i, slot)
	case useBound:
		// a method named as a call's callee is no value, and the call has its receiver; one read unbound has none
		f := model.FuncRefForm(ops.Sub[i])
		return f != model.FuncRefMethod && f != model.FuncRefUnbound
	case useAwaited:
		return !a.readsFulfilled(i)
	case useUndecided, useGives:
	}
	return true
}

// openReasons are why an op is Open when the code it runs for an operand is not established. An op Open for another
// reason, or for none (a language whose ops run no code of the program), is Open in what it names, not in what it runs.
var openReasons = map[model.Reason]bool{model.ReasonOpenDispatch: true, model.ReasonMissingType: true,
	model.ReasonMissingDependency: true, model.ReasonNotBuilt: true}

// openCode reports whether which code op i runs for its operands is not established.
func (a *fn) openCode(i int) bool {
	p := a.b.Ops.Prov[i]
	return p.Compl == model.CompletenessOpen && openReasons[p.Why]
}

// runsOwn reports whether op i may run code of its operand's own that no mark on it states (runsCode): its value is then
// what that code gives.
func (a *fn) runsOwn(i int) bool {
	switch useOf(a.b.Ops.Kind[i], 0) {
	case useStated:
		return a.openCode(i)
	case useMember:
		return a.runsAccessor(i)
	case useIterated:
		return a.runsIterator(i)
	case useUndecided, useGives, useKeeps, useKey, useCall, useBound, useAwaited:
	}
	return a.b.Ops.Kind[i] == model.OpCopyMembers && a.runsAccessor(i)
}

// runsUnmarked reports whether op i may run code of an operand's own that no mark states: its base's or value's
// (runsOwn), or a key's. Other code may have written by the time it ends (otherCode).
func (a *fn) runsUnmarked(i int) bool {
	if a.runsOwn(i) {
		return true
	}
	keys := false
	model.ValueOperands(a.b, i, func(v model.OpIx, slot uint32) {
		a.w.Add(1)
		keys = keys || useOf(a.b.Ops.Kind[i], slot) == useKey && !a.plainKey(model.Operand(v))
	})
	return keys
}

// memberNames are the names of the members a function writes; unstated: it also writes members it does not name (a copy
// of an object's members, a write by a run-time key, code that is not modeled).
type memberNames struct {
	names    map[model.StrIx]bool
	unstated bool
}

// mayBeWrittenHere reports whether the value op i gives, running code no mark states, could be taken for one this
// function made: any op's but a read of a member this function writes nowhere, whose value comes from outside the
// function whether an accessor gives it or the object holds it.
func (a *fn) mayBeWrittenHere(i int) bool {
	ops := &a.b.Ops
	if ops.Kind[i] != model.OpFieldRead {
		return true
	}
	if a.memberWrites == nil {
		w := &memberNames{names: map[model.StrIx]bool{}}
		for j, k := range ops.Kind {
			a.w.Add(1)
			if k == model.OpFieldWrite {
				w.names[a.b.Syms.Name[ops.B[j]]] = true
			}
			w.unstated = w.unstated || k == model.OpElemWrite || k == model.OpCopyMembers || k == model.OpOpaqueStmt
		}
		a.memberWrites = w
	}
	return a.memberWrites.unstated || a.memberWrites.names[a.b.Syms.Name[ops.B[i]]]
}

// callGives reports whether call op i gives the operand in slot: every operand of a call that runs code this function
// does not see (a deferred call's from its defer statement: the callee runs at a cleanup op later). A library call whose
// rules state what it keeps gives only what it retains (libraryKeeps); a call where a local's storage ends gives what the
// storage holds (raise), never the storage.
func (a *fn) callGives(i int, slot uint32) bool {
	switch o := &a.b.Ops; {
	case slot == 0:
		return true // the callee
	case o.Kind[i] == model.OpCall && o.Flags[i]&model.OpStorageEnd != 0:
		return false
	case o.Kind[i] == model.OpCall && a.keeps[i] != nil:
		return a.heldGiven(i, slot)
	}
	return true
}

// unknownType reports a type the body does not establish: none, one that could not be resolved, any value.
func (a *fn) unknownType(t model.TypeIx) bool {
	k := a.kind(t)
	if k == model.TypeBasic {
		b := a.b.Types.Basic[t]
		return b == model.BasicAny || b == model.BasicUnknown
	}
	return k == model.TypeInvalid || k == model.TypeUnresolved
}

// plainKeyKinds are the type kinds whose values select a cell by what they are, running no code of the program: an
// address, a channel, an aggregate held in place compared cell by cell.
var plainKeyKinds = map[model.TypeKind]bool{model.TypePointer: true, model.TypeChan: true, model.TypeStruct: true,
	model.TypeArray: true}

// plainKey reports whether value v selects a cell without running code of the program (a conversion to text, a hash or a
// comparison method of its own): a primitive by its type or by how the code makes it, and in a language that has values
// besides references to objects, an address or an aggregate too. A language may state it of every key (model.UnitPlainKeys).
func (a *fn) plainKey(v model.Operand) bool {
	if a.sem&model.UnitPlainKeys != 0 {
		return true
	}
	t := a.typeOf(v)
	switch k := a.kind(t); {
	case k == model.TypeBasic && !a.unknownType(t) && a.b.Types.Basic[t] != model.BasicObject, k == model.TypeLiteral:
		return true
	case plainKeyKinds[k] && a.sem&(model.UnitUndefined|model.UnitReferenceObjects) == 0:
		return true
	}
	return a.provenPrimitive(uint32(v))
}

// runsAccessor reports whether member access i may run a getter, a setter or an index method that no mark on the op
// states. A language whose types are checked states every accessor (model.OpOverloadable); an element access of its that is
// Open may be an index method of a type it does not establish, unless the collection is made here (madeCollection). In one whose types are not, a member may be an
// accessor of the object whatever type names it, unless the object is made here and what makes it says the member is
// none: a literal that defines no accessor, a collection, a function, or an instance of the very class the value is typed by,
// whose declaration of the member the op names.
func (a *fn) runsAccessor(i int) bool {
	ops := &a.b.Ops
	if a.sem&model.UnitUndefined == 0 {
		elem := ops.Kind[i] == model.OpElemRead || ops.Kind[i] == model.OpElemWrite
		return elem && a.openCode(i) && !a.madeCollection(ops.A[i])
	}
	base := ops.A[i]
	if ops.Kind[i] == model.OpCopyMembers {
		base = ops.B[i]
	}
	return a.someMade(base, func(made int) bool { return !a.plainMember(i, base, made) })
}

// someMade reports whether some object value v may be is one an object construction of this function makes and is asks
// for, or v's origins are not known. Before the first solve no origins are: it is then whether any is that is asks for,
// and the memory planned with that answer is planned again with the solve's (guessed).
func (a *fn) someMade(v model.Operand, is func(made int) bool) bool {
	if a.org == nil {
		for i, k := range a.b.Ops.Kind {
			a.w.Add(1)
			if k == model.OpConstructObject && is(i) {
				a.guessed = true
				return true
			}
		}
		return false
	}
	s := a.of(v)
	if _, open := a.org.ss.isOpen(s); open {
		return true
	}
	for _, m := range a.org.ss.at(s) {
		a.w.Add(1)
		if ob := a.org.os.rows[m]; ob.kind == model.ObjAlloc && a.b.Ops.Kind[ob.op] == model.OpConstructObject && is(int(ob.op)) {
			return true
		}
	}
	return false
}

// madeCollection reports whether every object value v may be is a collection this function makes (a literal, a make): its
// elements are read and written by the language itself, by no index method. A declared type is no proof of it: the
// language may not check it, and an instance of a class derived from the collection has that type too. Before the first
// solve no origins are known: the answer is then no, and the memory planned with it is planned again (guessed).
func (a *fn) madeCollection(v model.Operand) bool {
	if a.org == nil {
		for _, k := range a.b.Ops.Kind {
			a.w.Add(1)
			if k == model.OpConstructCollection {
				a.guessed = true
				break
			}
		}
		return false
	}
	s := a.of(v)
	if _, open := a.org.ss.isOpen(s); open {
		return false
	}
	made := a.org.ss.at(s)
	for _, m := range made {
		a.w.Add(1)
		if ob := a.org.os.rows[m]; ob.kind != model.ObjAlloc || a.b.Ops.Kind[ob.op] != model.OpConstructCollection {
			return false
		}
	}
	return len(made) > 0
}

// calledSources are the iteration sources whose steps call the iterated value, or may.
var calledSources = map[model.IterSource]bool{model.IterInvalid: true, model.IterFunction: true, model.IterProtocol: true,
	model.IterAsyncProtocol: true, model.IterUnknown: true}

// runsIterator reports whether iteration step i may call the iterated value or a method of it, where no mark on the op
// states one: a function ranged over, an iteration by protocol that is Open, and, in a language whose declared types the
// run time does not check, an object made here that is only typed a collection.
func (a *fn) runsIterator(i int) bool {
	ops := &a.b.Ops
	switch {
	case ops.IteratesFunction(i):
		return true
	case calledSources[model.IterSource(ops.Sub[i])]:
		return a.openCode(i)
	}
	return a.sem&model.UnitUndefined != 0 && a.someMade(ops.A[i], func(int) bool { return true })
}

// plainMember reports whether the member access i names on value base is no accessor of the object op made creates.
func (a *fn) plainMember(i int, base model.Operand, made int) bool {
	ops := &a.b.Ops
	t := ops.Type[made]
	if a.unknownType(t) {
		// a literal: its accessors are the ones it defines; an object of a class the body does not establish may have any
		return model.ObjectForm(ops.Sub[made]) == model.ObjectPointer && !a.definesAccessor()[uint32(made)]
	}
	k := ops.Kind[i]
	return a.typeOf(base) == t && (k == model.OpFieldRead || k == model.OpFieldWrite) && a.b.Syms.Recv[ops.B[i]] != model.NoStr
}

// definesAccessor are the object literals that define a getter or a setter, or may: the definition writes the half under
// its own identity, a method's, where a member is written under a field's; code that is not modeled may define any on an
// object it has, or give it a prototype that does (computed once).
func (a *fn) definesAccessor() map[uint32]bool {
	if a.accessors == nil {
		a.accessors = map[uint32]bool{}
		o := &a.b.Ops
		for i, k := range o.Kind {
			a.w.Add(1)
			if k == model.OpFieldWrite && a.b.Syms.Kind[o.B[i]] != model.SymField {
				a.accessors[uint32(o.A[i])] = true
			}
			if k == model.OpOpaqueStmt {
				model.ValueOperands(a.b, i, func(v model.OpIx, _ uint32) { a.accessors[uint32(v)] = true })
			}
		}
	}
	return a.accessors
}
