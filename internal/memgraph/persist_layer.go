package memgraph

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/spelling"
)

// StoreLayer names the calls of a layer that a program has over its store: its own adapter, or an object mapper no rule describes. A call of
// it is then a store call like one that sends a statement: it touches the table that an argument names, by the fields that others name.
// The names are of the call as the source has it, so they need no callee; what they say is the reader's word, and is held with the graph,
// never stored with it. The file that a reader writes them in is held.ReadLayers'.
type StoreLayer struct {
	Call string // as the reader wrote it, for messages
	// Name matches the name of what is called, as the source states it (statedName).
	Name *regexp.Regexp
	Mode model.StoreMode
	// Table, Keys and Fields are where a call has the table, the fields that choose rows, and the fields that are written or read. Keys and
	// Fields may be nil.
	Table, Keys, Fields *LayerPath
}

// LayerPath is a way into the arguments of a call: an argument, by its number from 0 or by its keyword, and steps into it.
type LayerPath struct {
	Argument int // -1: the one that Keyword names
	Keyword  string
	Steps    []LayerStep
}

// LayerStep is one step of a path: into the property of a name, to the names of all properties, or to each element of a list.
type LayerStep struct {
	Property    string
	Names, Each bool
}

// addLayers adds to the held persisted-data run the store calls that rules name (StoreLayer), before the run's nodes and rows are made of
// it: one access for each table a call names, a table and a field of no schema flagged as undeclared, and a gap where the table is no
// constant at the call. A generation whose run is absent stays so. A rule that names no call is an error: the answers would be as without
// it, and be taken for answers with it.
func (gr *Graph) addLayers(rules []StoreLayer) error {
	if len(rules) == 0 || gr.persist.rec == nil {
		return nil
	}
	matched, called := make([]bool, len(rules)), map[string]bool{}
	a := newLayerAdder(gr.persist.rec)
	for c, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		for i, k := range f.b.Ops.Kind {
			if k != model.OpCall && k != model.OpOpaqueCall {
				continue
			}
			name, ok := statedCallee(f.b, model.OpIx(i))
			if !ok {
				continue
			}
			called[name] = true
			for j, r := range rules {
				if r.Name.MatchString(name) {
					matched[j] = true
					a.call(uint32(c), f.b, model.OpIx(i), r)
					gr.layered = append(gr.layered, layeredCall{fn: uint32(c), op: model.OpIx(i), mode: r.Mode})
				}
			}
		}
	}
	gr.persist.rec = a.rec
	var absent []error
	for j, r := range rules {
		if !matched[j] {
			absent = append(absent, fmt.Errorf("no call is named %s%s", r.Call, spelling.Text(nearCalls(r.Call, called))))
		}
	}
	return errors.Join(absent...)
}

// nearCalls are the names of what the program calls that call is nearly.
func nearCalls(call string, called map[string]bool) []string {
	parts := strings.Count(call, ".") + 1
	var all []spelling.Near
	for name := range called {
		last := spelling.LastParts(name, parts)
		all = append(all, spelling.Near{Name: last, D: spelling.Distance(strings.ToLower(strings.ReplaceAll(call, "*", "")), strings.ToLower(last))})
	}
	return spelling.Nearest(all, spelling.Apart(call))
}

// layeredCall is a call that a StoreLayer names.
type layeredCall struct {
	fn   uint32
	op   model.OpIx
	mode model.StoreMode
}

// labelLayers gives the calls of layers the effect of a store call, and its direction.
func (gr *Graph) labelLayers() {
	for _, c := range gr.layered {
		v, access := gr.fns[c.fn].value(uint32(c.op)), model.AccessWrite
		if c.mode == model.StoreModeRead {
			access = model.AccessRead
		}
		gr.addLabel(v, model.LabelStore)
		gr.access[v] = append(gr.access[v], labelAccess{label: model.LabelStore, access: access})
	}
}

// statedCallee is the name the source gives what call c calls, with the type it is of.
func statedCallee(b *model.Body, c model.OpIx) (string, bool) {
	if b.Ops.Kind[c] == model.OpOpaqueCall {
		if r := uint32(b.Ops.A[c]); r < uint32(len(b.Opaques.Sym)) {
			return statedName(b, b.Opaques.Sym[r])
		}
		return "", false
	}
	v, ok := b.CallOperand(c, 0)
	if !ok {
		return "", false
	}
	if r, ok := b.AsFuncRef(model.OpIx(v)); ok {
		return statedName(b, r.Target())
	}
	if r, ok := b.AsFieldRead(model.OpIx(v)); ok {
		return statedName(b, r.Field())
	}
	return "", false
}

// found is what a path leads to at a call: values, or names of properties. open says that there may be more, or others.
type found struct {
	values []model.OpIx
	names  []string
	open   bool
}

// follow is what path leads to among what call c of body b is given, as far as it is written in the function.
func (p *LayerPath) follow(b *model.Body, c model.OpIx) found {
	if p == nil {
		return found{}
	}
	slot := uint32(0)
	if p.Argument >= 0 {
		slot = uint32(p.Argument)
		if k := b.FirstKeyword(c); k >= 0 && p.Argument >= k {
			return found{open: true}
		}
	} else {
		k, ok := b.KeywordArg(c, p.Keyword)
		if !ok {
			return found{open: true}
		}
		slot = k
	}
	v, ok := b.CallOperand(c, 3+slot)
	if !ok {
		return found{open: true}
	}
	at := found{values: []model.OpIx{source(b, model.OpIx(v))}}
	for _, s := range p.Steps {
		next := found{open: at.open}
		for _, x := range at.values {
			next.step(b, x, c, s)
		}
		at = next
	}
	return at
}

// step adds to f what one step of a path leads to from the value x, which call c is given.
func (f *found) step(b *model.Body, x, c model.OpIx, s LayerStep) {
	if s.Each {
		elems, ok := layerElems(b, x, c)
		f.open = f.open || !ok
		for _, e := range elems {
			if int(e) < len(b.Ops.Kind) {
				f.values = append(f.values, source(b, model.OpIx(e)))
			}
		}
		return
	}
	if b.Ops.Kind[x] != model.OpConstructObject && b.Ops.Kind[x] != model.OpConstructCollection {
		f.open = true // it is made elsewhere
		return
	}
	some := false
	set := func(name string, known bool, v model.ValIx) {
		switch {
		case !known:
			f.open = true // written under a name that is worked out
		case s.Names:
			some = true
			f.names = append(f.names, name)
		case name == s.Property && v != model.NoOp && int(v) < len(b.Ops.Kind):
			some = true
			f.values = append(f.values, source(b, v))
		}
	}
	for i := x + 1; i < c && int(i) < len(b.Ops.Kind); i++ {
		if w, ok := b.AsFieldWrite(i); ok && source(b, w.Base()) == x {
			n := w.Field()
			known := n != model.NoSym && int(n) < len(b.Syms.Name) && b.Syms.Name[n] != model.NoStr
			name := ""
			if known {
				name = b.Strings.At(b.Syms.Name[n])
			}
			set(name, known, w.Value())
		}
		if w, ok := b.AsElemWrite(i); ok && source(b, w.Base()) == x {
			name, known := stringLiteral(b, source(b, w.Index()))
			set(name, known, w.Value())
		}
	}
	f.open = f.open || !some && !s.Names
}

// layerElems are the elements of the list that call c is given as x: a list written there, or what the call packs for a variadic parameter.
func layerElems(b *model.Body, x, c model.OpIx) ([]model.Operand, bool) {
	if p, ok := b.Packed(c); ok && p == x {
		return b.PackedElems(c), true
	}
	return listElems(b, x, c)
}

// stringLiteral is the text of op x, where it is a string that is written there.
func stringLiteral(b *model.Body, x model.OpIx) (string, bool) {
	l, ok := b.AsLiteral(x)
	if !ok {
		return "", false
	}
	li := l.Lit()
	if int(li) >= len(b.Lits.Kind) || b.Lits.Kind[li] != model.LitString || b.Lits.Text[li] == model.NoStr {
		return "", false
	}
	return b.Strings.At(b.Lits.Text[li]), true
}

// texts are the names the path leads to: property names, or the strings its values are.
func (f found) texts(b *model.Body) (out []string, open bool) {
	out, open = slices.Clone(f.names), f.open
	for _, x := range f.values {
		t, ok := stringLiteral(b, x)
		if !ok {
			open = true
			continue
		}
		out = append(out, t)
	}
	slices.Sort(out)
	return slices.Compact(out), open
}

// layerAdder adds accesses to a copy of a persisted-data record.
type layerAdder struct {
	rec    *model.PersistRecord
	in     *model.Interner
	colls  map[string]uint32
	fields map[uint32]map[string]uint32 // by collection
	live   map[uint32]uint32            // by collection, how many live fields it has
}

func newLayerAdder(of *model.PersistRecord) *layerAdder {
	r := *of
	r.Strings.Spans, r.Strings.Bytes = slices.Clone(of.Strings.Spans), slices.Clone(of.Strings.Bytes)
	a := &layerAdder{rec: &r, in: model.NewInterner(&r.Strings), colls: map[string]uint32{}, fields: map[uint32]map[string]uint32{}, live: map[uint32]uint32{}}
	// what is appended to must not write into the stored record's arrays
	r.AccCause = slices.Clip(r.AccCause)
	r.AccColl = slices.Clip(r.AccColl)
	r.AccFlags = slices.Clip(r.AccFlags)
	r.AccFn = slices.Clip(r.AccFn)
	r.AccLock = slices.Clip(r.AccLock)
	r.AccMode = slices.Clip(r.AccMode)
	r.AccName = slices.Clip(r.AccName)
	r.AccOp = slices.Clip(r.AccOp)
	r.AccStmt = slices.Clip(r.AccStmt)
	r.AccText = slices.Clip(r.AccText)
	r.AccTrigger = slices.Clip(r.AccTrigger)
	r.AccTxs = slices.Clip(r.AccTxs)
	r.AccUses = slices.Clip(r.AccUses)
	r.CollFlags = slices.Clip(r.CollFlags)
	r.CollName = slices.Clip(r.CollName)
	r.CollStore = slices.Clip(r.CollStore)
	r.FieldColl = slices.Clip(r.FieldColl)
	r.FieldDefault = slices.Clip(r.FieldDefault)
	r.FieldFlags = slices.Clip(r.FieldFlags)
	r.FieldName = slices.Clip(r.FieldName)
	r.FieldOrdinal = slices.Clip(r.FieldOrdinal)
	r.FieldType = slices.Clip(r.FieldType)
	r.GapDetail = slices.Clip(r.GapDetail)
	r.GapFn = slices.Clip(r.GapFn)
	r.GapOp = slices.Clip(r.GapOp)
	r.GapReason = slices.Clip(r.GapReason)
	r.UseAt = slices.Clip(r.UseAt)
	r.UseElem = slices.Clip(r.UseElem)
	r.UseField = slices.Clip(r.UseField)
	r.UseFrom = slices.Clip(r.UseFrom)
	r.UseKeyOp = slices.Clip(r.UseKeyOp)
	r.UseName = slices.Clip(r.UseName)
	r.UseOperand = slices.Clip(r.UseOperand)
	r.UsePos = slices.Clip(r.UsePos)
	r.UseRole = slices.Clip(r.UseRole)
	r.UseText = slices.Clip(r.UseText)
	r.UseValue = slices.Clip(r.UseValue)
	for i, n := range r.CollName {
		a.colls[strings.ToLower(r.Strings.At(n))] = uint32(i)
	}
	for i, c := range r.FieldColl {
		a.field(c)[strings.ToLower(r.Strings.At(r.FieldName[i]))] = uint32(i)
		if r.FieldOrdinal[i] != model.NoIndex {
			a.live[c]++
		}
	}
	return a
}

func (a *layerAdder) field(coll uint32) map[string]uint32 {
	if a.fields[coll] == nil {
		a.fields[coll] = map[string]uint32{}
	}
	return a.fields[coll]
}

// call adds what call c of body b of callable fn does by rule r.
func (a *layerAdder) call(fn uint32, b *model.Body, c model.OpIx, r StoreLayer) {
	tables, open := r.Table.follow(b, c).texts(b)
	if open || len(tables) == 0 {
		a.gap(fn, c, "the table that this call of a layer names is not written at the call")
	}
	keys, openKeys := r.Keys.follow(b, c).texts(b)
	fields, openFields := r.Fields.follow(b, c).texts(b)
	if len(tables) > 0 && (openKeys || openFields) {
		a.gap(fn, c, "which fields this call of a layer uses is not all written at the call")
	}
	role := model.StoreRoleWritten
	if r.Mode == model.StoreModeRead {
		role = model.StoreRoleSelected
	}
	for i, t := range tables {
		a.access(fn, c, uint32(i), t, r.Mode, keys, fields, role)
	}
}

func (a *layerAdder) gap(fn uint32, c model.OpIx, detail string) {
	r := a.rec
	r.GapFn, r.GapOp = append(r.GapFn, fn), append(r.GapOp, c)
	r.GapReason, r.GapDetail = append(r.GapReason, model.ReasonDynamicCode), append(r.GapDetail, a.in.Intern(detail))
	r.Head.Gaps++
}

func (a *layerAdder) access(fn uint32, c model.OpIx, stmt uint32, table string, mode model.StoreMode, keys, fields []string, role model.StoreRole) {
	r := a.rec
	coll := a.collection(table)
	r.AccFn, r.AccOp, r.AccColl = append(r.AccFn, fn), append(r.AccOp, c), append(r.AccColl, coll)
	r.AccName, r.AccMode = append(r.AccName, a.in.Intern(table)), append(r.AccMode, mode)
	r.AccLock, r.AccFlags = append(r.AccLock, model.RowLockNone), append(r.AccFlags, model.AccessTxNotKnown)
	r.AccCause, r.AccTrigger = append(r.AccCause, model.NoIndex), append(r.AccTrigger, model.NoStr)
	r.AccStmt, r.AccText = append(r.AccStmt, stmt), append(r.AccText, model.NoIndex)
	r.AccTxs = append(r.AccTxs, model.Span{Off: uint32(len(r.TxFn))})
	r.AccUses = append(r.AccUses, model.Span{Off: uint32(len(r.UseField)), N: uint32(len(keys) + len(fields))})
	for _, k := range keys {
		a.use(coll, k, model.StoreRoleKey)
	}
	for _, f := range fields {
		a.use(coll, f, role)
	}
	r.Head.Accesses++
}

// use adds a field that the access uses. How a key is compared is not known: an operator may stand beside it that a layer does not name.
func (a *layerAdder) use(coll uint32, name string, role model.StoreRole) {
	r := a.rec
	value := model.StoreValueParam
	if role == model.StoreRoleSelected {
		value = model.StoreValueNone
	}
	r.UseField, r.UseName = append(r.UseField, a.fieldOf(coll, name)), append(r.UseName, a.in.Intern(name))
	r.UseRole, r.UsePos = append(r.UseRole, role), append(r.UsePos, 0)
	r.UseKeyOp, r.UseValue = append(r.UseKeyOp, model.KeyOpNone), append(r.UseValue, value)
	r.UseOperand, r.UseAt = append(r.UseOperand, model.NoIndex), append(r.UseAt, model.NoOp)
	r.UseElem, r.UseText, r.UseFrom = append(r.UseElem, model.NoIndex), append(r.UseText, model.NoStr), append(r.UseFrom, model.NoIndex)
	r.Head.Uses++
}

// collection is the row of the collection called name, made where no schema and no statement names it.
func (a *layerAdder) collection(name string) uint32 {
	if c, ok := a.colls[strings.ToLower(name)]; ok {
		return c
	}
	r, c := a.rec, uint32(len(a.rec.CollName))
	r.CollStore, r.CollName = append(r.CollStore, 0), append(r.CollName, a.in.Intern(name))
	r.CollFlags = append(r.CollFlags, model.CollectionUndeclared)
	r.Head.Collections++
	a.colls[strings.ToLower(name)] = c
	return c
}

// fieldOf is the row of the field name of collection coll, made where none has it.
func (a *layerAdder) fieldOf(coll uint32, name string) uint32 {
	fs := a.field(coll)
	if f, ok := fs[strings.ToLower(name)]; ok {
		return f
	}
	r, f := a.rec, uint32(len(a.rec.FieldColl))
	r.FieldColl, r.FieldName = append(r.FieldColl, coll), append(r.FieldName, a.in.Intern(name))
	r.FieldType, r.FieldDefault = append(r.FieldType, model.NoStr), append(r.FieldDefault, model.NoStr)
	r.FieldFlags, r.FieldOrdinal = append(r.FieldFlags, model.FieldUndeclared), append(r.FieldOrdinal, a.live[coll])
	a.live[coll]++
	r.Head.Fields++
	fs[strings.ToLower(name)] = f
	return f
}
