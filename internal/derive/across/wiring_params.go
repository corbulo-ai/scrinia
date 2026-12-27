package across

import "github.com/corbulo-ai/scrinia/internal/model"

// paramOf is the position of the parameter operand x is, directly or through its one Exact definition (a Use of
// the parameter's local); model.NoIndex for any other operand. A registration inside a function whose path or
// handler is that function's parameter (a wrapper: goshs's CustomMux.Handle(pattern, handler)) is one route at each
// call of the function, which the wiring run expands (WiringRecord instances).
func (a *fn) paramOf(x model.Operand) uint32 {
	if !a.valid(x) {
		return model.NoIndex
	}
	o := &a.b.Ops
	v := uint32(x)
	if o.Kind[v] == model.OpUse {
		d, ok := a.exactDefs()[v]
		if !ok || int(d) >= len(o.Kind) {
			return model.NoIndex
		}
		v = d
	}
	if o.Kind[v] != model.OpParam || model.ParamKind(o.Sub[v]) != model.ParamPositional {
		return model.NoIndex
	}
	return uint32(o.B[v])
}

// operandOrNone is operand s of op i, or model.NoOperand when s is 0 (no operand).
func (a *fn) operandOrNone(i int, s uint32) model.Operand {
	if s == 0 {
		return model.NoOperand
	}
	return a.operand(i, s)
}
