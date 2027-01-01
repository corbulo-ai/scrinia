package memgraph

import (
	"strings"

	"context"
	"fmt"
	"math"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// convertSub marks an opSub value that is a ConvertKind (a Convert op's sub-kind); an OperatorKind is unmarked. The
// two enums' names are disjoint (TestHeldOpSubNamesDisjoint).
const convertSub = uint32(1) << 8

// opSubVocab names OperatorKind and ConvertKind values together.
func opSubVocab() map[string]uint32 {
	m := enumVocab(model.OperatorKindValues())()
	for n, v := range enumVocab(model.ConvertKindValues())() {
		m[n] = convertSub | v
	}
	return m
}

// The N2 held attributes: an op's sub-kind, the type of its value, a literal's kind and exact value,
// the named constant a literal is, and the type a package constant is a member of (ConstPostings).
func init() {
	registerAttrs(
		&heldAttr{Name: "opSub", Carriers: kinds(KindValue), Vocab: opSubVocab,
			Valid: func(v uint32) bool {
				if v&convertSub != 0 {
					return model.ConvertKind(v&^convertSub).Valid() && v>>9 == 0
				}
				return model.OperatorKind(v).Valid() && v>>8 == 0
			},
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				f, i, ok := gr.opOf(n)
				if !ok {
					return
				}
				// only these two sub enums are opSub's; an op of any other schema has no opSub value
				sc, _ := model.OpSchemaOf(f.b.Ops.Kind[i])
				if sc.Sub == model.SubOperatorKind {
					visit(uint32(f.b.Ops.Sub[i]))
				}
				if sc.Sub == model.SubConvertKind {
					visit(convertSub | uint32(f.b.Ops.Sub[i]))
				}
			}},
		// iterSource is what a loop's advance iterates over (OpIterNext) or a step's key or element is computed from
		// (OpIterDerived): whether the loop ends by itself follows from it (a slice does, a channel once closed)
		&heldAttr{Name: "iterSource", Carriers: kinds(KindValue), Vocab: enumVocab(model.IterSourceValues()),
			Valid: func(v uint32) bool { return model.IterSource(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				f, i, ok := gr.opOf(n)
				if !ok {
					return
				}
				if sc, _ := model.OpSchemaOf(f.b.Ops.Kind[i]); sc.Sub == model.SubIterSource {
					visit(uint32(f.b.Ops.Sub[i]))
				}
			}},
		// opKind is the kind of a value's op, as stored (Ops.Kind): the key operations are grouped by
		&heldAttr{Name: "opKind", Carriers: kinds(KindValue), Vocab: enumVocab(model.OpKindValues()),
			Valid: func(v uint32) bool { return model.OpKind(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, i, ok := gr.opOf(n); ok {
					visit(uint32(f.b.Ops.Kind[i]))
				}
			}},
		// callMode is how a call runs (Plain, Spawn: Go's go, Defer, Iterate): the call op's stored sub-kind
		// captureMode and capturePos: a closure's capture op's mode (it shares its parent's variable, or holds a copy
		// taken when the closure was made) and its position among the closure's captures
		&heldAttr{Name: "captureMode", Carriers: kinds(KindValue), Vocab: enumVocab(model.CaptureModeValues()),
			Valid: func(v uint32) bool { return model.CaptureMode(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, i, ok := gr.opOf(n); ok && f.b.Ops.Kind[i] == model.OpCaptureIn && model.CaptureMode(f.b.Ops.Sub[i]).Valid() {
					visit(uint32(f.b.Ops.Sub[i]))
				}
			}},
		// elemAccess is how an element read reaches its value (ElemAccess): an index of an array or slice, a map's
		// lookup, a string's character, or a member named by a run-time key (a value not known to be an array:
		// JavaScript's `ys[0]` on an untyped value), whose cell derive does not model (its value is Open, NotBuilt)
		&heldAttr{Name: "elemAccess", Carriers: kinds(KindValue), Vocab: enumVocab(model.ElemAccessValues()),
			Valid: func(v uint32) bool { return model.ElemAccess(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, i, ok := gr.opOf(n); ok && f.b.Ops.Kind[i] == model.OpElemRead && model.ElemAccess(f.b.Ops.Sub[i]).Valid() {
					visit(uint32(f.b.Ops.Sub[i]))
				}
			}},
		// fieldOutside: whether a field's read, write or address names a field declared outside the repository
		// (testing.T's embedded common): yes or no
		&heldAttr{Name: "fieldOutside", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if outside, ok := gr.fieldOutside(n); ok {
					visit(yesNoOf(outside))
				}
			}},
		// unreached: whether a value's op is in code no path from the function's entry reaches: a block the stored
		// dominator tree does not hold (Derived.Dom), or after the call that cuts its block (EdgeCExit): yes or no
		&heldAttr{Name: "unreached", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if unreached, ok := gr.unreached(n); ok {
					visit(yesNoOf(unreached))
				}
			}},
		&heldAttr{Name: "capturePos", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if f, i, ok := gr.opOf(n); ok && f.b.Ops.Kind[i] == model.OpCaptureIn {
				visit(strconv.FormatUint(uint64(f.b.Ops.B[i]), 10))
			}
		}},
		&heldAttr{Name: "callMode", Carriers: kinds(KindValue), Vocab: enumVocab(model.CallModeValues()),
			Valid: func(v uint32) bool { return model.CallMode(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				f, i, ok := gr.opOf(n)
				if !ok {
					return
				}
				if sc, _ := model.OpSchemaOf(f.b.Ops.Kind[i]); sc.Sub == model.SubCallMode {
					visit(uint32(f.b.Ops.Sub[i]))
				}
			}},
		&heldAttr{Name: "opType", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if f, i, ok := gr.opOf(n); ok && i < uint32(len(f.b.Ops.Type)) {
				if t := f.b.Ops.Type[i]; int(t) < len(f.b.Types.Kind) {
					if k := f.typeKeys()[t]; k != "" {
						visit(k)
					}
				}
			}
		}},
		// opOpen is why an op's own facts may miss the truth, where its provenance states a reason (an index of a
		// value whose type is a missing dependency: MissingType): a row resting on an unknown says so
		&heldAttr{Name: "opOpen", Carriers: kinds(KindValue), Vocab: enumVocab(model.ReasonValues()),
			Valid: func(v uint32) bool { return model.Reason(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, i, ok := gr.opOf(n); ok && i < uint32(len(f.b.Ops.Prov)) {
					if p := f.b.Ops.Prov[i]; p.Compl == model.CompletenessOpen && p.Why != model.ReasonInvalid {
						visit(uint32(p.Why))
					} else if k := f.b.Ops.Kind[i]; (k == model.OpOpaqueCall || k == model.OpOpaqueValue) && gr.Why[n] != model.ReasonInvalid {
						visit(uint32(gr.Why[n])) // an opaque op: its record's reason (a call on a type of a missing dependency)
					}
				}
			}},
		&heldAttr{Name: "opBasic", Carriers: kinds(KindValue), Vocab: enumVocab(model.BasicKindValues()),
			Valid: func(v uint32) bool { return model.BasicKind(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, i, ok := gr.opOf(n); ok {
					if bt, ok := gr.opBasicType(f, i); ok {
						visit(uint32(bt.kind))
					}
				}
			}},
		// mayHoldText: whether a value of the op's type may be a text or have one in it that no declaration of the repository names
		// (mayHoldText): yes or no
		&heldAttr{Name: "mayHoldText", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, i, ok := gr.opOf(n); ok {
					visit(yesNoOf(i >= uint32(len(f.b.Ops.Type)) || gr.mayHoldText(f, f.b.Ops.Type[i], 0)))
				}
			}},
		// opWidth is the width in bits of the op's basic integer or floating type, stored in the type table
		// (Types.Bits): "8", "16", "32", "64", "128", "256". A Go int, uint or uintptr (and a Rust isize or usize)
		// has the width of the platform: "platform", never a number (opWidthOf). Like opBasic it is the basic type's
		// of an op whose type is a defined type or an alias built on one (opBasicType).
		&heldAttr{Name: "opWidth", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if w, ok := gr.opWidthOf(n); ok {
				visit(w)
			}
		}},
		&heldAttr{Name: "litKind", Carriers: kinds(KindValue), Vocab: enumVocab(model.LitKindValues()),
			Valid: func(v uint32) bool { return model.LitKind(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, l, ok := gr.litOf(n); ok {
					visit(uint32(f.b.Lits.Kind[l]))
				}
			}},
		// belowZero is whether a number written in the source is below zero
		&heldAttr{Name: "belowZero", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				f, l, ok := gr.litOf(n)
				if !ok || f.b.Lits.Kind[l] != model.LitInt && f.b.Lits.Kind[l] != model.LitFloat {
					return
				}
				if s, ok := litText(&f.b.Lits, &f.b.Strings, l); ok {
					visit(yesNoOf(strings.HasPrefix(s, "-")))
				}
			}},
		&heldAttr{Name: "lit", Carriers: kinds(KindValue, KindPred), EmptyKey: true, Keys: func(gr *Graph, n uint32, visit func(string)) {
			if f, l, ok := gr.litOf(n); ok {
				if s, ok := litText(&f.b.Lits, &f.b.Strings, l); ok {
					visit(s)
				}
			}
			if s, ok := gr.predLit(n); ok {
				visit(s) // a predicate row's constant (preds.go)
			}
		}},
		&heldAttr{Name: "constant", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if c, ok := gr.constantOf(n); ok {
				visit(c)
			}
		}},
		&heldAttr{Name: "constOf", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if c, ok := gr.constantOf(n); ok {
				for _, k := range gr.constOf[c] {
					visit(k)
				}
			}
		}},
	)
}

// holdRepoPackages holds the import paths of the repository's units (a library-held unit's code is outside it).
func (gr *Graph) holdRepoPackages() {
	u := &gr.g.Manifest.Units
	gr.repoPkgs = make(map[string]bool, len(u.ImportPath))
	for i, p := range u.ImportPath {
		if i < len(u.Origin) && u.Origin[i] == model.CodeOriginLibrary {
			continue
		}
		gr.repoPkgs[model.PackageImportPath(gr.g.Manifest.Strings.At(p))] = true
	}
}

// unreached reports whether value node n's op is in a block the function's dominator tree does not hold (no path
// from its entry reaches it), or after the never-returning call that cuts its block. ok is false for a node of no op, or of a function whose derived facts are absent.
func (gr *Graph) unreached(n uint32) (unreached, ok bool) {
	f, i, ok := gr.opOf(n)
	if !ok || f.d == nil {
		return false, false
	}
	for blk, sp := range f.b.Blocks.Ops {
		if i < sp.Off || i >= sp.Off+sp.N {
			continue
		}
		if pre := f.d.Dom.Pre; blk < len(pre) && pre[blk] == model.NoIndex {
			return true, true
		}
		e := &f.d.Edges
		for k, kind := range e.Kind {
			// a block cut by a call that never returns (EdgeCExit, To the call): its ops after the call never run
			if kind == model.EdgeCExit && e.From[k] == uint32(blk) && i > e.To[k] {
				return true, true
			}
		}
		return false, true
	}
	return false, false
}

// fieldOutside reports, for a field op's value node n of repository code (a field's read, write or address),
// whether the field is declared outside the repository: its symbol's package is no repository unit's (the standard
// library, a dependency, library-held code). ok is false for any other node, and for an op of library-held code
// (its fields are its own).
func (gr *Graph) fieldOutside(n uint32) (outside, ok bool) {
	f, i, ok := gr.opOf(n)
	if !ok {
		return false, false
	}
	if c := gr.Owner[n]; int(c) < len(gr.cl.Nodes.Unit) {
		if u, o := gr.cl.Nodes.Unit[c], gr.g.Manifest.Units.Origin; u != model.NoIndex && int(u) < len(o) && o[u] == model.CodeOriginLibrary {
			return false, false
		}
	}
	if k := f.b.Ops.Kind[i]; k != model.OpAddrField && k != model.OpFieldRead && k != model.OpFieldWrite {
		return false, false
	}
	s := model.SymIx(f.b.Ops.B[i])
	if int(s) >= len(f.b.Syms.Pkg) || f.b.Syms.Pkg[s] == model.NoStr {
		return false, false
	}
	return !gr.repoPkgs[model.PackageImportPath(f.b.Strings.At(f.b.Syms.Pkg[s]))], true
}

// constantOf is the key of the named constant literal value n is (its op's Constant symbol).
func (gr *Graph) constantOf(n uint32) (string, bool) {
	f, i, ok := gr.opOf(n)
	if !ok || f.b.Ops.Kind[i] != model.OpLiteral {
		return "", false
	}
	if s := uint32(f.b.Ops.B[i]); s < uint32(len(f.b.Syms.Name)) {
		return symKey(f.b, model.SymIx(s))
	}
	return "", false
}

// litOf is value node n's literal row, when its op is a literal.
func (gr *Graph) litOf(n uint32) (*fnInfo, model.LitIx, bool) {
	f, i, ok := gr.opOf(n)
	if !ok || f.b.Ops.Kind[i] != model.OpLiteral {
		return nil, 0, false
	}
	l := model.LitIx(f.b.Ops.A[i])
	return f, l, int(l) < len(f.b.Lits.Kind)
}

// litText is literal l's exact value as text: its stored Text, else its fixed-width Bits read as its kind states.
func litText(ls *model.Lits, ss *model.Strings, l model.LitIx) (string, bool) {
	if ls.Text[l] != model.NoStr {
		return ss.At(ls.Text[l]), true
	}
	b := ls.Bits[l]
	switch ls.Kind[l] {
	case model.LitBool:
		return strconv.FormatBool(b != 0), true
	case model.LitInt:
		return strconv.FormatInt(int64(b), 10), true
	case model.LitFloat:
		return strconv.FormatFloat(math.Float64frombits(b), 'g', -1, 64), true
	case model.LitRune:
		return string(rune(b)), true
	case model.LitNil:
		return "nil", true
	case model.LitUndefined:
		return "undefined", true
	case model.LitInvalid, model.LitImaginary, model.LitString, model.LitRegex:
	}
	return "", false // a kind whose value is only its Text, stored without one: no value to hold (litKind still holds)
}

// symKey is symbol s's identity: its unit's import path and its name (a member prefixed by its owner, "T.m").
func symKey(b *model.Body, s model.SymIx) (string, bool) {
	sy := &b.Syms
	if sy.Pkg[s] == model.NoStr || sy.Name[s] == model.NoStr {
		return "", false
	}
	name := b.Strings.At(sy.Name[s])
	if r := sy.Recv[s]; r != model.NoStr {
		name = b.Strings.At(r) + "." + name
	}
	return b.Strings.At(sy.Pkg[s]) + "." + name, true
}

// typeKeys is per type of f's body its stable key (typeKey; "" when it has none), made once on first use: a type's
// key is made once, never per read of an op of that type.
func (f *fnInfo) typeKeys() []string {
	f.typeKeysOnce.Do(func() {
		ts := &f.b.Types
		keys := make([]string, len(ts.Kind))
		made := make([]bool, len(ts.Kind))
		var key func(t model.TypeIx) string
		key = func(t model.TypeIx) string {
			if int(t) >= len(ts.Kind) {
				return ""
			}
			if !made[t] {
				made[t] = true // a pointer chain back to t (no stored type is one) has no key
				keys[t] = typeKey(f.b, t, key)
			}
			return keys[t]
		}
		for t := range ts.Kind {
			key(model.TypeIx(t))
		}
		f.typeKeyCol = keys
	})
	return f.typeKeyCol
}

// typeKey is type t's stable key ("" when it has none): a named type's symbol key, a pointer's "*" and its element's
// key (elem: the element's key).
func typeKey(b *model.Body, t model.TypeIx, elem func(model.TypeIx) string) string {
	// a key names a named type or a pointer to one; every other constructor has none (opBasic covers basic types)
	if k := b.Types.Kind[t]; k == model.TypeNamed {
		if s := b.Types.Sym[t]; int(s) < len(b.Syms.Name) {
			if k, ok := symKey(b, s); ok {
				return k
			}
		}
	} else if k == model.TypePointer {
		if k := elem(b.Types.Elem[t]); k != "" {
			return "*" + k
		}
	}
	return ""
}

// holdConsts holds ConstPostings' members: per package constant's key, the keys of the types it is declared with
// (a literal naming the constant carries them as constOf). A member's type is named by its ConstType row, which
// the unit declaring the type wrote (the constant may be declared in another unit, measured on the backend); a
// member whose type has no ConstType row in the posting is of a type outside the repository (no repository unit
// declares it) and holds no constOf (Known gap, proof/slice-4.5-4.10.txt).
func (gr *Graph) holdConsts(ctx context.Context) error {
	gr.constOf = map[string][]string{}
	_, err := gr.g.EachConstPostings(ctx, func(p *model.ConstPostings) error {
		typeUnit := map[model.KeyHash]uint32{} // a type's key → the posting's unit row declaring it
		for r, k := range p.Kind {
			if k == model.ConstType {
				typeUnit[p.Type[r]] = p.Unit[r]
			}
		}
		for r, k := range p.Kind {
			if k != model.ConstMember {
				continue
			}
			cu, cpath, ok, err := gr.postingUnit(&p.Units, &p.Strings, p.Unit[r])
			if err != nil || !ok {
				return err // !ok: an external unit's constant, no repository declaration node carries it
			}
			c, ok, err := gr.g.DeclName(ctx, cu, p.Const[r])
			if err != nil {
				return fmt.Errorf("memgraph: constant posting %d: %w", r, err)
			}
			if !ok {
				return fmt.Errorf("memgraph: constant posting %d names a constant unit %d does not declare", r, cu)
			}
			tr, ok := typeUnit[p.Type[r]]
			if !ok {
				continue // the type's own row is absent: a type outside the repository
			}
			tu, tpath, ok, err := gr.postingUnit(&p.Units, &p.Strings, tr)
			if err != nil || !ok {
				return err
			}
			name, ok, err := gr.g.DeclName(ctx, tu, p.Type[r])
			if err != nil {
				return fmt.Errorf("memgraph: the type of constant posting %d: %w", r, err)
			}
			if !ok {
				return fmt.Errorf("memgraph: constant posting %d names a type unit %d does not declare", r, tu)
			}
			gr.constOf[cpath+"."+c] = append(gr.constOf[cpath+"."+c], tpath+"."+name)
		}
		return nil
	})
	return err
}

// postingUnit is the generation unit and import path of row u of a posting's unit table; ok is false for an external
// unit (no configuration, variant or directory).
func (gr *Graph) postingUnit(lu *model.LinkUnits, ss *model.Strings, u uint32) (unit uint32, path string, ok bool, err error) {
	if lu.Config[u] == model.NoStr || lu.Variant[u] == model.NoStr || lu.Dir[u] == model.NoStr {
		return 0, "", false, nil
	}
	path = ss.At(lu.Path[u])
	unit, ok = gr.g.UnitOfDir(path, ss.At(lu.Config[u]), ss.At(lu.Variant[u]), ss.At(lu.Dir[u]))
	if !ok {
		return 0, "", false, fmt.Errorf("memgraph: a constant posting names unit %q, which the generation does not hold", path)
	}
	return unit, path, true, nil
}

// opWidthOf is op node n's opWidth: the stored width of its basic number type, or "platform" for an integer type of
// stored width 0 (the model's platform-dependent width: Go's int, uint and uintptr, Rust's isize and usize). A
// language that stores its arbitrary-precision integer as Int of width 0 (Python) reads "platform" too: a question
// about widths names its language. ok is false for any other op or type.
func (gr *Graph) opWidthOf(n uint32) (string, bool) {
	f, i, ok := gr.opOf(n)
	if !ok {
		return "", false
	}
	bt, ok := gr.opBasicType(f, i)
	if !ok {
		return "", false
	}
	if bt.bits != 0 {
		return strconv.Itoa(int(bt.bits)), true
	}
	if bt.kind == model.BasicInt || bt.kind == model.BasicUint {
		return "platform", true
	}
	return "", false
}

// deepestType is how many constructors of a type mayHoldText looks through.
const deepestType = 8

// mayHoldText reports whether a value of type t is a text (a string, or bytes), a collection of some, or a thing it is not known of that it
// has none: a type that is not known or declared outside the repository. A number, a boolean, an error and a function hold none, and a type
// of the repository none by itself: each text in it is in a field, whose writes and reads are stored.
func (gr *Graph) mayHoldText(f *fnInfo, t model.TypeIx, depth int) bool {
	ts := &f.b.Types
	if t == model.NoType || int(t) >= len(ts.Kind) || depth > deepestType {
		return true
	}
	member := func() bool {
		for m := ts.Members[t].Off; m < ts.Members[t].Off+ts.Members[t].N; m++ {
			if gr.mayHoldText(f, f.b.TypeMembers.Type[m], depth+1) {
				return true
			}
		}
		return false
	}
	switch ts.Kind[t] {
	case model.TypeBasic:
		return textBasic(ts.Basic[t], ts.Bits[t])
	case model.TypePointer, model.TypeSlice, model.TypeArray, model.TypeChan, model.TypeLiteral:
		return gr.mayHoldText(f, ts.Elem[t], depth+1)
	case model.TypeMap:
		return gr.mayHoldText(f, ts.Elem[t], depth+1) || gr.mayHoldText(f, ts.Key[t], depth+1)
	case model.TypeTuple, model.TypeUnion, model.TypeIntersection:
		return member()
	case model.TypeFunc, model.TypeMeta:
		return false
	case model.TypeNamed, model.TypeInstance:
		if ts.Flags[t]&model.TypeError != 0 {
			return false
		}
		if d, ok := gr.typeByKey[f.typeKeys()[t]]; ok {
			bt, basic := gr.typeBasic[d]
			return basic && textBasic(bt.kind, bt.bits) || ts.Kind[t] == model.TypeInstance && member()
		}
	case model.TypeInvalid, model.TypeStruct, model.TypeInterface, model.TypeParam, model.TypeUnresolved, model.TypeMemberType, model.TypeVariant:
	}
	return true
}

// textBasic reports whether a value of basic type b of that many bits may be a text or a byte of one.
func textBasic(b model.BasicKind, bits uint16) bool {
	switch b {
	case model.BasicBool, model.BasicFloat, model.BasicComplex, model.BasicUntypedInt, model.BasicUntypedFloat, model.BasicUntypedRune,
		model.BasicUntypedBool, model.BasicUntypedNil, model.BasicNever, model.BasicVoid, model.BasicUndefined, model.BasicSymbol, model.BasicBigInt, model.BasicUnsafePointer:
		return false
	case model.BasicInt, model.BasicUint: // a byte, or C's char
		return bits == 8
	case model.BasicInvalid, model.BasicString, model.BasicUntypedString, model.BasicAny, model.BasicUnknown, model.BasicObject:
	}
	return true
}

// opBasicType is the basic type op i of f has: its own type when that is basic, else the basic type the repository's
// declaration of its named type is built on (typeBasic: a defined type or an alias over a basic type, through any
// chain of them). ok is false for every other type: a struct, a pointer, a collection, a name no single repository
// declaration states.
func (gr *Graph) opBasicType(f *fnInfo, i uint32) (basicType, bool) {
	if i >= uint32(len(f.b.Ops.Type)) {
		return basicType{}, false
	}
	t, ts := f.b.Ops.Type[i], &f.b.Types
	if int(t) >= len(ts.Kind) {
		return basicType{}, false
	}
	if ts.Kind[t] == model.TypeBasic {
		return basicType{kind: ts.Basic[t], bits: ts.Bits[t]}, true
	}
	if ts.Kind[t] != model.TypeNamed {
		return basicType{}, false
	}
	d, ok := gr.typeByKey[f.typeKeys()[t]]
	if !ok || d == noType {
		return basicType{}, false
	}
	bt, ok := gr.typeBasic[d]
	return bt, ok
}
