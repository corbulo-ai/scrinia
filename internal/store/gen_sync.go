package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// GenSyncName is the record name of the generation's sync run (model.SyncRecord, section SecGenSync of a
// KindGenSync blob), stored under its manifest address after the call layer it is numbered by: named by the
// version of the code that computes it (code, the reader's: memgraph.SyncCode) and of the call-layer code, as the
// network record is (GenNetworkName).
func GenSyncName(code [32]byte) string {
	return codeName("sync", run.KeyOf([]byte("sync"), code[:], callLayerCode[:]))
}

// checkSync reports a record whose columns disagree: per send, event, root, held, entry and item row one entry in
// each of its columns, every span within the rows it runs over, and no string; or an Absent record, no row, empty
// columns and one string.
func checkSync(r *model.SyncRecord, s Stored) error {
	h := &r.Head
	if h.Absent != model.ReasonInvalid {
		if h.Sends+h.Events+h.Roots+h.Held+h.Entries+h.Items+h.Queues+h.Points != 0 ||
			len(r.QueueFn)+len(r.QueueOp)+len(r.QueuePoints)+len(r.PointFn)+len(r.PointOp)+len(r.PointExit) != 0 ||
			len(r.SendFn)+len(r.SendOp)+len(r.Closed)+len(r.Why)+
				len(r.EvFn)+len(r.EvRow)+len(r.EvRoots)+len(r.EvWhy)+len(r.RootFn)+len(r.RootOp)+len(r.RootUnit)+len(r.RootExt)+len(r.RootPath)+len(r.RootKey)+len(r.RootSub)+
				len(r.RootGrain)+len(r.HeldFn)+len(r.HeldOp)+
				len(r.HeldItems)+len(r.EntryFn)+len(r.EntryItems)+len(r.ItemRoot)+len(r.ItemAnchor)+len(r.ItemPos)+len(r.ItemKey)+
				len(r.ItemSame)+len(r.ItemShared)+len(r.ItemTakenFn)+len(r.ItemTakenOp) != 0 || s("Strings") && r.Strings.Len() != 1 {
			return corrupt("absent sync record with facts")
		}
		return nil
	}
	n := int(h.Sends)
	if s.rows("SendFn", len(r.SendFn), n) || s.rows("SendOp", len(r.SendOp), n) || s.rows("Closed", len(r.Closed), n) || s.rows("Why", len(r.Why), n) {
		return corrupt("sync record send columns differ")
	}
	if s.all("Closed", "Why") {
		for i, c := range r.Closed {
			if c > 1 || c == 1 && r.Why[i] != model.ReasonInvalid {
				return corrupt("sync record send row %d is closed and not known", i)
			}
		}
	}
	if e := int(h.Events); s.rows("EvFn", len(r.EvFn), e) || s.rows("EvRow", len(r.EvRow), e) || s.rows("EvRoots", len(r.EvRoots), e) ||
		s.rows("EvWhy", len(r.EvWhy), e) {
		return corrupt("sync record event columns differ")
	}
	if n := int(h.Roots); s.rows("RootFn", len(r.RootFn), n) || s.rows("RootOp", len(r.RootOp), n) || s.rows("RootUnit", len(r.RootUnit), n) ||
		s.rows("RootExt", len(r.RootExt), n) || s.rows("RootPath", len(r.RootPath), n) || s.rows("RootKey", len(r.RootKey), n) ||
		s.rows("RootSub", len(r.RootSub), n) || s.rows("RootGrain", len(r.RootGrain), n) {
		return corrupt("sync record root columns differ")
	}
	if s.all("RootPath", "RootFn", "Strings") {
		for i, p := range r.RootPath {
			if r.RootFn[i] == model.NoIndex && int(p) >= r.Strings.Len() {
				return corrupt("sync record root %d names string %d of %d", i, p, r.Strings.Len())
			}
		}
	}
	if n := int(h.Held); s.rows("HeldFn", len(r.HeldFn), n) || s.rows("HeldOp", len(r.HeldOp), n) || s.rows("HeldItems", len(r.HeldItems), n) {
		return corrupt("sync record held columns differ")
	}
	if n := int(h.Entries); s.rows("EntryFn", len(r.EntryFn), n) || s.rows("EntryItems", len(r.EntryItems), n) {
		return corrupt("sync record entry columns differ")
	}
	n = int(h.Items)
	if s.rows("ItemRoot", len(r.ItemRoot), n) || s.rows("ItemAnchor", len(r.ItemAnchor), n) || s.rows("ItemPos", len(r.ItemPos), n) ||
		s.rows("ItemKey", len(r.ItemKey), n) || s.rows("ItemSame", len(r.ItemSame), n) || s.rows("ItemShared", len(r.ItemShared), n) ||
		s.rows("ItemTakenFn", len(r.ItemTakenFn), n) || s.rows("ItemTakenOp", len(r.ItemTakenOp), n) {
		return corrupt("sync record item columns differ")
	}
	for i, ir := range r.ItemRoot {
		if ir != model.NoIndex && ir >= h.Roots {
			return corrupt("sync record item %d names root %d of %d", i, ir, h.Roots)
		}
	}
	for _, sp := range r.EvRoots {
		if uint64(sp.Off)+uint64(sp.N) > uint64(h.Roots) {
			return corrupt("sync record event roots %d+%d past %d roots", sp.Off, sp.N, h.Roots)
		}
	}
	for _, sps := range [][]model.Span{r.HeldItems, r.EntryItems} {
		for _, sp := range sps {
			if uint64(sp.Off)+uint64(sp.N) > uint64(n) {
				return corrupt("sync record items %d+%d past %d items", sp.Off, sp.N, n)
			}
		}
	}
	if n := int(h.Queues); s.rows("QueueFn", len(r.QueueFn), n) || s.rows("QueueOp", len(r.QueueOp), n) || s.rows("QueuePoints", len(r.QueuePoints), n) {
		return corrupt("sync record queue columns differ")
	}
	p := int(h.Points)
	if s.rows("PointFn", len(r.PointFn), p) || s.rows("PointOp", len(r.PointOp), p) || s.rows("PointExit", len(r.PointExit), p) {
		return corrupt("sync record point columns differ")
	}
	if s.all("PointOp", "PointExit") {
		for i := range p {
			if (r.PointOp[i] == model.NoOp) == (r.PointExit[i] == model.NoBlock) {
				return corrupt("sync record point %d is not one op or one exit", i)
			}
		}
	}
	for _, sp := range r.QueuePoints {
		if uint64(sp.Off)+uint64(sp.N) > uint64(p) {
			return corrupt("sync record queue points %d+%d past %d points", sp.Off, sp.N, p)
		}
	}
	return nil
}

// AbsentSync is the record of a sync run that failed alone, with why and what failed.
func AbsentSync(why model.Reason, detail string) *model.SyncRecord {
	r := &model.SyncRecord{Head: model.SyncHead{Absent: why}}
	model.NewInterner(&r.Strings).Intern(detail)
	return r
}

// Sync reads the generation's stored sync run, computed by sync code code; ok is false when the generation
// has none (the run is made at publication, after the reach run). An Absent record (Head.Absent) is returned as
// stored: the run failed.
func (g *Generation) Sync(ctx context.Context, code [32]byte) (r *model.SyncRecord, ok bool, err error) {
	return readRecord[model.SyncRecord](ctx, g, GenSyncName(code), KindGenSync, SecGenSync, "sync")
}

// PutSync stores r as the generation's sync run computed by sync code code; it returns the record's bytes.
func (g *Generation) PutSync(ctx context.Context, code [32]byte, r *model.SyncRecord) (int, error) {
	if err := checkSync(r, everyField); err != nil {
		return 0, err
	}
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return 0, err
	}
	b := NewBuilder(KindGenSync, NewStamps(0))
	if err := b.Add(SecGenSync, 0, 0, r); err != nil {
		return 0, err
	}
	data, err := b.Bytes()
	if err != nil {
		return 0, err
	}
	return len(data), g.src.PutRecord(ctx, g.Pointer.Project, ma, GenSyncName(code), data)
}
