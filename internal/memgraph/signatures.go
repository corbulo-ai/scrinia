package memgraph

import (
	"sort"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// Signatures and per-call arguments, read from the stored declaration rows of the repository's
// callables in the declarations' pass (constants.go), and from the stored argument rows in the flow pass:
//   - every DeclParam and DeclResult row of a repository callable is a declaration node: FamParam is the callable →
//     each of its parameters (the receiver included; one no position binds, model.DeclSignatureOnly, too), Aux its
//     position (Decls.Order); FamResult the callable → each result slot, Aux the slot. Each holds paramName (its
//     declared name; none for an unnamed one), declType (its declared type as the stored type table states it,
//     translate.Names; none where the source states none), and a parameter paramKind (model.ParamKind), position
//     (Num), hasDefault (yes/no; not known — ReasonNotBuilt — where the file's fragment does not record defaults,
//     model.DeclaredSignaturesStated) and paramDefault (the literal its default is).
//   - doc is a callable's doc comment (its AttributeDoc row); signatureRecorded yes where its file's fragment records
//     its signature facts (model.DeclaredSignaturesStated), no where it does not (written before: which parameters
//     no position binds, the defaults and the doc comments are not recorded).
//   - FamParamDecl is a callable's Param op (its value node) → its parameter's declaration node, by position (the
//     receiver's by its own op).
//   - FamBinds is a call op → each parameter declaration a stored argument row of it binds (link's VArgParam rows,
//     through the parameter's Param op), Slot the argument's position, Aux 1 where the binding is one of a set (a
//     spread argument's, a keyword argument's: the row is a candidate) and 0 where it is exact.
//   - argCount is a call op's number of arguments (as link numbers them: a method expression's receiver is none),
//     argForm per argument bound otherwise than by position "position form" or "position Keyword keyword" (its
//     CallArgs row; the keyword where the body records it).
const (
	FamParam graphaccess.Family = 96 + iota
	FamResult
	FamParamDecl
	FamBinds
)

// bindsCandidate is FamBinds' Aux for a binding that is one of a set.
const bindsCandidate = 1

// paramFact is what one parameter's or result's declaration states.
type paramFact struct {
	name, typ, def    string
	kind              model.ParamKind // ParamInvalid for a result
	position          uint32
	hasDefault, value bool // the default and whether it is a literal (def)
	unrecorded        bool // the fragment does not record defaults
}

// signatureFacts are the load's facts of callables' signatures (Graph embeds them).
type signatureFacts struct {
	params         map[uint32]*paramFact
	docs           map[uint32]string
	docsUnrecorded map[uint32]bool
	sigCallables   map[uint32]bool // the repository callables whose declaration rows were read
	sigDeclared    map[uint32]bool // those with a parameter declaration row
	sigRows        map[uint32]bool // those with a parameter or result declaration row
	sigClosures    map[uint32]bool // those that are function values (CallableClosure)
	sigModifiers   map[uint32]bool // those that wrap the bodies of the callables naming them (CallableModifier)
	// exportNames are the names a callable's module exports it under (its AttributeExport rows), sorted: the keys a
	// registration of the module's namespace object registers it under (nameRows)
	exportNames map[uint32][]string
	argCounts   map[uint32]uint32
	argForms    map[uint32][]string
}

func init() {
	Families = append(Families, FamParam, FamResult, FamParamDecl, FamBinds)
	familyNames[FamParam] = "parameter"
	familyNames[FamResult] = "result"
	familyNames[FamParamDecl] = "param-decl"
	familyNames[FamBinds] = "binds"
	familyDecls[FamParam] = famDecl{Fanout: PerNode, Pairs: []pair{{KindCallable, KindDecl}, {KindCallable, KindValue}}, AuxData: "the parameter's position among the callable's parameters"}
	familyDecls[FamResult] = famDecl{Fanout: PerNode, Pairs: []pair{{KindCallable, KindDecl}}, AuxData: "the result's slot"}
	familyDecls[FamParamDecl] = famDecl{Fanout: Bounded(1), Pairs: []pair{{KindValue, KindDecl}}}
	familyDecls[FamBinds] = famDecl{Fanout: ProgramWide, Pairs: []pair{{KindValue, KindDecl}, {KindValue, KindValue}}, Slot: true, SlotMeans: "the argument's position",
		SlotInAnswer: true, AuxValues: map[string]uint32{"exact": 0, "candidate": bindsCandidate},
		AuxInAnswer: func(_ model.EdgeKind, aux uint32) string {
			if aux == bindsCandidate {
				return "candidate"
			}
			return "exact"
		}, Flag: true} // Flag: a dispatch candidate's model.CandidateReach
	decl := kinds(KindDecl, KindValue) // a declaration row's node, or a body-local parameter's Param op (localParamRows)
	param := func(gr *Graph, n uint32) (*paramFact, bool) {
		p, ok := gr.params[n]
		return p, ok && (gr.Kinds[n] == KindDecl || gr.Kinds[n] == KindValue)
	}
	isParam := func(gr *Graph, n uint32) bool {
		p, ok := param(gr, n)
		return ok && p.kind != model.ParamInvalid
	}
	registerAttrs(
		&heldAttr{Name: "paramName", Carriers: decl, Keys: func(gr *Graph, n uint32, visit func(string)) {
			if p, ok := param(gr, n); ok && p.name != "" {
				visit(p.name)
			}
		}},
		&heldAttr{Name: "declType", Carriers: decl, Keys: func(gr *Graph, n uint32, visit func(string)) {
			if p, ok := param(gr, n); ok && p.typ != "" {
				visit(p.typ)
			}
		}},
		&heldAttr{Name: "paramKind", Carriers: decl, Vocab: enumVocab(model.ParamKindValues()),
			Valid: func(v uint32) bool { return model.ParamKind(v).Valid() }, Has: isParam,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if isParam(gr, n) {
					visit(uint32(gr.params[n].kind))
				}
			}},
		// position: a parameter's among the callable's parameters, a result's slot
		&heldAttr{Name: "position", Carriers: decl, Has: func(gr *Graph, n uint32) bool { _, ok := param(gr, n); return ok },
			Num: func(gr *Graph, n uint32) (uint32, bool) {
				p, ok := param(gr, n)
				if !ok {
					return 0, false
				}
				return p.position, true
			}},
		&heldAttr{Name: "hasDefault", Carriers: decl, Vocab: yesNo, Valid: yesNoValid,
			Has: func(gr *Graph, n uint32) bool { return isParam(gr, n) && !gr.params[n].unrecorded },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if isParam(gr, n) && !gr.params[n].unrecorded {
					visit(yesNoOf(gr.params[n].hasDefault))
				}
			},
			Unknown: func(gr *Graph, n uint32) model.Reason {
				if isParam(gr, n) && gr.params[n].unrecorded {
					return model.ReasonNotBuilt
				}
				return model.ReasonInvalid
			}},
		&heldAttr{Name: "paramDefault", Carriers: decl, EmptyKey: true,
			Has: func(gr *Graph, n uint32) bool { return isParam(gr, n) && gr.params[n].value },
			Keys: func(gr *Graph, n uint32, visit func(string)) {
				if isParam(gr, n) && gr.params[n].value {
					visit(gr.params[n].def)
				}
			}},
		&heldAttr{Name: "doc", Carriers: kinds(KindCallable), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if d, ok := gr.docs[n]; ok && gr.Kinds[n] == KindCallable {
				visit(d)
			}
		}},
		&heldAttr{Name: "signatureRecorded", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid,
			Has: func(gr *Graph, n uint32) bool { return gr.Kinds[n] == KindCallable && gr.isRepoCallable(n) },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] == KindCallable && gr.isRepoCallable(n) {
					visit(yesNoOf(!gr.docsUnrecorded[n]))
				}
			}},
		// resultsUnrecorded marks a function value with no parameter or result declaration row: its language declares
		// its signature in its body (Go's and TypeScript's closures), whose parameters are its Param ops and whose
		// result types no row states
		&heldAttr{Name: "resultsUnrecorded", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid,
			Has: func(gr *Graph, n uint32) bool {
				return gr.Kinds[n] == KindCallable && gr.sigClosures[n] && !gr.sigRows[n]
			},
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] == KindCallable && gr.sigClosures[n] && !gr.sigRows[n] {
					visit(yesNoOf(true))
				}
			}},
		&heldAttr{Name: "argCount", Carriers: kinds(KindValue), Num: func(gr *Graph, n uint32) (uint32, bool) {
			c, ok := gr.argCounts[n]
			return c, ok && gr.Kinds[n] == KindValue
		}},
		&heldAttr{Name: "argForm", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if gr.Kinds[n] != KindValue {
				return
			}
			for _, f := range gr.argForms[n] {
				visit(f)
			}
		}})
}

// isRepoCallable reports whether callable node n is one of the repository's own with a held body or declaration
// row read in the declarations' pass (its doc comment is known there).
func (gr *Graph) isRepoCallable(n uint32) bool {
	_, ok := gr.sigCallables[n]
	return ok
}

// signatureRows reads the signature rows of fragment f of repository unit u: each callable's parameters and results
// as declaration nodes with their FamParam, FamResult and FamParamDecl rows, and its doc comment.
func (gr *Graph) signatureRows(u uint32, f *model.FileFragment, rows *[]row) {
	d := &f.Decls
	stated := f.Header.Signatures == model.DeclaredSignaturesStated
	names := translate.FileNames(f)
	callable := func(x model.DeclIx) (uint32, bool) {
		if x == model.NoDecl || int(x) >= len(d.Kind) || d.Kind[x] != model.DeclCallable {
			return 0, false
		}
		c, ok := gr.repo[unitKey{u, d.Key[x]}]
		return c, ok
	}
	docs := map[model.DeclIx]string{}
	a := &f.Attributes
	for i, k := range a.Kind {
		switch {
		case k == model.AttributeDoc && a.Target[i] != model.NoDecl:
			docs[a.Target[i]] = f.Strings.At(a.Value[i])
		case k == model.AttributeExport && a.Key[i] != model.NoStr:
			if c, ok := callable(a.Target[i]); ok {
				gr.exportNames[c] = append(gr.exportNames[c], f.Strings.At(a.Key[i]))
				sort.Strings(gr.exportNames[c])
			}
		}
	}
	for x, k := range d.Kind {
		switch k {
		case model.DeclCallable:
			c, ok := callable(model.DeclIx(x))
			if !ok {
				continue
			}
			gr.sigCallables[c] = true
			gr.holdDeclCond(c, f, d.Cond[x])
			if model.CallableKind(d.Sub[x]) == model.CallableClosure {
				gr.sigClosures[c] = true
			}
			if model.CallableKind(d.Sub[x]) == model.CallableModifier {
				gr.sigModifiers[c] = true
			}
			if doc, ok := docs[model.DeclIx(x)]; ok {
				gr.docs[c] = doc
			}
			if !stated {
				gr.docsUnrecorded[c] = true // its fragment does not record its signature facts: not known
			}
		case model.DeclParam, model.DeclResult:
			c, ok := callable(d.Parent[x])
			if !ok {
				continue
			}
			// keyed by its callable, kind and position: a front end may key a parameter by its name alone (Go), which
			// two functions' parameters of one name share
			n := gr.intern(DeclKey{Unit: u, Key: signatureKey(d.Key[d.Parent[x]], k, d.Sub[x], d.Order[x]), Plane: KindDecl})
			p := &paramFact{position: d.Order[x], unrecorded: !stated}
			if d.Name[x] != model.NoStr {
				if s := f.Strings.At(d.Name[x]); s != "_" {
					p.name = s
				}
			}
			if t := d.Type[x]; t != model.NoType && int(t) < len(f.Types.Kind) {
				p.typ = names.Type(t)
			}
			fam := FamResult
			gr.sigRows[c] = true
			if k == model.DeclParam {
				fam, p.kind = FamParam, model.ParamKind(d.Sub[x])
				gr.sigDeclared[c] = true
				p.hasDefault = d.Flags[x]&model.DeclDefault != 0
				if l := d.Value[x]; l != model.NoLit && int(l) < len(f.Lits.Kind) {
					p.def, p.value = litText(&f.Lits, &f.Strings, l)
				}
				gr.paramDeclRow(c, n, p, d.Flags[x], rows)
			}
			gr.params[n] = p
			*rows = append(*rows, row{from: c, to: n, fam: fam, aux: d.Order[x]})
		case model.DeclInvalid, model.DeclImport, model.DeclTypeDecl, model.DeclTypeParam, model.DeclField,
			model.DeclVariable, model.DeclNamespace, model.DeclVariant, model.DeclBase:
			// no signature: a callable's parameters and results are its own rows (above)
		}
	}
}

// signatureKey is the declaration-node key of a callable's (key c) parameter or result row of kind k, sub-kind sub
// and position order: no stored row names it (a parameter's own key need not be unique), so no store name is
// looked up for it.
func signatureKey(c model.KeyHash, k model.DeclKind, sub uint8, order uint32) model.KeyHash {
	return model.StableKey{Package: "\x00signature", Name: string(c[:]), Receiver: k.String() + "." + strconv.Itoa(int(sub)), Ordinal: order}.Hash()
}

// localParamRows appends, for every repository callable with a body whose declaration rows declare no parameter
// while its body has Param ops (a function value whose language declares its parameters as body locals: Go's and
// TypeScript's closures), a FamParam row to each Param op's own value node, which holds the parameter's facts as
// the body states them: the local's name, the op's ParamKind and type. Whether it has a default is not recorded
// there (hasDefault not known, ReasonNotBuilt).
func (gr *Graph) localParamRows(rows *[]row) {
	for c, f := range gr.fns {
		if f == nil || gr.sigDeclared[uint32(c)] || !gr.sigCallables[uint32(c)] || len(f.positions) == 0 {
			continue
		}
		b := f.b
		names := translate.BodyNames(b)
		for _, pos := range f.positions {
			op := f.params[pos]
			n := f.value(op)
			p := &paramFact{position: pos, kind: model.ParamKind(b.Ops.Sub[op]), unrecorded: true}
			if l := uint32(b.Ops.A[op]); l < uint32(len(b.Locals.Name)) && b.Locals.Name[l] != model.NoStr {
				p.name = b.Strings.At(b.Locals.Name[l])
			}
			if t := b.Ops.Type[op]; t != model.NoType && int(t) < len(b.Types.Kind) && (b.Types.Kind[t] != model.TypeBasic || b.Types.Basic[t] != model.BasicUnknown) {
				p.typ = names.Type(t)
			}
			gr.params[n] = p
			*rows = append(*rows, row{from: uint32(c), to: n, fam: FamParam, aux: pos})
		}
	}
}

// paramDeclRow appends the FamParamDecl row of parameter declaration n (facts p, flags fl) of callable c: from the
// Param op of its position (the receiver's op for a receiver); a parameter no position binds has none.
func (gr *Graph) paramDeclRow(c, n uint32, p *paramFact, fl model.DeclFlags, rows *[]row) {
	if int(c) >= len(gr.fns) || gr.fns[c] == nil {
		return
	}
	if fl&model.DeclSignatureOnly != 0 {
		gr.fns[c].unplacedParam(p)
		return
	}
	f := gr.fns[c]
	op, ok := f.params[p.position]
	if p.kind == model.ParamReceiver {
		op, ok = f.recv, f.recv != model.NoIndex
	}
	if ok {
		*rows = append(*rows, row{from: f.value(op), to: n, fam: FamParamDecl})
	}
}

// bindsRow appends the FamBinds row of stored argument row (aux, compl) from call op v to Param op p, when p's
// parameter has a declaration node: the argument's position, and whether the binding is one of a set.
func (gr *Graph) bindsRow(out []row, v, p, aux uint32, compl model.Completeness) []row {
	return gr.bindsRowAt(out, v, p, aux&model.ArgIndexMask, aux&model.AuxFromSpread != 0 || compl != model.CompletenessExact, 0)
}

// bindsRowAt appends the FamBinds row of argument pos of call op v to Param op p (candidate: one of a set): a call
// through a dispatch node binds each candidate's parameter by position (positionalBindings), the row carrying the
// candidate's decision (reach, candidateRuns).
func (gr *Graph) bindsRowAt(out []row, v, p, pos uint32, candidate bool, reach uint8) []row {
	cand := uint32(0)
	if candidate {
		cand = bindsCandidate
	}
	if _, local := gr.params[p]; local {
		return append(out, row{from: v, to: p, fam: FamBinds, slot: pos, aux: cand, flag: reach}) // a body-local parameter (localParamRows)
	}
	gr.Fwd.Edges(p, FamParamDecl, func(k uint32) {
		out = append(out, row{from: v, to: gr.Fwd.To[k], fam: FamBinds, slot: pos, aux: cand, flag: reach})
	})
	return out
}

// argumentFacts holds the argument count and the forms of call op i of callable f (its node v).
func (gr *Graph) argumentFacts(f *fnInfo, i uint32) {
	b := f.b
	o := &b.Ops
	if o.Kind[i] != model.OpCall && o.Kind[i] != model.OpOpaqueCall {
		return
	}
	sh := shapeOf(b, i, false)
	if sh.invalid != "" {
		return
	}
	v := f.value(i)
	gr.argCounts[v] = uint32(len(sh.args))
	shift := o.Extra[i].N - uint32(len(sh.args))
	ca := &b.CallArgs
	for r, op := range ca.Op {
		if uint32(op) != i || ca.Index[r] < shift {
			continue
		}
		form := strconv.FormatUint(uint64(ca.Index[r]-shift), 10) + " " + ca.Form[r].String()
		if kw := b.Keyword(r); kw != "" {
			form += " " + kw
		}
		gr.argForms[v] = append(gr.argForms[v], form)
	}
}
