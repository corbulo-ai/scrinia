package link

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// macroApplied reports declaration d of fragment fr carrying an attribute macro (model.AttributeMacro, a fact the
// language states: Rust's proc-macro attributes, which the index does not expand), which may register or call it.
func macroApplied(fr *model.FileFragment, d model.DeclIx) bool {
	a := &fr.Attributes
	for k, t := range a.Target {
		if t == d && a.Kind[k] == model.AttributeMacro {
			return true
		}
	}
	return false
}

// scanCallables writes unit u's callables (its bodies fns) into scan sc in the unit-wide index order. A callable's
// key is its identity in the unit: link's rows, the call layer's nodes and the held graph name a callable of a unit
// by it, so two callables of one key cannot both be stored, and whichever was kept would take the other's facts.
// Such callables (the rows aside, setAside) are not callables of the scan: failRepeated records each key unresolved.
func scanCallables(u *store.Unit, fns []*fn, aside map[[2]uint32]bool, sc *model.LinkScan, in *model.Interner) error {
	byRow := map[[2]uint32]*fn{}
	for _, f := range fns {
		byRow[[2]uint32{f.file, f.row}] = f
	}
	c := &u.Rec.Callables
	cs := &sc.Callables
	for i := range c.Name {
		f, ok := byRow[[2]uint32{c.File[i], c.Row[i]}]
		if !ok {
			if aside[[2]uint32{c.File[i], c.Row[i]}] {
				continue
			}
			return fmt.Errorf("%w: callable %s has no body", store.ErrCorrupt, u.Rec.Strings.At(c.Name[i]))
		}
		test := int(c.File[i]) < len(u.Rec.Files.Class) && u.Rec.Files.Class[c.File[i]] == model.CodeClassTest
		flags := callableFlags(test, f.frag.Callables.Role[f.row], f.kind, f.frag.Decls.Flags[f.decl])
		if macroApplied(f.frag, f.decl) {
			flags |= model.CallableMacroApplied
		}
		if u.Rec.Head.Origin == model.CodeOriginLibrary { // no entry of the program but its initialisers (unseenLibraryCallers)
			flags &^= model.CallableOutside | model.CallableMain | model.CallableTest
		}
		cs.Key, cs.Name, cs.File = append(cs.Key, f.key), append(cs.Name, in.Intern(u.Rec.Strings.At(c.Name[i]))), append(cs.File, c.File[i])
		cs.Row, cs.Part, cs.Line = append(cs.Row, c.Row[i]), append(cs.Part, c.Part[i]), append(cs.Line, c.Line[i])
		cs.Flags = append(cs.Flags, flags)
		row := uint32(len(cs.Key) - 1) // a callable table of the unit's own callables: fewer than its declarations
		at := &f.frag.Attributes
		for a, k := range at.Kind {
			if k == model.AttributeExport && at.Target[a] == f.decl && at.Key[a] != model.NoStr {
				xn := &sc.ExportNames
				xn.Callable, xn.Name = append(xn.Callable, row), append(xn.Name, in.Intern(f.frag.Strings.At(at.Key[a])))
			}
		}
	}
	return nil
}
