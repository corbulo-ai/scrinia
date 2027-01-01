package memgraph

import (
	"sync"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// typePairs keeps what typesApart found, by the two keys.
type typePairs struct {
	mu sync.Mutex
	at map[[2]string]bool
}

// typesApart reports whether, in the code of node n, an object of struct type a shares no memory with one of struct type b: they are two
// declarations of the repository, and neither holds a value of the other in place, directly or in what it holds. A write through a pointer to
// the one leaves every value of the other as it was. False wherever that is not known: a type the repository does not declare, a
// class or an interface (an object may be of several that do not name each other), a type whose memory unsafe code takes another
// way, and a language that checks no access to memory (to read past an object is undefined there): a cast or a union makes one
// object of two types.
func (gr *Graph) typesApart(n uint32, a, b string) bool {
	if l, ok := gr.languageOf(n); !ok || gr.langProfiles[l].MissingRead == model.MissingReadInvalid || gr.langProfiles[l].MissingRead == model.MissingReadUndefined {
		return false
	}
	if a == "" || b == "" || a == b {
		return false
	}
	k := [2]string{min(a, b), max(a, b)}
	gr.apart.mu.Lock()
	defer gr.apart.mu.Unlock()
	apart, known := gr.apart.at[k]
	if !known {
		x, okx := gr.ownStruct(a)
		y, oky := gr.ownStruct(b)
		apart = okx && oky && !gr.holdsInPlace(x, y) && !gr.holdsInPlace(y, x)
		if gr.apart.at == nil {
			gr.apart.at = map[[2]string]bool{}
		}
		gr.apart.at[k] = apart
	}
	return apart
}

// ownStruct is the one struct type of the repository that key names; false for another kind of type, or where its values are reached
// by unsafe code.
func (gr *Graph) ownStruct(key string) (uint32, bool) {
	t, ok := gr.typeByKey[key]
	if !ok || t == noType || gr.typeKinds[t] != model.TypeDeclStruct {
		return 0, false
	}
	unsafe := false
	gr.Rev.Edges(t, graphaccess.FamLink, func(e uint32) {
		unsafe = unsafe || gr.Rev.Kind[e] == model.EdgeTOwnerEscape && gr.Rev.Reason[e] == model.ReasonUnsafeAccess
	})
	return t, !unsafe
}

// holdsInPlace reports whether a value of type t has one of type of inside it: embedded, inherited, in a field or an element, or as what
// a type it holds is made over, and not behind a pointer.
func (gr *Graph) holdsInPlace(t, of uint32) bool {
	seen, queue := map[uint32]bool{t: true}, []uint32{t}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
			to, k, aux := gr.Fwd.To[e], gr.Fwd.Kind[e], gr.Fwd.Aux[e]
			in := k == model.EdgeTEmbeds || k == model.EdgeTInherits ||
				k == model.EdgeTOwnerEscape && aux&model.AuxContained != 0 && (aux&model.AuxThroughPointer == 0 || aux&model.AuxTypeArg != 0)
			if in && !seen[to] && gr.isTypeDecl(to) {
				seen[to] = true
				queue = append(queue, to)
			}
		})
	}
	return seen[of]
}

// readsOtherObject reports whether read m takes a struct, or a field of one, that shares no memory with any of the structs whose
// members path names: what was written at path is not in what m reads.
func (gr *Graph) readsOtherObject(m uint32, path string) bool {
	of := gr.memberOwner(m)
	if of == "" {
		if acc, _ := gr.accessOf(m); acc != accessWhole {
			return false
		}
		of = gr.valueTypeKey(m)
	}
	if of == "" || path == "" || path == pathUnknown {
		return false
	}
	for p := path; p != ""; {
		_, owner, below, ok := pathHeadOwned(p)
		if !ok || p == pathUnknown || !gr.typesApart(m, owner, of) {
			return false
		}
		p = below
	}
	return true
}

// valueTypeKey is the key of the named type that value m is of; "" for a value of another type.
func (gr *Graph) valueTypeKey(m uint32) string {
	f, i, ok := gr.opOf(m)
	if !ok {
		return ""
	}
	t := f.b.Ops.Type[i]
	if t == model.NoType || int(t) >= len(f.b.Types.Kind) || f.b.Types.Kind[t] != model.TypeNamed {
		return ""
	}
	return f.typeKeys()[t]
}
