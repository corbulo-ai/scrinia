package memgraph

import (
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// forwardHeld is the part of the generation's below run the forward memory follow reads (belowrun_forward.go): the
// read-below sets and the escapes. A load without a present record holds none, and the follow then enters every
// callee (memforward_gate.go).
type forwardHeld struct {
	rec    *model.BelowRecord
	keyRow map[varKey]uint32 // read-below key → its row of rec.ReadKeys
	read   *keyDAG           // the read-below sets over the bound calls (Read's components)
	any    *keyDAG           // the read-below sets over every call that is no spawn (Set's components)
}

// HoldForward holds the forward follow's part of below record rec (nil or Absent: none). The reach run holds it
// before it runs (the below run is stored first); HoldBelow holds it with the rest of the record.
func (gr *Graph) HoldForward(rec *model.BelowRecord) error {
	gr.fwdBelow = forwardHeld{}
	gr.holdChanAliases(nil)
	gr.holdValueCalls(nil)
	if rec == nil || rec.Head.Absent != model.ReasonInvalid {
		return nil
	}
	if int(rec.Head.Nodes) != len(gr.cl.Nodes.Unit) {
		return fmt.Errorf("%w: the below run holds %d nodes, the call layer %d", store.ErrCorrupt, rec.Head.Nodes, len(gr.cl.Nodes.Unit))
	}
	gr.holdChanAliases(rec)
	gr.holdValueCalls(rec)
	rows := make(map[varKey]uint32, rec.ReadKeys.Len())
	for i := range rec.ReadKeys.Spans {
		text := rec.ReadKeys.At(model.StrIx(i))
		kind, key, ok := strings.Cut(text, ":")
		k, err := strconv.ParseUint(kind, 10, 8)
		b, herr := hex.DecodeString(key)
		var vk varKey
		if !ok || err != nil || herr != nil || len(b) != len(vk.key) {
			return fmt.Errorf("%w: the below run's read-below key %q", store.ErrCorrupt, text)
		}
		vk.kind = model.PartitionKind(k)
		copy(vk.key[:], b)
		rows[vk] = uint32(i)
	}
	gr.fwdBelow = forwardHeld{rec: rec, keyRow: rows,
		read: newKeyDAG(rec.ReadSets, rec.ReadMembers, rec.ReadBelow, rec.ReadBelowComp, rec.ReadKeys.Len()),
		any:  newKeyDAG(rec.ReadAnyOwn, rec.ReadMembers, rec.Below, rec.BelowComp, rec.ReadKeys.Len())}
	return nil
}

// readBelow reports whether a read at or below callable c may take a written cell of variable v (its key is in c's
// read-below set); known is false when the generation holds no below record (every callee is then entered).
func (gr *Graph) readBelow(c uint32, v cellbind.Var) (holds, known bool) {
	r := gr.fwdBelow.rec
	if r == nil {
		return false, false
	}
	return gr.readIn(gr.fwdBelow.read, r.Read, c, v)
}

// readAnyBelow is readBelow over every call below c, bound or not (model.BelowRecord.ReadAnyOwn).
func (gr *Graph) readAnyBelow(c uint32, v cellbind.Var) (holds, known bool) {
	r := gr.fwdBelow.rec
	if r == nil {
		return false, false
	}
	return gr.readIn(gr.fwdBelow.any, r.Set, c, v)
}

// readIn reports whether the read-below set of node c in family d (comp: each node's component) holds variable v's
// key; known is false when c is past the column.
func (gr *Graph) readIn(d *keyDAG, comp []uint32, c uint32, v cellbind.Var) (holds, known bool) {
	if int(c) >= len(comp) {
		return false, false
	}
	row, ok := gr.fwdBelow.keyRow[varKey{v.Kind, v.Key}]
	if !ok {
		return false, true // no function anywhere names the key
	}
	return d.holds(comp[c], row), true
}

// escapeBelow is the least reason of the code with no facts an object handed into callable c through its object
// obj (a parameter, the receiver, a capture) can reach at or below c; ReasonInvalid when it reaches none.
func (gr *Graph) escapeBelow(c, obj uint32) model.Reason {
	r := gr.fwdBelow.rec
	if r == nil || int(c) >= len(r.Escapes) {
		return model.ReasonInvalid
	}
	sp := r.Escapes[c]
	objs := r.EscObj[sp.Off : sp.Off+sp.N]
	i := sort.Search(len(objs), func(i int) bool { return objs[i] >= obj })
	if i < len(objs) && objs[i] == obj {
		return r.EscWhy[sp.Off+uint32(i)]
	}
	return model.ReasonInvalid
}
