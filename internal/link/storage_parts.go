package link

import "github.com/corbulo-ai/scrinia/internal/model"

// storageParts links write op i of body f (a field or element write) in a language whose fields hold their
// collections and structs in place (model.UnitStorageInPlace: Solidity's storage) to every field its base is read
// from below it: the write changes a part of each (positions[who].amount = n writes a part of positions; total.since
// = n of total). One AuxPart field write row per such field and declaration, as a write below a field held in place
// at its implicit address has (changedInPlace). The chain is the write's base and the bases of the field and element
// reads it is, each an earlier op: its length bounds the work. A base of any other kind (a local, a storage pointer
// a local holds, a call's result) ends it.
func (l *linker) storageParts(f *fn, i int) {
	o := &f.body.Ops
	if f.frag.Header.Semantics&model.UnitStorageInPlace == 0 || o.A[i] == model.NoOperand {
		return
	}
	nops := uint32(len(o.Kind))
	for v := uint32(o.A[i]); v < nops; v = uint32(o.A[v]) {
		k := o.Kind[v]
		if k != model.OpFieldRead && k != model.OpElemRead {
			return
		}
		if k == model.OpFieldRead {
			for _, t := range l.fieldTargets(f.tab.sym(model.SymIx(o.B[v]))) {
				l.add(edge{kind: model.EdgeVFieldWrite, src: self(f, uint32(i)), dst: l.ref(t, 0), aux: model.AuxPart, prov: exact})
			}
		}
		if o.A[v] == model.NoOperand {
			return
		}
	}
}
