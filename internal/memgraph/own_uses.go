package memgraph

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// ownUses: whether the repository's own code (own_code.go) uses a declaration: it declares it, calls it (or
// a method it is a candidate of), reads or writes it, or has it from a base of one of its types. A list of the
// repository's code asks it of what a library's copy or a generated file names, so that an unrelated function of the
// same name in a library is told apart from the one meant.
//
// The bases are held for the languages whose types are deployed (basesOf); a library's copy in another language is used
// where it is called, read or written.
func init() {
	registerAttrs(&heldAttr{Name: "ownUses", Carriers: kinds(KindCallable, KindDecl), FromOwner: ownedK, Vocab: yesNo, Valid: yesNoValid, Joined: true, Asked: true,
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if k := gr.Kinds[n]; k == KindCallable || k == KindDecl {
				visit(yesNoOf(gr.ownUses(n)))
			}
		}})
}

func (gr *Graph) ownUses(n uint32) bool {
	if key, ok := gr.keys[n]; ok {
		if dot := strings.LastIndexByte(key, '.'); dot >= 0 && gr.ownBases[key[:dot]] {
			return true
		}
	}
	if gr.Kinds[n] == KindDecl {
		return gr.linkedFromOwn(n)
	}
	if gr.dispatchNode(n) { // a call by name of a type the repository does not use may still run a function it does
		found := false
		gr.Fwd.Edges(n, graphaccess.FamCall, func(r uint32) {
			if c := gr.Fwd.To[r]; !found && gr.Fn(c) {
				found = gr.ownUses(c)
			}
		})
		if found {
			return true
		}
	}
	return gr.ownCode(n) || gr.calledFromOwn(n)
}

// calledFromOwn reports whether a function of the repository's own code calls callable n: by a row of the call layer, at a site
// linked to it, or through a dispatch node it is a candidate of.
func (gr *Graph) calledFromOwn(n uint32) bool {
	found := gr.linkedFromOwn(n)
	gr.Rev.Edges(n, graphaccess.FamCall, func(r uint32) {
		if x := gr.Rev.To[r]; !found {
			found = gr.ownCode(x) || gr.dispatchNode(x) && gr.linkedFromOwn(x)
		}
	})
	return found
}

// linkedFromOwn reports whether an operation of the repository's own code is linked to node n: a call or a function value naming a
// callable, a read or a write of a declaration.
func (gr *Graph) linkedFromOwn(n uint32) bool {
	found := false
	for _, a := range []*Adj{&gr.Rev, &gr.Fwd} {
		a.Edges(n, graphaccess.FamLink, func(r uint32) {
			if x := a.To[r]; !found && gr.Kinds[x] == KindValue && gr.Owner[x] != model.NoIndex {
				found = gr.ownCode(gr.Owner[x])
			}
		})
	}
	return found
}

// holdOwnBases holds the types of basesOf a type of a source file has as a base, its bases' bases included: a set of
// their keys, made by one pass over the declared bases (each type is entered once).
func (gr *Graph) holdOwnBases() {
	gr.ownBases = map[string]bool{}
	var next []string
	for _, t := range gr.basesOf {
		if t.class == model.CodeClassSource {
			for _, b := range t.bases {
				next = append(next, b.Package+"."+b.Base)
			}
		}
	}
	for len(next) > 0 {
		k := next[len(next)-1]
		next = next[:len(next)-1]
		t, held := gr.basesOf[k]
		if !held || gr.ownBases[k] {
			continue
		}
		gr.ownBases[k] = true
		for _, b := range t.bases {
			next = append(next, b.Package+"."+b.Base)
		}
	}
}
