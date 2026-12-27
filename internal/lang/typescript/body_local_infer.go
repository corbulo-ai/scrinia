package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// inferLocal gives an unannotated local binding the type of the value its declaration initialises it with
// (LANG2 note §1.2: TypeScript's declared type of an unannotated variable is its initialiser's, a literal's widened
// for let and var): the reads of its slot carry it. A binding of the module, a capture or one already typed keeps
// its type; a value of no established type leaves it unknown.
func (f *fn) inferLocal(b int, v model.ValIx, n nid) {
	if !f.established(f.vt[v]) || f.established(f.bindingType(b)) {
		return
	}
	pl := f.placeOf(b)
	if pl.kind != plLocal || f.rebuiltLater(b) {
		return
	}
	l := f.slot(pl.key, n)
	if f.established(f.ltype[l]) {
		return
	}
	f.ltype[l] = f.widen(f.vt[v])
}
