package link

import (
	"crypto/sha256"
	"encoding/binary"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// tables are the type tables a type row lives in (a body's, a file fragment's or a type surface's), with their
// canonical type keys (model.TypeKeys).
type tables struct {
	*model.TypeKeys
	syms  *model.Syms
	types *model.Types
	mems  *model.TypeMembers
	strs  *model.Strings
}

func newTables(syms *model.Syms, types *model.Types, members *model.TypeMembers, strs *model.Strings, lits *model.Lits) *tables {
	return &tables{TypeKeys: model.NewTypeKeys(syms, types, members, strs, lits), syms: syms, types: types, mems: members, strs: strs}
}

func bodyTables(b *model.Body) *tables {
	return newTables(&b.Syms, &b.Types, &b.TypeMembers, &b.Strings, &b.Lits)
}

func fileTables(f *model.FileFragment) *tables {
	return newTables(&f.Syms, &f.Types, &f.TypeMembers, &f.Strings, &f.Lits)
}

func surfaceTables(s *model.TypeSurface) *tables {
	return newTables(&s.Syms, &s.Types, &s.TypeMembers, &s.Strings, &s.Lits)
}

func (t *tables) str(i model.StrIx) string {
	if i == model.NoStr || int(i) >= t.strs.Len() {
		return ""
	}
	return t.strs.At(i)
}

// methodKey is the identity of a method in a method set: its match key (the language's) and its signature's key.
func methodKey(match string, sig model.KeyHash) string {
	return match + "\x00" + string(sig[:])
}

// externalKey is the key link gives a declaration outside the repository: its stable key without condition.
func externalKey(pkg, recv, name string) model.KeyHash {
	return model.StableKey{Package: pkg, Name: name, Receiver: recv}.Hash()
}

// digest hashes byte strings.
func digest(parts ...[]byte) model.KeyHash {
	h := sha256.New()
	for _, p := range parts {
		h.Write(binary.LittleEndian.AppendUint64(nil, uint64(len(p))))
		h.Write(p)
	}
	var k model.KeyHash
	copy(k[:], h.Sum(nil))
	return k
}

// sigKey is the key a call through a value of type ix is matched by: the underlying signature of a named function
// type (a call of an Option or a HandlerFunc meets the function values of its signature), else the type's own key.
func (t *tables) sigKey(ix model.TypeIx) model.KeyHash {
	if ix != model.NoType && int(ix) < len(t.types.Kind) && t.types.Kind[ix] == model.TypeNamed {
		if e := t.types.Elem[ix]; e != model.NoType && int(e) < len(t.types.Kind) && t.types.Kind[e] == model.TypeFunc {
			return t.Key(e)
		}
	}
	return t.Key(ix)
}

func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// genericPostingKey is the posting key of the methods of match key match whose signatures name a type parameter:
// one run per match key, unioned with each (match, signature) run it may stand in for (methodRun).
func genericPostingKey(match string) model.KeyHash {
	return digest([]byte("generic method posting"), []byte(match))
}
