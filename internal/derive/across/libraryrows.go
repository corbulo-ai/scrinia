package across

import (
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// libRow is one hop of a library callee's rule at a call (model.AcrossLibrary).
type libRow struct {
	call     model.OpIx
	end      model.LibraryEnd
	from, to uint32
	slot     uint32 // callback ends: the parameter or result position in the invoked function
	how      model.FlowHow
	pass     model.PassKind
	source   model.InputSource
	field    model.KeyHash
	flags    model.LibraryFlags
	ref      model.RuleRef
	reads    []key              // the keys of the read accesses below From the row gives the call (libraryReads, cellAccesses)
	depth    uint8              // a declared cell's depth below its operand (catalog.Hop.Depth): 0 or 1, under the operand's objects
	when     model.CallbackWhen // callback rows: when the callee invokes the function (catalog.Hop.When)
	// candidate: the row is the declared callee's at a call resting on a type the run time does not check
	// (uncheckedRows): the callee may be another, so a write it states never replaces its cell
	candidate bool
	// member: the member of an operand the row's position is, loaded by its name first (catalog.Hop.Member): a
	// callback row's whose function is that member (invokesMember), or a member-part row's whose elements or keys it
	// reads or writes (memberPart); empty otherwise
	member string
}

// invokesMember reports whether row r invokes a function value that is a member of its operand (model.AcrossLibrary
// .InvokesMember).
func (r *libRow) invokesMember() bool { return r.member != "" && model.InvocationEnd(r.end) }

// memberPart reports whether row r reads or writes a part of a member (model.AcrossLibrary.MemberPart).
func (r *libRow) memberPart() bool { return r.member != "" && !model.InvocationEnd(r.end) }

// invokedSlot is the operand a callback row r invokes the function of (a result row: From; a callback or a parameter
// row: To).
func (r libRow) invokedSlot() uint32 {
	if r.end == model.EndCallbackResult {
		return r.from
	}
	return r.to
}

// memberLoads gives library call op i the read of each member its member callback rows invoke the function of
// (catalog.Callback.MemberOf), once per operand and member (memberLoad, shared with every other load of it at the
// call): a field read under the operand at the call (the member's variable, as the repository's own reads of it).
// The value the read gives is the row's Invoked set (memberInvoked).
func (a *fn) memberLoads(rows []libRow) {
	for n := range rows {
		a.w.Add(1)
		r := &rows[n]
		if r.end != model.EndCallback || !r.invokesMember() {
			continue
		}
		if x, ok := a.memberLoad(r, int(r.call), r.to); ok {
			r.reads = append(r.reads, x.key)
			a.shareLoad(int(r.call), x)
		}
	}
}

// memberInvoked is library row r's Invoked (model.AcrossLibrary.Invoked): for a member callback row, the value of
// the call's read of the member under the operand (memberLoads); NoIndex for any other row and where no read is made.
func (a *fn) memberInvoked(r libRow) model.SetID {
	if !r.invokesMember() || a.sem&model.UnitNamedMembers == 0 {
		return model.SetID(model.NoIndex)
	}
	k, slot := a.memberVar(r.member), r.invokedSlot()
	for xi, x := range a.m.acc[r.call] {
		a.w.Add(1)
		if !x.write && x.slot == slot && x.key == k && x.under == 0 {
			return a.org.xv[r.call][xi]
		}
	}
	return model.SetID(model.NoIndex)
}

// operandSlots are the operand slots of call op i that endpoint e of a rule with summary s names (Origins.Operand
// numbering: 1 the receiver, 3+k argument k): the receiver's when the call has one, an argument's when the call
// passes it; for the variadic parameter its elements — each element of the slice the call packs (model.PackedSlot),
// the slice a spread call passes (its rows take an element of it: spreadElement), none for the nil a call passes
// when it packs nothing.
func (a *fn) operandSlots(i int, e catalog.Endpoint, s *catalog.Summary) []uint32 {
	if a.methodExpr(i) {
		return a.methodExprSlots(i, e, s)
	}
	switch e.Kind {
	case model.PositionReceiver:
		if a.valid(a.b.Ops.B[i]) {
			return []uint32{1}
		}
	case model.PositionArg:
		n := uint32(len(a.extra(i)))
		if k := a.b.FirstKeyword(model.OpIx(i)); k >= 0 {
			// keyword arguments follow the positional ones and bind the parameter their keyword names: an endpoint
			// is passed by name when the call names its keyword, and positionally only before the first keyword
			if j, ok := a.b.KeywordArg(model.OpIx(i), e.Keyword); ok && e.Keyword != "" {
				return []uint32{3 + j}
			}
			n = uint32(k)
		}
		if e.Keyword != "" && e.Index >= s.Params && e.Index != catalog.LastFuncIndex {
			return nil // a parameter past the positional ones is passed by its name alone: a spread doesn't hold it
		}
		if e.Index == catalog.LastFuncIndex {
			if k, found, known := a.lastFunc(i); found && known {
				return []uint32{3 + uint32(k)}
			}
			return nil // none passed, or the call site does not say which argument it is (catalog.Undecided: a gap)
		}
		if k := a.b.FirstSpread(model.OpIx(i)); k >= 0 && uint32(e.Index) >= uint32(k) {
			return []uint32{3 + uint32(k)} // every argument from the spread on: spreadElement makes the row's pass PassFromPosition
		}
		if s.Variadic && e.Index+1 == s.Params && a.unpacked(i) {
			// a language that passes the trailing arguments one by one (no packed slice): each is an element, up to
			// a spread, which stands for the arguments from it on
			k := a.b.FirstSpread(model.OpIx(i))
			end := n
			if k >= 0 {
				end = uint32(k)
			}
			var out []uint32
			for j := uint32(e.Index); j < end; j++ {
				a.w.Add(1)
				out = append(out, 3+j)
			}
			if k >= 0 {
				out = append(out, 3+uint32(k))
			}
			return out
		}
		if s.Variadic && e.Index+1 == s.Params {
			if a.b.Ops.Kind[i] != model.OpCall || uint32(e.Index)+1 != n {
				return nil // the call passes no argument at the variadic position (one value per parameter)
			}
			if a.b.Ops.Flags[i]&model.OpSpread != 0 {
				return []uint32{3 + n - 1}
			}
			elems := a.b.PackedElems(model.OpIx(i))
			out := make([]uint32, len(elems))
			for k := range elems {
				a.w.Add(1)
				out[k] = model.PackedSlot(n, uint32(k))
			}
			return out
		}
		if uint32(e.Index) < n {
			return []uint32{3 + uint32(e.Index)}
		}
	case model.PositionInvalid, model.PositionResult, model.PositionWhole:
	}
	return nil
}

// methodExpr reports whether call op i calls a method by path with its receiver as the first argument
// (model.FuncRefMethodExpr: Rust's Rc::clone(&a), <T as Trait>::m(x)), as link binds it.
func (a *fn) methodExpr(i int) bool {
	o := &a.b.Ops
	if o.Kind[i] != model.OpCall || a.valid(o.B[i]) || len(a.extra(i)) == 0 {
		return false
	}
	c := o.A[i]
	return a.valid(c) && o.Kind[c] == model.OpFuncRef && model.FuncRefForm(o.Sub[c]) == model.FuncRefMethodExpr
}

// methodExprSlots are operandSlots for a call by path (methodExpr): the receiver is argument 0's slot and the
// rule's argument k is the call's argument k+1; one trailing argument per element of a variadic parameter, as a call
// of a language that passes them one by one (unpacked); none past the call's arguments.
func (a *fn) methodExprSlots(i int, e catalog.Endpoint, s *catalog.Summary) []uint32 {
	n := uint32(len(a.extra(i)))
	switch e.Kind {
	case model.PositionReceiver:
		return []uint32{3}
	case model.PositionArg:
		if e.Index == catalog.LastFuncIndex {
			if k, found, known := a.lastFunc(i); found && known && k > 0 {
				return []uint32{3 + uint32(k)}
			}
			return nil
		}
		j := uint32(e.Index) + 1
		if s.Variadic && e.Index+1 == s.Params {
			var out []uint32
			for ; j < n; j++ {
				a.w.Add(1)
				out = append(out, 3+j)
			}
			return out
		}
		if j < n {
			return []uint32{3 + j}
		}
	case model.PositionInvalid, model.PositionResult, model.PositionWhole:
	}
	return nil
}

// libraryRows are the hops the rules of the function's library callees state, per live call in op order: per value
// relation into a result one row per source operand (EndResult); per value relation into an argument or the
// receiver one row per written operand and source operand (EndMemory); per write with no relation into its target
// one row with no source — some input of the call, not stated which (PassAnyInput), or made by the library when
// the call has no other input; per result or written memory holding a value from outside the program one row
// (PassExternal). A rule that is not complete also has the call's gap row (gaps).
func (a *fn) libraryRows(calls Calls, lib *Library) ([]libRow, error) {
	o := &a.b.Ops
	var rows []libRow
	for i, k := range o.Kind {
		a.w.Add(1)
		if k != model.OpCall || !a.live[i] {
			continue
		}
		for _, key := range calls.LibCall[model.OpIx(i)] {
			a.w.Add(1)
			c, ok := calls.Callees[key]
			if !ok {
				return nil, fmt.Errorf("%w: call op %d names library callee %x, which link's rows do not name", store.ErrCorrupt, i, key[:4])
			}
			rule, _ := lib.Rule(c.Name)
			if rule == nil {
				continue
			}
			rs := a.readRows(i, rule, lib)
			if rule.Summary != nil {
				rs = append(rs, a.ruleRows(i, rule, lib)...)
			}
			if c.Assumed { // the rule is applied at a version it was not read at: every row says so
				for n := range rs {
					a.w.Add(1)
					rs[n].flags |= model.LibVersionAssumed
				}
			}
			rows = append(rows, rs...)
		}
		rows = append(rows, a.uncheckedRows(i, calls, lib)...)
		// a call through a repository interface's dispatch node whose candidates include library declarations (a
		// library interface converted to it, a library type implementing it): each one's rule states what that
		// candidate does, a candidate's rows beside the others' (the call's dispatch says it is one of a set, and an
		// open set's gap stays the call's)
		for _, lc := range calls.Candidates[model.OpIx(i)] {
			a.w.Add(1)
			if rule, _ := lib.Rule(lc); rule != nil && rule.Summary != nil {
				rows = append(rows, a.ruleRows(i, rule, lib)...)
			}
		}
		if a.contractHolds(model.OpIx(i), calls) {
			// a rule of the method the call names that is its contract states what every implementation does
			// (context.Context.Done, Vm.envOr); the node's candidates are link's, and an open row's gap stays the call's
			if callee, ok := methodCallee(a.b, i); ok {
				if rule := lib.Method(callee); rule != nil && rule.Summary != nil && rule.Contract {
					rows = append(rows, a.ruleRows(i, rule, lib)...)
				}
			}
		}
		if rule := a.valueRule(i, lib); rule != nil {
			a.w.Add(1)
			for _, h := range catalog.Hops(rule.Summary, valuePositions{callPositions{a: a, i: i}}) {
				a.w.Add(1)
				rows = append(rows, libRow{call: model.OpIx(i), end: h.End, from: h.From, to: h.To, slot: h.Slot, how: h.How,
					pass: a.spreadElement(i, rule.Summary, h.From, h.Pass), source: h.Source, field: h.Field, flags: h.Flags, ref: rule.Ref, when: h.When,
					member: h.Member})
			}
		}
	}
	if lib.rejectionKey != (model.KeyHash{}) {
		for n := range rows { // a row naming the rejection cell says so: what it carries is no settled value
			a.w.Add(1)
			if rows[n].flags&model.LibFieldPath != 0 && rows[n].field == lib.rejectionKey {
				rows[n].flags |= model.LibRejection
			}
		}
	}
	return rows, nil
}

// contractHolds reports whether the contract of the method call op names says what the call does: no library callee's own rule
// applies, and the call goes to a dispatch node, or its row is open (the library's files are not held, or are of a version its
// rules were not read at). A row that rests on a declared type the run time does not check has uncheckedRows instead.
func (a *fn) contractHolds(op model.OpIx, calls Calls) bool {
	if len(calls.LibCall[op]) > 0 {
		return false
	}
	if calls.Dispatch[op] {
		return true
	}
	for _, r := range calls.Open[op] {
		a.w.Add(1)
		if r.Reason == model.ReasonUncheckedType {
			return false
		}
	}
	return len(calls.Open[op]) > 0
}

// methodCallee is the catalogue identity of the method call op i of body b names by its callee reference (a
// call through an interface names the interface's method); ok false for a call of a value or of a function.
func methodCallee(b *model.Body, i int) (catalog.Callee, bool) {
	o := &b.Ops
	c := o.A[i]
	if o.Kind[i] != model.OpCall || c == model.NoOperand || int(c) >= len(o.Kind) || o.Kind[c] != model.OpFuncRef {
		return catalog.Callee{}, false
	}
	s := model.SymIx(o.A[c])
	if s == model.NoSym || int(s) >= len(b.Syms.Kind) || b.Syms.Pkg[s] == model.NoStr || b.Syms.Recv[s] == model.NoStr || b.Syms.Name[s] == model.NoStr {
		return catalog.Callee{}, false
	}
	overload := ""
	if b.Syms.Overload[s] != model.NoStr {
		overload = b.Strings.At(b.Syms.Overload[s])
	}
	return catalog.Callee{Pkg: b.Strings.At(b.Syms.Pkg[s]), Recv: b.Strings.At(b.Syms.Recv[s]), Name: catalogueName(b.Strings.At(b.Syms.Name[s]), overload)}, true
}

// typeCallee is the catalogue identity of the named function type of the value call op i of body b calls (a call
// of a function value, not of a declaration): the type as a package-level name; ok false for any other call.
func typeCallee(b *model.Body, i int) (catalog.Callee, bool) {
	pkg, name, ok := b.CalledType(model.OpIx(i))
	return catalog.Callee{Pkg: pkg, Name: name}, ok
}

// valueRule is the rule of the named function type of the value call op i calls (context.CancelFunc: calling the
// value cancels the context it is bound to); nil when the call names a declaration or the type has no rule.
func (a *fn) valueRule(i int, lib *Library) *Rule {
	callee, ok := typeCallee(a.b, i)
	if !ok {
		return nil
	}
	if rule, _ := lib.Rule(callee); rule != nil && rule.Summary != nil {
		return rule
	}
	return nil
}

// ruleRows are the rows of one rule at call op i: the rule's hops (catalog.Hops) in the call's operand slots, and the
// value the promise it makes settles to when the rule states none (madeFulfilled).
func (a *fn) ruleRows(i int, rule *Rule, lib *Library) []libRow {
	hops := catalog.Hops(rule.Summary, callPositions{a: a, i: i})
	if h, ok := a.madeFulfilled(i, rule.Summary, hops, lib); ok {
		hops = append(hops, h)
	}
	rows := make([]libRow, 0, len(hops))
	for _, h := range hops {
		a.w.Add(1)
		if a.sem&model.UnitEventLoop != 0 && (h.End == model.EndCallback || h.End == model.EndMethod) && h.Flags&model.LibLater != 0 {
			h.Flags |= model.LibQueued // the language runs a later invocation from the caller's event loop
		}
		rows = append(rows, libRow{call: model.OpIx(i), end: h.End, from: h.From, to: h.To, slot: h.Slot, how: h.How,
			pass: a.spreadElement(i, rule.Summary, h.From, h.Pass), source: h.Source, field: h.Field, flags: h.Flags, ref: rule.Ref, depth: h.Depth, when: h.When,
			member: h.Member})
	}
	return rows
}

// readRows are the rows of the declared cells the roles of rule name below an operand of call op i, and of what an operand
// points at where a role is of that (catalog.OperandRole.Pointed), once each: what the callee reads there for its own use,
// as the call finds it (model.EndRead).
func (a *fn) readRows(i int, rule *Rule, lib *Library) []libRow {
	var rows []libRow
	for _, r := range a.rolesAt(i, rule.Roles) {
		a.w.Add(1)
		at := r.Role.At
		field, flags := catalog.FieldKey(at, at)
		if _, declared := lib.cells[field]; !r.Role.Pointed && (!at.Below || !declared) {
			continue
		}
		for _, slot := range a.operandSlots(i, at, &catalog.Summary{Params: at.Index + 1, Variadic: r.Variadic}) {
			a.w.Add(1)
			row := libRow{call: model.OpIx(i), end: model.EndRead, from: slot, to: model.NoIndex, how: model.HowCopy, pass: model.PassBelow,
				field: field, flags: flags, ref: r.Ref, depth: catalog.FieldDepth(at, at)}
			if !slices.ContainsFunc(rows, func(x libRow) bool { return x.from == slot && x.field == field }) {
				rows = append(rows, row)
				if r.Role.Pointed { // what is put there one element at a time is in the elements' variable, not in the pointee's
					row.pass = model.PassElement
					rows = append(rows, row)
				}
			}
		}
	}
	return rows
}

// spreadElement is what a hop from operand slot from of call op i passes: at a call that spreads a slice into the
// variadic parameter of a rule with summary s, the rule's value of that parameter is each of its elements, so a
// value taken from the slice is an element of it (PassElement); otherwise pass, unchanged.
func (a *fn) spreadElement(i int, s *catalog.Summary, from uint32, pass model.PassKind) model.PassKind {
	if k := a.b.FirstSpread(model.OpIx(i)); k >= 0 && from == 3+uint32(k) {
		return model.PassFromPosition
	}
	n := uint32(len(a.extra(i)))
	if pass == model.PassValue && s.Variadic && a.b.Ops.Flags[i]&model.OpSpread != 0 && n > 0 && from == 3+n-1 && uint32(s.Params) == n {
		return model.PassElement
	}
	return pass
}

// libraryReads gives every library call the read accesses its rows state: a row whose
// source is an element, a key or what an operand points at, or a value computed from an operand whose type (seen
// through a conversion to an interface) is a slice, an array, a map or a pointer, reads the top-level cells under
// that operand at the call — its elements, its map values (and keys), or the whole pointee. The existing memory
// rows then carry the read (a hop row whose use is the call). A row whose cells themselves may hold pointers, or
// whose operand's type the body does not state, is flagged LibDeep: what lies below depth one is not read by these
// rows.
func (a *fn) libraryReads(rows []libRow, lib *Library) {
	a.libAcc, a.depthAt = map[int][]access{}, nil
	seen := map[[3]uint32]bool{} // (call, operand slot, partition kind)
	a.cellAccesses(rows, lib, false)
	a.pointsLoads()
	a.memberLoads(rows)
	a.awaitReads(lib)
	defer a.callbackStores(rows, lib)     // an op's reads come before its writes
	defer a.cellAccesses(rows, lib, true) // (deferred calls run last first: the cell stores, then the callback stores)
	for n := range rows {
		a.w.Add(1)
		r := &rows[n]
		if _, declared := lib.cells[r.field]; declared && r.flags&model.LibFieldPath != 0 {
			continue // a declared cell: cellAccesses
		}
		if r.memberPart() && r.end == model.EndMemory && r.to != model.NoIndex {
			// into a part of a member of the target: the member's load, which the part store is under (callbackStores)
			if x, ok := a.memberLoad(r, int(r.call), r.to); ok {
				a.shareLoad(int(r.call), x)
			}
		}
		if r.from == model.NoIndex || r.end == model.EndCallback || r.end == model.EndMethod || r.end == model.EndCallbackResult {
			continue // no source operand, or the operand is what the library invokes
		}
		i := int(r.call)
		base := a.operand(i, r.from)
		t := a.seenThrough(base)
		below := r.pass == model.PassElement || r.pass == model.PassKey || r.pass == model.PassBelow
		if model.ElemOfElem(r.pass) {
			first, ok := a.partRead(i, r.from, base, t, false)
			a.twoLoads(r, i, first, ok, r.pass == model.PassElemKey)
			continue
		}
		if r.memberPart() && r.end != model.EndMemory {
			first, ok := a.memberLoad(r, i, r.from)
			a.twoLoads(r, i, first, ok, r.pass == model.PassKey)
			continue
		}
		if !below && (r.pass != model.PassValue || r.how == model.HowCopy) {
			continue
		}
		var xs []access
		read := func(f form, k model.PartitionKind, cell model.TypeIx) {
			xs = append(xs, access{op: uint32(i), form: f, key: a.typed(k, cell), base: base, at: uint32(i), slot: r.from, cell: cell})
			r.reads = append(r.reads, a.typed(k, cell))
			if cell == model.NoType || a.pointerLike(cell) || a.aggregate(cell) {
				r.flags |= model.LibDeep
			}
		}
		switch k := a.kind(t); {
		case r.pass == model.PassElement && !elemKinds[k] && k != model.TypePointer && k != model.TypeBasic && k != model.TypeLiteral &&
			a.sem&model.UnitUntypedElems != 0:
			// element memory keyed by no type: the elements of any object (a promise's fulfilled value is its
			// element, catalog.PartElem), as a callback result row writes them (partStore)
			read(formPart, model.PartitionElem, model.NoType)
		case k == model.TypeSlice || k == model.TypeArray:
			read(formPart, model.PartitionElem, a.elem(t))
		case r.end == model.EndRead && r.pass == model.PassElement && k == model.TypePointer:
			read(formPart, model.PartitionElem, a.pointee(t)) // (readRows)
		case k == model.TypeMap:
			// an element of a map is one of its values, a key one of its keys (a dict's get, a dict's keys): one
			// variable, so the row is a load of it (Read); any other row reads both
			if r.pass != model.PassKey {
				f, part := a.mapValues()
				read(f, part, a.elem(t))
			}
			if r.pass != model.PassElement {
				read(formFlat, model.PartitionMapKey, a.b.Types.Key[t])
			}
		case k == model.TypePointer:
			read(formDeref, model.PartitionDeref, a.pointee(t))
		case k == model.TypeIntersection || k == model.TypeLiteral || k == model.TypeMemberType || k == model.TypeMeta || k == model.TypeVariant:
			r.flags |= model.LibDeep // what lies under a value of these kinds is not read by this step
			continue
		default: // invalid, basic, channel, function, instance, interface, named, parameter, struct, tuple, union, unresolved
			if below || a.pointerLike(t) {
				r.flags |= model.LibDeep // the body does not state what lies under the operand: nothing is read here
			}
			continue
		}
		for _, x := range xs {
			a.w.Add(1)
			if x.form == formDeref && a.depthAt[[3]uint32{uint32(i), r.from, 1}] != 0 {
				continue // the load a declared cell below the operand is reached through (depthLoads)
			}
			if k := [3]uint32{uint32(i), r.from, uint32(x.key.kind)}; !seen[k] {
				seen[k] = true
				a.libAcc[i] = append(a.libAcc[i], x)
			}
		}
	}
}

// twoLoads gives library call op i the two loads of row r, whose source is a part of a part of an operand: an element
// or a key of an element (model.PassElemElement, PassElemKey), or of a member (memberPart) — first, the load of
// the operand's elements or member (ok false: the body states no such cells), then, under that load's value
// (access.under), the elements (keys false) or keys of what it gives: one level at a time, so the second read is of
// the objects the first gives, never of the operand's own. A load already made at the call is shared. A level whose
// type states no such cells reads nothing there, and the row is LibDeep.
func (a *fn) twoLoads(r *libRow, i int, first access, ok, keys bool) {
	if !ok {
		r.flags |= model.LibDeep // the body does not state what the first level is: nothing is read here
		return
	}
	second, ok := a.partRead(i, r.from, model.NoOperand, first.cell, keys)
	if !ok {
		r.flags |= model.LibDeep
		return
	}
	second.under = a.shareLoad(i, first)
	a.shareLoad(i, second)
	r.reads = append(r.reads, second.key)
	if second.cell == model.NoType || a.pointerLike(second.cell) || a.aggregate(second.cell) {
		r.flags |= model.LibDeep
	}
}

// shareLoad is 1 + the index of load x among call op i's library accesses: an equal load already made, else x added.
func (a *fn) shareLoad(i int, x access) uint32 {
	for k, y := range a.libAcc[i] {
		a.w.Add(1)
		if !y.write && y.key == x.key && y.base == x.base && y.slot == x.slot && y.under == x.under && y.form == x.form {
			return uint32(k) + 1
		}
	}
	a.libAcc[i] = append(a.libAcc[i], x)
	return uint32(len(a.libAcc[i]))
}

// memberLoad is the read access of call op i of the member row r names below operand slot (a field read by the
// member's name, as the body's own member reads key it) — the one load of a member a library row's position is, for
// a member callback (memberLoads) and a member's part (twoLoads, callbackStores): ok false in a language whose
// members are not keyed by their name alone (model.UnitNamedMembers), where the name names no one variable (what is
// invoked or read is not known). What the member holds is not typed in the body (NoType).
func (a *fn) memberLoad(r *libRow, i int, slot uint32) (access, bool) {
	if a.sem&model.UnitNamedMembers == 0 || r.member == "" {
		return access{}, false
	}
	return access{op: uint32(i), form: formPart, key: a.memberVar(r.member), base: a.operand(i, slot), at: uint32(i), slot: slot,
		cell: model.NoType}, true
}

// memberVar is the key of the variable of member name in a language whose members are keyed by their name alone.
func (a *fn) memberVar(name string) key {
	return key{kind: model.PartitionField, of: a.memberKey(model.StableKey{Name: name})}
}

// partRead is the read access of call op i of the elements (keys false) or the keys of a value of type t reached
// through base (operand slot slot): a slice's or an array's elements, a map's values or keys; in a language whose
// element memory is keyed by no type (model.UnitUntypedElems) the elements of any object that is no primitive. ok
// false when t states no such cells.
func (a *fn) partRead(i int, slot uint32, base model.Operand, t model.TypeIx, keys bool) (access, bool) {
	x := access{op: uint32(i), base: base, at: uint32(i), slot: slot}
	set := func(f form, k model.PartitionKind, cell model.TypeIx) (access, bool) {
		x.form, x.key, x.cell = f, a.typed(k, cell), cell
		return x, true
	}
	switch k := a.kind(t); {
	case keys && k == model.TypeMap:
		return set(formFlat, model.PartitionMapKey, a.b.Types.Key[t])
	case keys:
	case k == model.TypeSlice || k == model.TypeArray:
		return set(formPart, model.PartitionElem, a.elem(t))
	case k == model.TypeMap:
		return set(formFlat, model.PartitionMapVal, a.elem(t))
	case a.sem&model.UnitUntypedElems != 0 && k != model.TypePointer && k != model.TypeBasic && k != model.TypeLiteral:
		return set(formPart, model.PartitionElem, model.NoType)
	}
	return x, false
}

// elemsOf is the type of the elements of a value of type t: a slice's, an array's or a map's element type; in a
// language whose element memory is keyed by no type (model.UnitUntypedElems) NoType for the elements of any object
// that is no primitive. ok false when t states no elements.
func (a *fn) elemsOf(t model.TypeIx) (model.TypeIx, bool) {
	switch k := a.kind(t); {
	case k == model.TypeSlice || k == model.TypeArray || k == model.TypeMap:
		return a.elem(t), true
	case a.sem&model.UnitUntypedElems != 0 && k != model.TypePointer && k != model.TypeBasic && k != model.TypeLiteral:
		return model.NoType, true
	}
	return model.NoType, false
}

// seenThrough is the type of operand x, or of what a conversion to an interface converts when x is one.
func (a *fn) seenThrough(x model.Operand) model.TypeIx {
	o := &a.b.Ops
	for steps := 0; a.valid(x) && steps < len(o.Kind); steps++ {
		a.w.Add(1)
		if o.Kind[x] != model.OpConvert || model.ConvertKind(o.Sub[x]) != model.ConvertToInterface {
			break
		}
		x = o.A[x]
	}
	return a.typeOf(x)
}

// recordLibrary writes the library rows (after the reads' flags are set).
func recordLibrary(rows []libRow, t *model.AcrossLibrary, w *work) {
	for _, r := range rows {
		w.Add(1)
		t.Call, t.End, t.From, t.To = append(t.Call, r.call), append(t.End, r.end), append(t.From, r.from), append(t.To, r.to)
		t.Slot, t.How, t.Pass, t.Source = append(t.Slot, r.slot), append(t.How, r.how), append(t.Pass, r.pass), append(t.Source, r.source)
		t.Field, t.Flags = append(t.Field, r.field), append(t.Flags, r.flags)
		t.Framework, t.Rule = append(t.Framework, r.ref.Framework), append(t.Rule, r.ref.Rule)
		t.When = append(t.When, r.when)
		var member model.KeyHash
		if r.member != "" {
			member = catalog.Key("field:" + r.member)
		}
		t.Member = append(t.Member, member)
	}
}

// unpacked reports whether call op i passes a variadic parameter's arguments one by one: it packs no slice, spreads
// none as Go's f(xs...) does, and passes no implicit nil for an empty one.
func (a *fn) unpacked(i int) bool {
	_, packed := a.b.Packed(model.OpIx(i))
	return a.b.Ops.Kind[i] == model.OpCall && !packed && a.b.Ops.Flags[i]&model.OpSpread == 0 && !a.b.PacksNothing(model.OpIx(i))
}

// loadVars are the own variables of library call op i's read accesses (libraryReads, cellAccesses): each is a load's
// own variable (model.AcrossLibrary.Read), so its row is kept at the entry state too — a call reading two cells
// below an operand (sync.Map.Load's value and key) has one own variable per load, and a load whose variable has no
// row at the call is no read the reader can join (spec 8 §5.2). Nil for any other op.
func (a *fn) loadVars(i int) map[int]bool {
	if a.b.Ops.Kind[i] != model.OpCall {
		return nil
	}
	var out map[int]bool
	for _, x := range a.m.acc[i] {
		a.w.Add(1)
		if x.write {
			continue
		}
		if v, ok := a.pt.byP[a.own(x)]; ok {
			if out == nil {
				out = map[int]bool{}
			}
			out[v] = true
		}
	}
	return out
}
