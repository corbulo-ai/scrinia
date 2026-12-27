package memgraph

import (
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamAccessPath and the attribute accessPath hold the access path of a field or element access (derive-across
// AcrossAccessPaths), as across stores it:
//
//   - the attribute accessPath of the access value: its steps from the value its chain starts at outward, a field by
//     its name (joined by "."), an element by "[]" (a.b.c: "b.c"; positions[who].amount: "positions[].amount");
//   - FamAccessPath: the access value → the value its chain starts at (slot 0), and → each element step's key operand
//     (slot 1 + the step's position in the path: positions[who].amount → who at slot 2).
//
// A chain rooted at a local's address, and an access of a body whose across facts are absent, hold neither.
const FamAccessPath graphaccess.Family = 68 // the cell range (graph.go famCount): a path names a storage cell

func init() {
	Families = append(Families, FamAccessPath)
	familyNames[FamAccessPath] = "access-path"
	familyDecls[FamAccessPath] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}}, Slot: true,
		SlotMeans: "0 the value the access's chain starts at; 1 + a step's position for an element step's key operand", SlotInAnswer: true}
	registerAttrs(
		&heldAttr{Name: "accessPath", Carriers: kinds(KindValue), Key: func(gr *Graph, n uint32) (string, bool) {
			f, i, ok := gr.opOf(n)
			if !ok || f.x == nil {
				return "", false
			}
			r, ok := accessPathRow(f, i)
			if !ok {
				return "", false
			}
			p := &f.x.Paths
			sp := p.Fields[r]
			var b strings.Builder
			for k := sp.Off; k < sp.Off+sp.N; k++ {
				key, field := model.NoIndex, model.NoStr // a column the part's layout does not store holds no rows
				if int(k) < len(p.Key) {
					key = p.Key[k]
				}
				if int(k) < len(p.Field) {
					field = p.Field[k]
				}
				switch {
				case key != model.NoIndex: // an element step, by its key operand
					b.WriteString("[]")
				case field != model.NoStr:
					if b.Len() > 0 {
						b.WriteByte('.')
					}
					b.WriteString(f.x.Strings.At(field))
				default: // a part whose layout stores neither the step's field nor its key: the path is not known
					return "", false
				}
			}
			return b.String(), true
		}},
		// accessVariable (on an access): the operation that names the first field of its path (its handle, a space and the
		// field's name): the access itself where that field is its last step. None where the path starts with an element.
		&heldAttr{Name: "accessVariable", Carriers: kinds(KindValue), Key: func(gr *Graph, n uint32) (string, bool) {
			f, i, ok := gr.opOf(n)
			if !ok || f.x == nil {
				return "", false
			}
			r, ok := accessPathRow(f, i)
			if !ok {
				return "", false
			}
			p := &f.x.Paths
			sp := p.Fields[r]
			if sp.N == 0 || int(sp.Off) >= len(p.Field) || p.Field[sp.Off] == model.NoStr {
				return "", false
			}
			for k := uint32(1); k < sp.N; k++ {
				i = uint32(f.b.Ops.A[i]) // each step's base is the operation of the step before it (derive across recordPaths)
			}
			return gr.handle(f.value(i)).String() + " " + f.x.Strings.At(p.Field[sp.Off]), true
		}},
	)
}

// accessPathRow is the AcrossAccessPaths row of op i of callable f.
func accessPathRow(f *fnInfo, i uint32) (int, bool) {
	p := &f.x.Paths
	r := sort.Search(len(p.Op), func(k int) bool { return uint32(p.Op[k]) >= i })
	return r, r < len(p.Op) && uint32(p.Op[r]) == i
}

// accessPathRows appends callable f's FamAccessPath rows. A generation stored before the paths stated element steps
// has no Key column: its rows are the roots alone.
func accessPathRows(out []row, f *fnInfo) []row {
	if f.x == nil {
		return out
	}
	p := &f.x.Paths
	for r, op := range p.Op {
		if uint32(op) >= f.n[0] || p.Root[r] >= f.n[0] {
			continue
		}
		from := f.value(uint32(op))
		out = append(out, row{from: from, to: f.value(p.Root[r]), fam: FamAccessPath})
		sp := p.Fields[r]
		for k := sp.Off; k < sp.Off+sp.N && int(k) < len(p.Key); k++ {
			if v := p.Key[k]; v != model.NoIndex && v < f.n[0] {
				out = append(out, row{from: from, to: f.value(v), fam: FamAccessPath, slot: 1 + k - sp.Off})
			}
		}
	}
	return out
}
