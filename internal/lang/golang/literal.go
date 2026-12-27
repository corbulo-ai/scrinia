package golang

import (
	"go/constant"
	"go/types"
	"math"

	"github.com/corbulo-ai/scrinia/internal/model"
)

type constantValue = constant.Value

// litOf is the literal kind, fixed-width bits and exact text of a constant of type typ.
func litOf(v constant.Value, typ types.Type) (kind model.LitKind, bits uint64, text string) {
	isRune := false
	if b, ok := types.Unalias(typ).(*types.Basic); ok && (b.Name() == "rune" || b.Kind() == types.UntypedRune) {
		isRune = true
	}
	switch v.Kind() {
	case constant.Bool:
		if constant.BoolVal(v) {
			return model.LitBool, 1, ""
		}
		return model.LitBool, 0, ""
	case constant.String:
		return model.LitString, 0, constant.StringVal(v)
	case constant.Int:
		bits := uint64(0)
		if i, ok := constant.Int64Val(v); ok {
			bits = uint64(i)
		} else if u, ok := constant.Uint64Val(v); ok {
			bits = u
		}
		if isRune {
			return model.LitRune, bits, ""
		}
		if b, ok := under(typ).(*types.Basic); ok && b.Info()&types.IsFloat != 0 {
			f, _ := constant.Float64Val(v)
			return model.LitFloat, math.Float64bits(f), v.ExactString()
		}
		return model.LitInt, bits, v.ExactString()
	case constant.Float:
		f, _ := constant.Float64Val(v)
		return model.LitFloat, math.Float64bits(f), v.ExactString()
	case constant.Complex:
		return model.LitImaginary, 0, v.String()
	case constant.Unknown:
	}
	return model.LitInt, 0, v.ExactString()
}
