package across

import "github.com/corbulo-ai/scrinia/internal/model"

// symKey is the declaration key a body's symbol names (without a presence condition: the key link's rows give a
// declaration outside the unit); zero for no symbol.
func (a *fn) symKey(s model.SymIx) model.KeyHash {
	sy := &a.b.Syms
	if s == model.NoSym || int(s) >= len(sy.Kind) {
		return model.KeyHash{}
	}
	return model.StableKey{Package: a.str(sy.Pkg[s]), Receiver: a.str(sy.Recv[s]), Name: a.str(sy.Name[s])}.Hash()
}

// fieldKey is the variable of field s's cells: the declared field's, or in a language of model.UnitNamedMembers the
// member name's — an object literal's member, an interface's and a class's of one name are one run-time member.
func (a *fn) fieldKey(s model.SymIx) key {
	if a.sem&model.UnitNamedMembers != 0 && s != model.NoSym && int(s) < len(a.b.Syms.Kind) {
		return key{kind: model.PartitionField, of: a.memberKey(model.StableKey{Name: a.str(a.b.Syms.Name[s])})}
	}
	return key{kind: model.PartitionField, of: a.symKey(s)}
}

// memberKey is the key of field declaration k's variable: its declaration key, or in a language of
// model.UnitNamedMembers its name's.
func (a *fn) memberKey(k model.StableKey) model.KeyHash {
	if a.sem&model.UnitNamedMembers != 0 {
		k = model.StableKey{Name: k.Name}
	}
	return k.Hash()
}
