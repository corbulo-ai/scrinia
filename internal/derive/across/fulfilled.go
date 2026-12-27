package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A promise a library call makes settles to a value: what its rule states into the promise's elements (its fulfilled
// value, catalog.PartElem: a body reader's value derived from the response), or, when the rule states nothing there
// and no input reaches it (a complete rule: fetch's Response, a file's content), a value the library makes. The
// declared type of the call's result says which promise it is (Promise<T>): a T that is a value says the promise
// settles to one, and the call puts that value, made by the library, in the promise's elements as the index object a
// rule's part of the result's elements is (model.PassIndex: one per call and result slot, FlagLibMade) — so an await
// of the promise gives the library's value, never the state at the function's entry. A T of no value (void,
// undefined, never) says the promise settles to nothing the program reads.

// madeFulfilled is the PassIndex row of library call op i whose rule (summary s, its hops in the call's slots) makes
// the promise result 0 is and states nothing into its elements, when the result's declared type is the catalogue's
// promise type applied to a type of a value; ok false for any other call.
func (a *fn) madeFulfilled(i int, s *catalog.Summary, hops []catalog.Hop, lib *Library) (catalog.Hop, bool) {
	if a.sem&model.UnitUntypedElems == 0 || lib.rejectionKey == (model.KeyHash{}) || !s.Complete {
		return catalog.Hop{}, false
	}
	made := false
	for _, h := range hops {
		a.w.Add(1)
		switch {
		case h.End == model.EndResult && h.To == 0 && h.From == model.NoIndex && h.Pass == model.PassMade && h.Flags&model.LibBelowResult == 0:
			made = true
		case h.To == 0 && (h.End == model.EndIndex || h.Pass == model.PassIndex ||
			(h.End == model.EndResult || h.End == model.EndCallbackResult && h.Flags&model.LibToMemory == 0) && h.Flags&model.LibBelowResult != 0 &&
				(h.Flags&model.LibPartElem != 0 || h.Flags&model.LibFieldPath != 0 && h.Field == lib.rejectionKey)):
			// the rule states what the promise's elements hold, or how it rejects and nothing it fulfils with (it is
			// made rejected: Promise.reject)
			return catalog.Hop{}, false
		}
	}
	if !made {
		return catalog.Hop{}, false
	}
	at, ok := a.resultOp(i, 0)
	if !ok || !a.ownedBy(a.b.Ops.Type[at], lib.rejectionPkg, lib.rejectType) {
		return catalog.Hop{}, false
	}
	t, ok := a.instanceArg(a.b.Ops.Type[at])
	if !ok || a.kind(t) == model.TypeBasic && noValue[a.b.Types.Basic[t]] {
		return catalog.Hop{}, false
	}
	return catalog.Hop{End: model.EndResult, From: model.NoIndex, To: 0, How: model.HowCopy, Pass: model.PassIndex,
		Flags: model.LibPartElem | model.LibBelowResult, Depth: 1}, true
}

// noValue are the basic types of no value a promise settles to: what it gives is no value the library makes.
var noValue = map[model.BasicKind]bool{model.BasicVoid: true, model.BasicUndefined: true, model.BasicNever: true}

// instanceArg is the one type argument of instance type t (Promise<T>, Box<F>); ok false for any other type, and for
// an instance of no or several arguments.
func (a *fn) instanceArg(t model.TypeIx) (model.TypeIx, bool) {
	if a.kind(t) != model.TypeInstance {
		return model.NoType, false
	}
	var args []model.TypeIx
	sp := a.b.Types.Members[t]
	for k := sp.Off; k < sp.Off+sp.N; k++ {
		a.w.Add(1)
		if a.b.TypeMembers.Kind[k] == model.MemberTypeArg && a.b.TypeMembers.Name[k] == model.NoStr {
			args = append(args, a.b.TypeMembers.Type[k])
		}
	}
	if len(args) != 1 {
		return model.NoType, false
	}
	return args[0], true
}
