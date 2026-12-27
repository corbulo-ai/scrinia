package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Who wrote an op, and what the member a field op names is, read from the stored rows of its body:
//   - writtenBy is Macro where a macro's definition spells the op's own token (its Expansions row) and File where
//     the file the op stands in does (no row, in a fragment that states which ops a macro wrote:
//     model.DeclaredExpansionsStated); none where the fragment does not state it (written before, or a language
//     whose expanded ops carry OpExpanded alone).
//   - a Macro op holds macro (the macro's name), expansion (which expansion of its callable: the ops of one expansion
//     share it), and, where the definition is a repository file's, macroFile (its path) and macroLine (the token's
//     line there).
//   - memberKind is the kind of the member a field op names (its symbol's: Constant for an enumeration's member, whose
//     write is its declaration's initialiser), memberFlags what the language states of it (Attribute: an attribute
//     written on a markup element).

const (
	writtenFile  = "File"
	writtenMacro = "Macro"
)

func init() {
	registerAttrs(
		&heldAttr{Name: "writtenBy", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			f, i, ok := gr.opOf(n)
			switch {
			case !ok:
			case f.b.ExpansionOf(model.OpIx(i)) >= 0:
				visit(writtenMacro)
			case gr.expansionsStated[f.fileNode-gr.fileBase]:
				visit(writtenFile)
			}
		}},
		// expanded is true on the value of an op an expansion produced (model.OpExpanded: a macro's own tokens or a
		// derive's generated code); for a language that states no writer (Rust), it is the only mark of such an op
		&heldAttr{Name: "expanded", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if f, i, ok := gr.opOf(n); ok && f.b.Ops.Flags[i]&model.OpExpanded != 0 {
				visit("true")
			}
		}},
		&heldAttr{Name: "macro", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if f, r, ok := gr.expansionRow(n); ok {
				visit(f.b.Strings.At(f.b.Expansions.Macro[r]))
			}
		}},
		&heldAttr{Name: "expansion", Carriers: kinds(KindValue), Num: func(gr *Graph, n uint32) (uint32, bool) {
			if f, r, ok := gr.expansionRow(n); ok {
				return f.b.Expansions.Expansion[r], true
			}
			return 0, false
		}},
		&heldAttr{Name: "macroFile", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if f, r, ok := gr.expansionRow(n); ok && f.b.Expansions.File[r] != model.NoStr {
				visit(f.b.Strings.At(f.b.Expansions.File[r]))
			}
		}},
		&heldAttr{Name: "macroLine", Carriers: kinds(KindValue), Num: func(gr *Graph, n uint32) (uint32, bool) {
			if f, r, ok := gr.expansionRow(n); ok && f.b.Expansions.File[r] != model.NoStr {
				return f.b.Expansions.Line[r], true
			}
			return 0, false
		}},
		&heldAttr{Name: "memberKind", Carriers: kinds(KindValue), Vocab: enumVocab(model.SymKindValues()),
			Valid: func(v uint32) bool { return model.SymKind(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, s, ok := gr.memberSym(n); ok {
					visit(uint32(f.b.Syms.Kind[s]))
				}
			}},
		&heldAttr{Name: "memberFlags", Carriers: kinds(KindValue), Bits: true,
			Vocab: bitVocab(func(v model.SymFlags) bool { return v.Valid() }),
			Valid: func(v uint32) bool { return uint32(model.SymFlags(v)) == v && model.SymFlags(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, s, ok := gr.memberSym(n); ok && int(s) < len(f.b.Syms.Flags) && f.b.Syms.Flags[s] != 0 {
					visit(uint32(f.b.Syms.Flags[s]))
				}
			}},
	)
}

// expansionRow is the Expansions row of value n's op, if a macro wrote it.
func (gr *Graph) expansionRow(n uint32) (*fnInfo, int, bool) {
	f, i, ok := gr.opOf(n)
	if !ok {
		return nil, 0, false
	}
	r := f.b.ExpansionOf(model.OpIx(i))
	return f, r, r >= 0
}

// memberSym is the symbol of the member value n's field op names, if it is one.
func (gr *Graph) memberSym(n uint32) (*fnInfo, uint32, bool) {
	f, i, ok := gr.opOf(n)
	if !ok || !fieldOps[f.b.Ops.Kind[i]] {
		return nil, 0, false
	}
	s := uint32(f.b.Ops.B[i])
	return f, s, s < uint32(len(f.b.Syms.Kind))
}
