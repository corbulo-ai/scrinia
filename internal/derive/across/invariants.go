package across

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// heldLocals checks that every local a closure of the body holds is declared or named by an op of the body: a
// local's storage is the object of that op (storageOf), so a held local no op names has no object, and its type
// would be read off an op that names another thing.
func (a *fn) heldLocals() error {
	ops := &a.b.Ops
	named := make([]bool, len(a.b.Locals.Type))
	for i, k := range ops.Kind {
		a.w.Add(1)
		if l := int(ops.A[i]); (declaresLocal(k) || namesLocal(k)) && l < len(named) {
			named[l] = true
		}
	}
	for i, k := range ops.Kind {
		a.w.Add(1)
		if k != model.OpClosure {
			continue
		}
		for n, l := range a.extra(i) {
			a.w.Add(1)
			if int(l) >= len(named) || !named[l] {
				return fmt.Errorf("%w: the closure of op %d holds local %d%s, which no op of the body declares or names",
					store.ErrCorrupt, i, l, a.localNamed(int(l)))
			}
			if !a.heldFixed[model.LocalIx(l)] {
				continue
			}
			if v, ok := a.heldValue[[2]uint32{uint32(i), uint32(n)}]; !ok || int(v) >= len(a.b.Ops.Kind)+len(a.d.Merges.Block) {
				return fmt.Errorf("%w: the closure of op %d holds fixed local %d with no derived value of the body (capturedSet)",
					store.ErrCorrupt, i, l)
			}
		}
	}
	return nil
}

// localNamed is local l's name and declaration anchor as an error names it (" (x at bytes 10-11)"), empty for a
// local the body does not hold or a temporary.
func (a *fn) localNamed(l int) string {
	ls := &a.b.Locals
	if l >= len(ls.Name) || ls.Name[l] == model.NoStr {
		return ""
	}
	return fmt.Sprintf(" (%s at bytes %d-%d)", a.b.Strings.At(ls.Name[l]), ls.Site[l].Start, ls.Site[l].End)
}

// declaresLocal is whether an op of kind k declares the local of its operand A.
func declaresLocal(k model.OpKind) bool {
	return k == model.OpParam || k == model.OpCaptureIn || k == model.OpDefine
}

// namesLocal is whether an op of kind k that declares no local names the local of its operand A.
func namesLocal(k model.OpKind) bool {
	return k == model.OpAssign || k == model.OpUse || k == model.OpAddrLocal
}

// aggregateConstant is whether op i is a constant of an aggregate held in place: an allocation of its own. The
// absent value is never one, whatever type the body gives it: nil names no object. A body types nil as a struct
// when it was written against another release of a dependency than the one it is resolved with (a result that
// was a pointer there and is the struct here).
func (a *fn) aggregateConstant(i int) bool {
	o := &a.b.Ops
	if k := o.Kind[i]; k != model.OpLiteral && k != model.OpZero {
		return false
	}
	return a.inPlace(o.Type[i]) && !a.nilConstant(model.Operand(i))
}
