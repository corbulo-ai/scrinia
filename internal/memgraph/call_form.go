package memgraph

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// What a call states of how it runs its callee, in a language whose declarations state their effects (model.StateEffects); in any other a
// call has none of these. The parts of a value are separated by tabs. What they mean in the language is its reader's (gql call_run.go):
//   - callForm: the language, a callForm constant, the package and the name of the callee, the effect its declaration states;
//   - callFormOpen: the reason the form is not known, or, of a callee known by its name alone, why its declaration is not;
//   - callBuilds: per build of the call's file, for a callee declared View or Pure: what the file's dialect says of whole numbers, the compiler's
//     version, the target machine, and why they are not certain; one of empty parts where no build is known.
const (
	formOwn       = "own"       // code of the same instance, or of none: no other object is entered
	formObject    = "object"    // a member of another object
	formDelegated = "delegated" // another type's code on the caller's own state (model.OpDelegated)
	formCreation  = "creation"  // the constructor of an object made here
	formNamed     = "named"     // no declaration held: the callee is known by its name alone
	formLocal     = "local"     // a local of the function, by its name
)

func init() {
	registerAttrs(
		&heldAttr{Name: "callForm", Carriers: kinds(KindValue), Joined: true, Key: func(gr *Graph, n uint32) (string, bool) {
			form, _ := gr.callForm(n)
			return form, form != ""
		}},
		&heldAttr{Name: "callFormOpen", Carriers: kinds(KindValue), Vocab: enumVocab(model.ReasonValues()), Joined: true, Reasons: true,
			Valid: func(v uint32) bool { return model.Reason(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if _, why := gr.callForm(n); why != model.ReasonInvalid {
					visit(uint32(why))
				}
			}},
		&heldAttr{Name: "callBuilds", Carriers: kinds(KindValue), Joined: true, Keys: func(gr *Graph, n uint32, visit func(string)) {
			form, _ := gr.callForm(n)
			if !strings.HasSuffix(form, "\t"+model.StateEffectView.String()) && !strings.HasSuffix(form, "\t"+model.StateEffectPure.String()) {
				return
			}
			if f, _, ok := gr.opOf(n); ok {
				gr.fileBuilds(f.fileNode, visit)
			}
		}},
	)
}

// callForm is the callForm value of value n, a call, or why its form is not known; neither for a value that is no call.
func (gr *Graph) callForm(n uint32) (form string, why model.Reason) {
	if gr.Kinds[n] != KindValue || gr.Op[n] != model.OpCall && gr.Op[n] != model.OpOpaqueCall {
		return "", model.ReasonInvalid
	}
	l, ok := gr.languageOf(n)
	if !ok || !gr.effectLangs[l] {
		return "", model.ReasonInvalid
	}
	f, i, ok := gr.opOf(n)
	if !ok {
		return "", absentOr(gr.absentReason(n))
	}
	b := f.b
	o := &b.Ops
	value := func(form, pkg, name string, effect model.StateEffect) (string, model.Reason) {
		stated := ""
		if effect != model.StateEffectInvalid {
			stated = effect.String()
		}
		return strings.Join([]string{gr.langNames[l], form, pkg, name, stated}, "\t"), model.ReasonInvalid
	}
	if o.Kind[i] == model.OpOpaqueCall {
		r := uint32(o.A[i])
		if s := b.Opaques.Sym[r]; s != model.NoSym {
			form, _ := value(formNamed, symText(b, b.Syms.Pkg[s]), symText(b, b.Syms.Name[s]), model.StateEffectInvalid)
			return form, b.Opaques.Reason[r]
		}
		return "", b.Opaques.Reason[r]
	}
	ref := uint32(o.A[i])
	if o.Kind[ref] == model.OpClosure {
		return value(formOwn, "", "", model.StateEffectInvalid)
	}
	if o.Kind[ref] == model.OpUse {
		return value(formLocal, "", symText(b, b.Locals.Name[uint32(o.A[ref])]), model.StateEffectInvalid)
	}
	if o.Kind[ref] != model.OpFuncRef {
		return "", model.ReasonNotBuilt // a function value: its type is stored without where its function runs
	}
	s := model.SymIx(o.A[ref])
	pkg, name := symText(b, b.Syms.Pkg[s]), symText(b, b.Syms.Name[s])
	effect := gr.effectOf[symbolKey(b, s)]
	switch {
	case o.Flags[i]&model.OpDelegated != 0:
		return value(formDelegated, pkg, name, effect)
	case model.FuncRefForm(o.Sub[ref]) != model.FuncRefMethod || b.Syms.Flags[s]&model.SymStatic != 0 || o.B[i] == model.NoOperand:
		return value(formOwn, pkg, name, effect)
	case name == "constructor" && o.Kind[o.B[i]] == model.OpConstructObject:
		return value(formCreation, pkg, name, effect)
	}
	own, known := gr.ownInstance(f.value(uint32(o.B[i])))
	if !known {
		return "", model.ReasonInternalFailure
	}
	if written, _ := receiverWritten(b, i); own && !written {
		return value(formOwn, pkg, name, effect)
	}
	return value(formObject, pkg, name, effect)
}

// symbolKey is the key of the declaration symbol s of body b names, the overload its ordinal says.
func symbolKey(b *model.Body, s model.SymIx) model.KeyHash {
	return model.StableKey{Package: symText(b, b.Syms.Pkg[s]), Receiver: symText(b, b.Syms.Recv[s]), Name: symText(b, b.Syms.Name[s]),
		Ordinal: b.Syms.Ord[s]}.Hash()
}

func symText(b *model.Body, x model.StrIx) string {
	if x == model.NoStr {
		return ""
	}
	return b.Strings.At(x)
}

// fileBuilds visits the callBuilds values of a call in file node file.
func (gr *Graph) fileBuilds(file uint32, visit func(string)) {
	gr.compiledOnce.Do(gr.readCompiled)
	dialect := ""
	if _, p, stated := gr.profileOf(file); stated {
		dialect = p.WholeNumbers.String()
	}
	rows := gr.compiledBy[file-gr.fileBase]
	if len(rows) == 0 {
		rows = []compiledRow{{}}
	}
	for _, c := range rows {
		why := ""
		if c.why != model.ReasonInvalid {
			why = c.why.String()
		}
		visit(strings.Join([]string{dialect, c.version, c.target, why}, "\t"))
	}
}

// compiledRow is one build of a file: its compiler's version ("" where no file fixes one), the machine ("" where none is stated: the
// compiler's own) and why it is not certain.
type compiledRow struct {
	version, target string
	why             model.Reason
}

// readCompiled holds the generation's compiled-file rows by file row. A configuration that compiles as another has no file rows of its own.
func (gr *Graph) readCompiled() {
	gr.compiledBy = map[uint32][]compiledRow{}
	gr.holdPaths()
	m := &gr.g.Manifest
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return m.Strings.At(x)
	}
	c := &m.Compiled
	for i := range c.Module {
		if c.As[i] != model.NoStr {
			continue
		}
		for _, r := range gr.pathRows[str(c.File[i])] {
			gr.compiledBy[r] = append(gr.compiledBy[r], compiledRow{version: str(c.Version[i]), target: str(c.Target[i]), why: c.Reason[i]})
		}
	}
}
