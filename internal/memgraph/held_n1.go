package memgraph

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// heldLoads are the load passes that read the store beside the rows: the accessor-set flags, then the N2 constant memberships and the aggregate portions (N3 labels, N5).
func (gr *Graph) heldLoads(ctx context.Context, lim *capacity.Limits) error {
	if err := gr.accessorFlags(ctx); err != nil {
		return err
	}
	if err := gr.holdLanguages(); err != nil {
		return err
	}
	if err := gr.holdConsts(ctx); err != nil {
		return err
	}
	gr.holdAggregates()
	gr.labelLayers()
	return nil
}

// holdLanguages holds the generation's language table; a unit row's language it does not name fails the load (a
// file row no language claims has none).
func (gr *Graph) holdLanguages() error {
	t, str := &gr.g.Manifest.Languages, &gr.g.Manifest.Strings
	if len(t.Name) != len(t.ID) {
		return errors.New("memgraph: the language table's columns differ")
	}
	gr.langNames = make(map[model.LanguageID]string, len(t.ID))
	for i, id := range t.ID {
		if int(t.Name[i]) >= str.Len() {
			return fmt.Errorf("memgraph: language %d names a missing string", id)
		}
		gr.langNames[id] = str.At(t.Name[i])
	}
	gr.langUnruledOpen = map[model.LanguageID]bool{}
	if len(t.UnruledOpen) == len(t.ID) {
		for i, id := range t.ID {
			gr.langUnruledOpen[id] = t.UnruledOpen[i] == 1
		}
	}
	gr.langFormat = nil
	if len(t.Format) == len(t.ID) && len(t.ID) > 0 {
		gr.langFormat = make(map[model.LanguageID]bool, len(t.ID))
		for i, id := range t.ID {
			gr.langFormat[id] = t.Format[i] == 1
		}
	}
	gr.langUnset = map[model.LanguageID]store.UnsetField{}
	if len(t.Unset) == len(t.ID) {
		for i, id := range t.ID {
			gr.langUnset[id] = store.UnsetField(t.Unset[i])
		}
	}
	gr.langBlockingIO = map[model.LanguageID]bool{}
	if len(t.BlockingIO) == len(t.ID) {
		for i, id := range t.ID {
			gr.langBlockingIO[id] = t.BlockingIO[i] == 1
		}
	}
	gr.langEvents = nil
	if len(t.Events) == len(t.ID) && len(t.ID) > 0 {
		gr.langEvents = make(map[model.LanguageID]uint64, len(t.ID))
		for i, id := range t.ID {
			gr.langEvents[id] = t.Events[i]
		}
	}
	gr.langEffects = nil
	if len(t.Effects) == len(t.ID) && len(t.ID) > 0 {
		gr.langEffects = make(map[model.LanguageID]uint64, len(t.ID))
		for i, id := range t.ID {
			gr.langEffects[id] = t.Effects[i]
		}
	}
	for _, l := range gr.g.Manifest.Units.Lang {
		if _, ok := gr.langNames[model.LanguageID(l)]; !ok {
			return fmt.Errorf("memgraph: the generation has a unit of language %d and no name for it", l)
		}
	}
	return gr.holdProfiles()
}

// holdProfiles holds each language's profile and the dialect table. A dialect row naming a missing string and a
// file row naming a dialect the table does not hold fail the load.
func (gr *Graph) holdProfiles() error {
	t, d, str := &gr.g.Manifest.Languages, &gr.g.Manifest.Dialects, &gr.g.Manifest.Strings
	gr.langProfiles = nil
	if t.Profile.Recorded(len(t.ID)) {
		gr.langProfiles = make(map[model.LanguageID]model.Profile, len(t.ID))
		for i, id := range t.ID {
			gr.langProfiles[id] = t.Profile.At(i)
		}
	}
	if len(d.Name) != len(d.Lang) {
		return errors.New("memgraph: the dialect table's columns differ")
	}
	gr.dialects = make([]dialectRow, len(d.Name))
	for i, name := range d.Name {
		if int(name) >= str.Len() {
			return fmt.Errorf("memgraph: dialect %d names a missing string", i)
		}
		gr.dialects[i] = dialectRow{name: str.At(name), profile: d.Profile.At(i)}
	}
	for row, x := range gr.g.Manifest.Files.Dialect {
		if x != model.NoIndex && int(x) >= len(gr.dialects) {
			return fmt.Errorf("memgraph: file row %d names dialect %d, which the dialect table does not hold", row, x)
		}
	}
	return nil
}

// holdKeys builds the identity key of every callable node and every repository declaration node (N1, ticket 2.10):
// the unit's import path and the name the store's directory gives it (a member prefixed by its owner, "T.f"); an
// external node's package, its receiver type for a method and its name, as the catalogue names a callee (package,
// receiver, name): (*sql.DB).Query is database/sql.DB.Query, distinct from database/sql.Stmt.Query, and a package
// function is distinct from a method of its name. A key is an exact stable name, never a pattern.
//
// The callables and then the declarations are named in ranges at the run's width (inRanges): each name is store reads
// of its own row (Sentry's took 49 s of CPU of its load, one at a time), and the ranges commit in order, so the maps,
// the memberOf rows' order and the first error are those of one pass in order.
func (gr *Graph) holdKeys(ctx context.Context, lim *capacity.Limits) error {
	gr.keys = map[uint32]string{}
	gr.fieldNames = map[uint32]string{}
	gr.declPlaces = map[uint32]declPlace{}
	gr.memberOf = nil
	gr.classOf = map[uint32]model.CodeClass{}
	class := map[[2]uint32]model.CodeClass{}
	ft := &gr.g.Manifest.Files
	for i := range ft.Path {
		class[[2]uint32{ft.Unit[i], ft.File[i]}] = ft.Class[i]
	}
	nodes := &gr.cl.Nodes
	// a callable node's key and, for a repository callable, its file's class
	type callableKey struct {
		n        uint32
		key      string
		class    model.CodeClass
		hasClass bool
	}
	type callableKeys struct {
		keys []callableKey
		err  error // the range's first failure, after the keys before it
	}
	err := inRanges(ctx, lim, "memgraph-callable-keys", len(nodes.Unit),
		func(ctx context.Context, lo, hi int) (callableKeys, error) {
			var out callableKeys
			for c := lo; c < hi; c++ {
				n := uint32(c)
				if nodes.Unit[c] == model.NoIndex {
					// an external node (a per-scope load's repository callables outside its units are named as held
					// ones); a dispatch node is keyed as the interface method it dispatches
					// (net/http.ResponseWriter.Write), a structural node by its method's name alone (it has no package
					// or receiver)
					if nodes.Name[c] == model.NoStr {
						continue
					}
					name := gr.cl.Strings.At(nodes.Name[c])
					if r := nodes.Recv[c]; r != model.NoStr && gr.cl.Strings.At(r) != "" {
						name = gr.cl.Strings.At(r) + "." + name // a method: its receiver type, as a repository member's "T.f"
					}
					if p := nodes.Pkg[c]; p != model.NoStr && gr.cl.Strings.At(p) != "" {
						name = gr.cl.Strings.At(p) + "." + name
					}
					out.keys = append(out.keys, callableKey{n: n, key: name})
					continue
				}
				row, err := gr.g.Callable(ctx, nodes.Unit[c], nodes.Row[c])
				if err != nil {
					out.err = fmt.Errorf("memgraph: the name of callable %d: %w", c, err)
					return out, nil
				}
				pkg, _, err := gr.g.UnitName(row.Unit)
				if err != nil {
					out.err = fmt.Errorf("memgraph: the unit of callable %d: %w", c, err)
					return out, nil
				}
				k := callableKey{n: n, key: pkg + "." + row.Name}
				if k.class, k.hasClass = class[[2]uint32{row.Unit, row.File}]; !k.hasClass {
					out.keys = append(out.keys, k)
					out.err = fmt.Errorf("memgraph: callable %d's file %d of unit %d is not in the manifest's file table", n, row.File, row.Unit)
					return out, nil
				}
				out.keys = append(out.keys, k)
			}
			return out, nil
		},
		func(r callableKeys) error {
			for _, k := range r.keys {
				gr.keys[k.n] = k.key
				if k.hasClass {
					gr.classOf[k.n] = k.class
				}
			}
			return r.err
		})
	if err != nil {
		return err
	}
	// a declaration node's key, its place, its field name and the row its memberOf row is made from
	type declKey struct {
		n      uint32
		key    string
		place  *declPlace
		field  string
		member bool // a field: holdMemberOf of its row
		unit   uint32
		frag   *model.FileFragment
		x      model.DeclIx
	}
	type declKeys struct {
		keys []declKey
		err  error
	}
	return inRanges(ctx, lim, "memgraph-decl-keys", len(gr.decl),
		func(ctx context.Context, lo, hi int) (declKeys, error) {
			var out declKeys
			for i := lo; i < hi; i++ {
				k := gr.decl[i]
				n := gr.declBase + uint32(i)
				if k.Plane == KindDecl && k.Unit == model.NoIndex {
					// a declaration outside the repository (a library module's variable, a field of a type no unit
					// declares): the key its link rows name it by
					if key, ok := gr.extKeys[n]; ok {
						out.keys = append(out.keys, declKey{n: n, key: key})
					}
					continue
				}
				if k.Plane != KindDecl {
					continue
				}
				name, ok, err := gr.g.DeclName(ctx, k.Unit, k.Key)
				if errors.Is(err, store.ErrAbsent) {
					continue // its unit's link facts are absent: no name is stored, and the unit's absent break says so
				}
				if err != nil {
					out.err = fmt.Errorf("memgraph: the name of declaration %d: %w", n, err)
					return out, nil
				}
				if !ok {
					continue // a key the unit names but declares no row for (a missing name): it has no identity to hold
				}
				pkg, _, err := gr.g.UnitName(k.Unit)
				if err != nil {
					out.err = fmt.Errorf("memgraph: the unit of declaration %d: %w", n, err)
					return out, nil
				}
				d := declKey{n: n, key: pkg + "." + name}
				f, x, ok, err := gr.g.Declaration(ctx, k.Unit, k.Key)
				if err != nil {
					out.keys = append(out.keys, d)
					out.err = fmt.Errorf("memgraph: the row of declaration %d: %w", n, err)
					return out, nil
				}
				if ok && int(x) < len(f.Decls.Site) {
					off := f.Decls.Site[x].Start
					line := sort.Search(len(f.LineStarts), func(l int) bool { return f.LineStarts[l] > off })
					d.place = &declPlace{kind: f.Decls.Kind[x], file: f.Strings.At(f.Header.Path), line: uint32(line),
						reach: gr.reachOf(f, uint32(x)), constant: f.Decls.Kind[x] == model.DeclVariable && f.Decls.Flags[x]&model.DeclReadOnly != 0}
				}
				if ok && f.Decls.Kind[x] == model.DeclField && f.Decls.Name[x] != model.NoStr {
					d.field = f.Strings.At(f.Decls.Name[x])
				}
				if ok && f.Decls.Kind[x] == model.DeclField {
					d.member, d.unit, d.frag, d.x = true, k.Unit, f, x
				}
				out.keys = append(out.keys, d)
			}
			return out, nil
		},
		func(r declKeys) error {
			for _, d := range r.keys {
				gr.keys[d.n] = d.key
				if d.place != nil {
					gr.declPlaces[d.n] = *d.place
				}
				if d.field != "" {
					gr.fieldNames[d.n] = d.field
				}
				if d.member {
					gr.holdMemberOf(d.n, d.unit, d.frag, d.x)
				}
			}
			return r.err
		})
}

// libraryCallableDecl reports whether node x is a held library's callable declaration as a call's end: a call into a
// library slice's callable that no rule or summary states keeps its declaration as its callee (link's ruledStubs), and
// the slice has no call-layer node (no library code is in the graph), so the row ends at the declaration's node. Its
// identity key is its callee's.
func (gr *Graph) libraryCallableDecl(x uint32) bool {
	if gr.Kinds[x] != KindDecl {
		return false
	}
	d, ok := gr.Decl(x)
	if !ok || d.Unit == model.NoIndex || d.Sub != 0 {
		return false
	}
	if o := gr.g.Manifest.Units.Origin; int(d.Unit) >= len(o) || o[d.Unit] != model.CodeOriginLibrary {
		return false
	}
	p, ok := gr.declPlaces[x]
	return ok && p.kind == model.DeclCallable
}

// callTarget reports whether node x, the end of a call link row, is a callee: a call-layer node, or a held library's
// callable declaration (libraryCallableDecl).
func (gr *Graph) callTarget(x uint32) bool {
	return gr.Kinds[x] == KindCallable || gr.libraryCallableDecl(x)
}

// The N1 held attributes: exact identities.
//   - decl: a callable's or a declaration's identity key (holdKeys).
//   - callee: a call's callees' identity keys (its call link rows to callable nodes, a library's callback rows
//     to its operands' methods left out; a dispatch node is a callee of its own key, the interface method's
//     package, receiver and name, its candidates are the call family's rows); for a call through a function value,
//     the callables its local function-value rows name (valueCallees: a closure or a function reference made in
//     the calling function) and those the reach record closes across functions (holdClosedCallees).
//   - recvType: a method's receiver type: an external node's package and receiver; a repository method's receiver
//     parameter's named type (through a pointer), by its symbol's package and name.
//   - local: the name of the local a value's op defines or reads (Locals.Name of its local operand).
//   - field: a field declaration's own name (Decls.Name of a DeclField row), the member alone where decl holds it
//     qualified by its owner ("El.disabled" → "disabled"); on a field read, write or address, the member name its op
//     names (Syms.Name of its Field operand), whether or not the receiver's field resolves (an object literal's key,
//     a member of an untyped value).
func init() {
	registerAttrs(
		&heldAttr{Name: "decl", Carriers: kinds(KindCallable, KindDecl), Key: func(gr *Graph, n uint32) (string, bool) {
			if k, ok := gr.keys[n]; ok && (gr.Kinds[n] == KindCallable || gr.Kinds[n] == KindDecl) {
				return k, true
			}
			return "", false
		}},
		&heldAttr{Name: "callee", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if gr.Kinds[n] != KindValue {
				return
			}
			gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
				// a callback row is a method of an operand the library calls, not the call's callee: http.Error(w, …)
				// calls w.Write, and Write's roles are no roles of http.Error's arguments
				if x := gr.Fwd.To[e]; callKinds[gr.Fwd.Kind[e]] && gr.Fwd.Kind[e] != model.EdgeKCallback && gr.callTarget(x) {
					if k, ok := gr.keys[x]; ok {
						visit(k)
					}
				}
			})
			if k, ok := gr.opaqueCallee(n); ok {
				visit(k)
			}
			// a call through a function value made in its own function: the callables its local function-value rows
			// name (valueCallees), as every load-time join reads them
			gr.valueCallees(n, func(t uint32, _ model.FuncRefForm, _ model.Completeness) {
				if k, ok := gr.keys[t]; ok {
					visit(k)
				}
			})
			// a call through a function value whose callee set the reach record states closed (holdClosedCallees)
			for _, t := range gr.closedCallees[n] {
				if k, ok := gr.keys[t]; ok {
					visit(k)
				}
			}
		}, Named: calleesOtherNames, Open: func(gr *Graph, n uint32, _ []uint32) *undecided { return gr.calleeOpen(n) }},
		// calleeOtherVersion: the callees of a library that was read at another version than the program has, the language's own
		// left out: what such a call does is known of the version read (model.AuxVersionAssumed, AuxOwnLibrary)
		&heldAttr{Name: "calleeOtherVersion", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if gr.Kinds[n] != KindValue {
				return
			}
			gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
				if gr.restsOnOtherVersion(e) {
					if k, ok := gr.keys[gr.Fwd.To[e]]; ok {
						visit(k)
					}
				}
			})
		}},
		// calleePublished: the names libraries publish a call's callees under, where a callee's own key is another
		&heldAttr{Name: "calleePublished", Carriers: kinds(KindValue), Keys: publishedCallees,
			Open: func(gr *Graph, n uint32, _ []uint32) *undecided { return gr.calleeOpen(n) }},
		// calleeOverload: the callees that share their name with others, named with their parameters' types
		&heldAttr{Name: "calleeOverload", Carriers: kinds(KindValue), Keys: overloadedCallees,
			Open: func(gr *Graph, n uint32, _ []uint32) *undecided { return gr.calleeOpen(n) }},
		&heldAttr{Name: "recvType", Carriers: kinds(KindCallable), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if k, ok := gr.recvType(n); ok {
				visit(k)
			}
		}},
		&heldAttr{Name: "field", Carriers: kinds(KindDecl, KindValue), Key: func(gr *Graph, n uint32) (string, bool) {
			switch gr.Kinds[n] {
			case KindDecl:
				k, ok := gr.fieldNames[n]
				return k, ok
			case KindValue:
				return gr.memberName(n)
			}
			return "", false
		}},
		&heldAttr{Name: "local", Carriers: kinds(KindValue), Key: func(gr *Graph, n uint32) (string, bool) {
			f, i, ok := gr.opOf(n)
			if !ok {
				return "", false
			}
			sc, ok := model.OpSchemaOf(f.b.Ops.Kind[i])
			if !ok || sc.A.Kind != model.OperandLocal {
				return "", false
			}
			l := uint32(f.b.Ops.A[i])
			if l < uint32(len(f.b.Locals.Name)) && f.b.Locals.Name[l] != model.NoStr {
				return f.b.Strings.At(f.b.Locals.Name[l]), true
			}
			return "", false
		}},
		// localSlot is the identity of the local slot the value's op names: its callable and its row in the body's
		// Locals, so two locals of one name (one shadowing the other) are two slots
		&heldAttr{Name: "localSlot", Carriers: kinds(KindValue), Key: func(gr *Graph, n uint32) (string, bool) {
			f, l, ok := gr.localOf(n)
			if !ok || int(l) >= len(f.b.Locals.Role) {
				return "", false
			}
			return gr.NodeID(gr.Owner[n]) + "/L" + strconv.Itoa(int(l)), true
		}},
		// localFlags are the flags of the local slot the value's op names (model.LocalFlags: AddressTaken, Captured,
		// CapturedWritten, Confined)
		&heldAttr{Name: "localFlags", Carriers: kinds(KindValue), Bits: true,
			Vocab: bitVocab(func(v model.LocalFlags) bool { return v.Valid() }),
			Valid: func(v uint32) bool { return uint32(model.LocalFlags(v)) == v && model.LocalFlags(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				f, l, ok := gr.localOf(n)
				if ok && int(l) < len(f.b.Locals.Flags) && f.b.Locals.Flags[l] != 0 {
					visit(uint32(f.b.Locals.Flags[l]))
				}
			}},
		// exposure is how the objects a memory access may read or write (its base, operand A) stood before it
		// (AcrossOrigins.Before): None, created in this function and within reach of no other code yet; Given, one
		// a caller or a callee gave; Here, one this function had already let other code reach, or not known
		&heldAttr{Name: "exposure", Carriers: kinds(KindValue),
			Vocab: enumVocab([]model.ExposureState{model.ExposureNone, model.ExposureGiven, model.ExposureHere}),
			Valid: func(v uint32) bool { return v >= uint32(model.ExposureNone) && v <= uint32(model.ExposureHere) },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if v, ok := gr.exposureOf(n); ok && gr.exposureKnown(v) {
					visit(uint32(v))
				}
			},
			Unknown: func(gr *Graph, n uint32) model.Reason {
				if v, ok := gr.exposureOf(n); ok && !gr.exposureKnown(v) {
					return model.ReasonNotBuilt
				}
				return model.ReasonInvalid
			}},
	)
}

// exposureOf is how the object value n reads or writes stood before it (Origins.Before of its base); ok false for a
// value that is no memory access through a base, or whose function has no derived facts.
func (gr *Graph) exposureOf(n uint32) (model.ExposureState, bool) {
	f, i, ok := gr.opOf(n)
	if !ok || f.x == nil {
		return model.ExposureInvalid, false
	}
	k := f.b.Ops.Kind[i]
	if base, access := accessOps[k]; k != model.OpLoad && k != model.OpStore && (!access || base == model.NoIndex) {
		return model.ExposureInvalid, false
	}
	lo, hi := cellbind.OriginRows(f.x, i)
	for r := lo; r < hi; r++ {
		if f.x.Origins.Operand[r] == 0 {
			return f.x.Origins.Before[r], true
		}
	}
	return model.ExposureInvalid, false
}

// exposureKnown reports whether stored state v says how the object stood: None and Given are believed of an index of
// model.ExposureVersion or later; Here is what an older one says too seldom, never wrongly.
func (gr *Graph) exposureKnown(v model.ExposureState) bool {
	return v == model.ExposureHere || gr.g.Pointer.Model >= int(model.ExposureVersion)
}

// operandExposure is how the objects of a call's operand stood before the call (Origins.Before of its slot), in the words
// of the exposure attribute and by its rule for an older index: "" for an edge that is no call's operand, an operand that
// may be no object, and a state the index does not say.
func (gr *Graph) operandExposure(e ResEdge) string {
	if e.Fam != graphaccess.FamOperand || !e.HasSlot {
		return ""
	}
	call := e.To
	if e.Against {
		call = e.From
	}
	f, i, ok := gr.opOf(call)
	if !ok || f.x == nil || f.b.Ops.Kind[i] != model.OpCall && f.b.Ops.Kind[i] != model.OpOpaqueCall {
		return ""
	}
	r, ok := cellbind.OriginRow(f.x, i, e.Slot)
	if !ok || !gr.exposureKnown(f.x.Origins.Before[r]) || f.x.Origins.Before[r] == model.ExposureInvalid {
		return ""
	}
	return f.x.Origins.Before[r].String()
}

// localOf is the local slot value n's op names (its operand A, typed a local), with the callable it is a slot of.
func (gr *Graph) localOf(n uint32) (*fnInfo, model.LocalIx, bool) {
	f, i, ok := gr.opOf(n)
	if !ok {
		return nil, 0, false
	}
	sc, ok := model.OpSchemaOf(f.b.Ops.Kind[i])
	if !ok || sc.A.Kind != model.OperandLocal {
		return nil, 0, false
	}
	return f, model.LocalIx(f.b.Ops.A[i]), true
}

// fieldOps are the op kinds whose B operand is the field symbol they name.
var fieldOps = map[model.OpKind]bool{model.OpFieldRead: true, model.OpFieldWrite: true, model.OpAddrField: true}

// memberName is the member name value n's field op names, if it is one and names one: a field read, write or
// address, or an opaque value or statement that reads or stores a member of a value of no established type (its
// record's symbol).
func (gr *Graph) memberName(n uint32) (string, bool) {
	f, i, ok := gr.opOf(n)
	if !ok {
		return "", false
	}
	var s uint32
	switch {
	case fieldOps[f.b.Ops.Kind[i]]:
		s = uint32(f.b.Ops.B[i])
	case f.b.Ops.Kind[i] == model.OpOpaqueValue || f.b.Ops.Kind[i] == model.OpOpaqueStmt:
		r := uint32(f.b.Ops.A[i])
		if r >= uint32(len(f.b.Opaques.Sym)) || f.b.Opaques.Sym[r] == model.NoSym ||
			f.b.Syms.Kind[f.b.Opaques.Sym[r]] != model.SymField {
			return "", false
		}
		s = uint32(f.b.Opaques.Sym[r])
	default:
		return "", false
	}
	if s >= uint32(len(f.b.Syms.Name)) || f.b.Syms.Name[s] == model.NoStr {
		return "", false
	}
	return f.b.Strings.At(f.b.Syms.Name[s]), true
}

// recvType is callable node n's receiver type key, if it is a method.
func (gr *Graph) recvType(n uint32) (string, bool) {
	if gr.Kinds[n] != KindCallable {
		return "", false
	}
	nodes := &gr.cl.Nodes
	if !gr.Fn(n) {
		if r := nodes.Recv[n]; r != model.NoStr && gr.cl.Strings.At(r) != "" { // a package function's is ""
			k := gr.cl.Strings.At(r)
			if p := nodes.Pkg[n]; p != model.NoStr {
				k = gr.cl.Strings.At(p) + "." + k
			}
			return k, true
		}
		return "", false
	}
	f := gr.fns[n]
	if f == nil || f.recv == model.NoIndex {
		return "", false
	}
	b := f.b
	if int(f.recv) >= len(b.Ops.Type) {
		return "", false
	}
	t := b.Ops.Type[f.recv]
	for int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypePointer {
		t = b.Types.Elem[t]
	}
	if int(t) >= len(b.Types.Kind) || b.Types.Kind[t] != model.TypeNamed || int(b.Types.Sym[t]) >= len(b.Syms.Name) {
		return "", false
	}
	s := b.Types.Sym[t]
	if b.Syms.Pkg[s] == model.NoStr || b.Syms.Name[s] == model.NoStr {
		return "", false // a symbol naming no package or no name has no identity to hold
	}
	return b.Strings.At(b.Syms.Pkg[s]) + "." + b.Strings.At(b.Syms.Name[s]), true
}

// opaqueCallee is the name an opaque call states for its callee (a method of a type from a dependency that is not
// indexed: (*gorm.DB).Find), as the catalogue names a callee: package, receiver and name as far as the source
// states them. The callee's facts are unknown (the call's Why says why); its name is not.
func (gr *Graph) opaqueCallee(n uint32) (string, bool) {
	f, i, ok := gr.opOf(n)
	if !ok || f.b.Ops.Kind[i] != model.OpOpaqueCall {
		return "", false
	}
	r := uint32(f.b.Ops.A[i])
	if r >= uint32(len(f.b.Opaques.Sym)) {
		return "", false
	}
	narrowed := false // link named the methods its receiver's classes run (model.AuxNarrowed): those are its callees
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		narrowed = narrowed || callKinds[gr.Fwd.Kind[e]] && gr.Fwd.Aux[e]&model.AuxNarrowed != 0
	})
	if narrowed {
		return "", false
	}
	return statedName(f.b, f.b.Opaques.Sym[r])
}

// statedName is the name symbol s of body b states: with its package and receiver, where they are stated.
func statedName(b *model.Body, s model.SymIx) (string, bool) {
	if s == model.NoSym || int(s) >= len(b.Syms.Name) || b.Syms.Name[s] == model.NoStr {
		return "", false
	}
	name := b.Strings.At(b.Syms.Name[s])
	if rv := b.Syms.Recv[s]; rv != model.NoStr && b.Strings.At(rv) != "" {
		name = b.Strings.At(rv) + "." + name
	}
	if p := b.Syms.Pkg[s]; p != model.NoStr && b.Strings.At(p) != "" {
		name = b.Strings.At(p) + "." + name
	}
	return name, true
}
