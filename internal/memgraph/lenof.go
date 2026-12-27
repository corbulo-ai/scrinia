package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamLenOf is the family from a value that is a length to the value whose length it is: an OperatorLen → its operand (Go's len(p)); a
// library call whose rule guarantees its result is the length of one of its operands (model.AcrossLibraryFacts:
// Value of result 0 Eq Len of the operand, on every return) → that operand (Rust's v.len(), whose rule states it).
// A Bounds guard of an index reads it: a comparison of a length of the indexed value.
const FamLenOf graphaccess.Family = 48

// FamAsLongAs is the family from a library call to the operand its result is as long as, by its rule (Len of result 0 Eq
// Len of the operand, on every return): a view of the whole of it (Rust's v.as_slice(), s.as_bytes()).
const FamAsLongAs graphaccess.Family = 149

func init() {
	Families = append(Families, FamLenOf, FamAsLongAs)
	familyNames[FamLenOf], familyNames[FamAsLongAs] = "len-of", "as-long-as"
	familyDecls[FamLenOf] = famDecl{Fanout: Bounded(1), Pairs: []pair{{KindValue, KindValue}}}
	familyDecls[FamAsLongAs] = famDecl{Fanout: Bounded(1), Pairs: []pair{{KindValue, KindValue}}}
}

// lenOfRows appends callable f's FamLenOf and FamAsLongAs rows.
func lenOfRows(out []row, f *fnInfo) []row {
	o := &f.b.Ops
	nops := uint32(len(o.Kind))
	for i, k := range o.Kind {
		if k == model.OpOperator && model.OperatorKind(o.Sub[i]) == model.OperatorLen && uint32(o.A[i]) < nops {
			out = append(out, row{from: f.value(uint32(i)), to: f.value(uint32(o.A[i])), fam: FamLenOf})
		}
	}
	if f.x == nil {
		return out
	}
	for k := range f.x.LibFacts.Call {
		c := f.x.LibFacts.Call[k]
		fam := FamLenOf
		s, ok := lengthFact(&f.x.LibFacts, k, model.FactValue)
		if !ok {
			fam = FamAsLongAs
			s, ok = lengthFact(&f.x.LibFacts, k, model.FactLen)
		}
		if ok && uint32(c) < nops {
			if v, ok := f.b.CallOperand(c, s); ok {
				// the operand itself; for a Rust `v.len()` on an owned local, &v: an address a guard ties to the
				// local's definition (local-def)
				out = append(out, row{from: f.value(uint32(c)), to: f.value(uint32(v)), fam: fam})
			}
		}
	}
	return out
}

// lengthFact is the operand slot whose length fact row k says measure of (the value, or the length) of the call's result
// 0 is, on every return: Eq Len of the operand, unscaled, as the call returns; false for any other fact.
func lengthFact(fs *model.AcrossLibraryFacts, k int, of model.FactMeasure) (uint32, bool) {
	ok := fs.End[k] == model.EndResult && fs.Slot[k] == 0 && fs.Field[k] == (model.KeyHash{}) && fs.Measure[k] == of &&
		fs.Op[k] == model.FactEq && fs.FromEnd[k] == model.EndMemory && fs.FromField[k] == (model.KeyHash{}) &&
		fs.FromMeasure[k] == model.FactLen && fs.Divide[k] == 0 && fs.Add[k] == 0 && fs.Before[k] == 0 && fs.When[k].N == 0
	return fs.FromSlot[k], ok
}

// libraryLength reports op i of f a library call whose result 0 a rule guarantees is an operand's length.
func (f *fnInfo) libraryLength(i uint32) bool {
	if f.x == nil {
		return false
	}
	for k, c := range f.x.LibFacts.Call {
		if uint32(c) == i {
			if _, ok := lengthFact(&f.x.LibFacts, k, model.FactValue); ok {
				return true
			}
		}
	}
	return false
}
