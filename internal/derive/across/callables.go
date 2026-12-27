package across

import "github.com/corbulo-ai/scrinia/internal/model"

// callableKey is the declaration key of the callable symbol s names: symKey with the ordinal that tells a closure
// from its parent's others; zero for no symbol.
func (a *fn) callableKey(s model.SymIx) model.KeyHash {
	sy := &a.b.Syms
	if s == model.NoSym || int(s) >= len(sy.Kind) {
		return model.KeyHash{}
	}
	return model.StableKey{Package: a.str(sy.Pkg[s]), Receiver: a.str(sy.Recv[s]), Name: a.str(sy.Name[s]), Ordinal: sy.Ord[s]}.Hash()
}

// callableKinds are the object kinds that are one known callable: the op of each names its declaration.
var callableKinds = map[model.ObjectKind]bool{model.ObjFunction: true, model.ObjClosure: true, model.ObjBound: true}
