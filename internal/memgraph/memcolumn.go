package memgraph

import (
	"encoding/binary"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A call that writes a row's columns through its destinations by position (model.EffectColumn: row.Scan(&id, &status))
// gives each destination one column. The follow of a value written there goes on from the row at the member path of
// that column (columnMember), which every step that keeps a value keeps, to the store call that returned the row:
// there it takes the fields the statement returns at that position alone (columnHolds).

// auxColumn is the part of a FamLibCell edge's Aux stating the column its destination takes: its position plus one; 0
// where no rule states one (a call of another kind, or a generation stored before the role was).
const auxColumn = 1<<16 - 1

const columnPrefix = "\x00column "

// columnMember is the path member of the row's output column at position n.
func columnMember(n uint32) string {
	return columnPrefix + string(binary.BigEndian.AppendUint32(nil, n))
}

// columnWritten is the auxColumn of what library call op c of f writes through operand slot to: a destination written
// at the call, counted from the first. None is stated for a list spread at the call (Scan(dest...)), nor for a lone
// destination, which may take the whole row (pgx's RowScanner); otherwise its statement returns one column.
func columnWritten(f *fnInfo, c, to uint32) uint32 {
	e := &f.x.Effects
	lo, _ := slices.BinarySearch(e.Call, model.OpIx(c))
	var slots []uint32 // each once: the rules of several candidates state the same operands
	for n := lo; n < len(e.Call) && uint32(e.Call[n]) == c; n++ {
		if e.Role[n] == model.EffectColumn && !slices.Contains(slots, e.Operand[n]) {
			slots = append(slots, e.Operand[n])
		}
	}
	at := slices.Index(slots, to) + 1
	if len(slots) < 2 || at > auxColumn {
		return 0
	}
	return uint32(at)
}

// columnHolds reports whether a fact at a store call's rows n takes the store hop k (in a) to a field: any, but for a
// fact at a column, the ones the statement returns there. Where it states none (SELECT *, an expression, a part not
// read) each field it returns is a candidate, and the answer open.
func (r *run) columnHolds(f fact, n uint32, a *Adj, k uint32) bool {
	head, _, _ := pathHead(r.gr.memberPath(f.read))
	digits, ok := strings.CutPrefix(head, columnPrefix)
	if !ok {
		return true
	}
	column, stated, starred := binary.BigEndian.Uint32([]byte(digits)), false, false
	a.Edges(n, FamStoreFlow, func(j uint32) {
		starred = starred || a.Slot[j] == model.NoIndex
		stated = stated || a.Slot[j] == column
	})
	if stated && !starred {
		return a.Slot[k] == column
	}
	r.brkKey("", ResBreak{At: n, Kind: "not_modelled", Reason: model.ReasonStatementNotRead, Far: n,
		Detail: "which field the statement returns at the column read is not stated: each field it returns is a candidate"})
	return true
}
