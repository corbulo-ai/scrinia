package memgraph

import (
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/imports"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A call that prints or encodes what it is given runs methods of it, and of what it holds (model.Prints): the Error of an error in a field of a struct.
// Those of the program are callees of the call (FamPrinted). Of an interface, and of a type that is not known, it is not known what runs: the list of the
// callees is open, for a reason of its own (ReasonPrintedValue), which is not that of a call of code that is not known.

// FamPrinted is a call that prints or encodes → each method of the program that this runs.
const FamPrinted graphaccess.Family = 157

func init() {
	Families = append(Families, FamPrinted)
	familyNames[FamPrinted] = "printed"
	familyDecls[FamPrinted] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindCallable}}, Compl: true}
}

// printed is what a call that prints runs besides.
type printed struct {
	own    []uint32 // methods of the program
	open   []string // the types of which it is not known, each once
	before bool     // the file was read before this was kept
	linked bool     // open rows of the call itself, to the methods of error, fmt.Stringer and their like, say that it is not known
}

// printedDetail is the detail of the rule whose gap says what text does.
const printedDetail = "prints"

// text is what the gap of a call that prints says.
func (p *printed) text() string {
	if p.before {
		return "this index was made before what a call prints was kept: it may run a String, Error, Format or Marshal method of the program"
	}
	return "prints a value whose String, Error, Format or Marshal method is not known: " + strings.Join(p.open, ", ")
}

func (p *printed) unknown() bool { return p != nil && (p.before || len(p.open) > 0) }

// notePrinted reads what the program's calls print.
func (gr *Graph) notePrinted() {
	gr.printed = map[uint32]*printed{}
	named := map[string][]uint32{}
	for n, f := range gr.fns {
		if f != nil && gr.ownGo(f.fileNode) {
			named[gr.keys[uint32(n)]] = append(named[gr.keys[uint32(n)]], uint32(n))
		}
	}
	for _, f := range gr.fns {
		if f == nil || f.absent || !gr.ownGo(f.fileNode) {
			continue
		}
		if gr.printsUnstated[f.fileNode-gr.fileBase] {
			gr.notePrintedBefore(f)
			continue
		}
		t := &f.b.Prints
		for i, op := range t.Call {
			v := f.value(uint32(op))
			p := gr.printed[v]
			if p == nil {
				p = &printed{}
				gr.printed[v] = p
			}
			if s := t.Method[i]; s != model.NoSym {
				key, _ := symKey(f.b, s)
				if len(named[key]) > 0 {
					p.own = append(p.own, named[key]...)
					continue
				}
				p.open = append(p.open, key) // the program declares it, in code that is not held
				continue
			}
			p.open = append(p.open, printedType(f.b, t.Type[i]))
		}
	}
	for _, p := range gr.printed {
		slices.Sort(p.own)
		slices.Sort(p.open)
		p.own, p.open = slices.Compact(p.own), slices.Compact(p.open)
	}
}

// notePrintedBefore notes the calls of f that print, where its file does not say what: all that are given more than constants.
func (gr *Graph) notePrintedBefore(f *fnInfo) {
	o := &f.b.Ops
	for i, k := range o.Kind {
		if k != model.OpCall || uint32(o.A[i]) >= uint32(len(o.Kind)) || o.Kind[o.A[i]] != model.OpFuncRef {
			continue
		}
		key, _ := symKey(f.b, model.SymIx(o.A[o.A[i]]))
		p, ok := imports.Printers[key]
		if !ok {
			continue
		}
		for s := uint32(3 + p.From); ; s++ { //nolint:gosec // a printer's first argument is 0 or 1
			a, ok := f.b.CallOperand(model.OpIx(i), s)
			if !ok {
				break
			}
			if o.Kind[a] != model.OpLiteral && o.Kind[a] != model.OpZero {
				gr.printed[f.value(uint32(i))] = &printed{before: true}
				break
			}
		}
	}
}

// printedType is type t of b by its name, as a source has it.
func printedType(b *model.Body, t model.TypeIx) string {
	if int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypePointer {
		t = b.Types.Elem[t]
	}
	if int(t) >= len(b.Types.Kind) {
		return "a type that is not known"
	}
	if s := b.Types.Sym[t]; s != model.NoSym {
		if key, ok := symKey(b, s); ok {
			return strings.TrimPrefix(key, ".")
		}
	}
	if b.Types.Kind[t] == model.TypeInterface {
		return "any"
	}
	return fmt.Sprintf("a type that is not known (%s)", b.Types.Kind[t])
}

// printedRows appends the rows from each call that prints to the methods that it runs.
func (gr *Graph) printedRows(rows []row) []row {
	for v, p := range gr.printed {
		for _, m := range p.own {
			rows = append(rows, row{from: v, to: m, fam: FamPrinted, compl: model.CompletenessClosedSet})
		}
	}
	return rows
}

// askedToPrint are the methods by which link names what fmt calls of a value whose type it does not know.
var askedToPrint = map[string]bool{"fmt.Formatter.Format": true, "error.Error": true, "fmt.Stringer.String": true, "fmt.GoStringer.GoString": true}

// asksToPrint reports whether row e of the call at its end is an open one to a method that prints.
func (gr *Graph) asksToPrint(e uint32) bool {
	return gr.Fwd.Kind[e] == model.EdgeKCallback && gr.Fwd.Compl[e] == model.CompletenessOpen && askedToPrint[gr.keys[gr.Fwd.To[e]]]
}

// linkedPrints notes which calls that print have open rows of their own that say so.
func (gr *Graph) linkedPrints() {
	for v, p := range gr.printed {
		gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) { p.linked = p.linked || gr.asksToPrint(e) })
	}
}

// onlyPrints reports whether all that is open of call n is which methods of what it prints it runs, where cands are its open rows.
func (gr *Graph) onlyPrints(n uint32, cands []ResEdge) bool {
	p := gr.printed[n]
	if !p.unknown() || !p.linked {
		return false
	}
	only := true
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		if gr.Fwd.Compl[e] == model.CompletenessOpen && !gr.asksToPrint(e) {
			only = false
		}
	})
	return only && len(cands) > 0
}

func init() {
	registerAttrs(&heldAttr{Name: "printsUnknown", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid,
		Has: func(gr *Graph, n uint32) bool { return gr.printed[n] != nil },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if p := gr.printed[n]; p != nil {
				visit(yesNoOf(p.unknown() && !p.linked)) // else its own rows are what is open
			}
		}})
}
