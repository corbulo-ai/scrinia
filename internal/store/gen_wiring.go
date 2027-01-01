package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// GenWiringName is the record name of the generation's wiring run (model.WiringRecord, section SecGenWiring of a
// KindGenWiring blob), stored under its manifest address after the call layer it is numbered by: named by the
// version of the code that computes it (code, the reader's: memgraph.WiringCode) and of the call-layer code, as the
// reach record is (GenReachName).
func GenWiringName(code [32]byte) string {
	return codeName("wiring", run.KeyOf([]byte("wiring"), code[:], callLayerCode[:]))
}

// checkWiring reports a record whose columns disagree: per item one entry in each per-item column, spans inside
// their row columns, maker references inside the items and defaults; or an Absent record, no item, empty columns
// and one string.
func checkWiring(r *model.WiringRecord, s Stored) error {
	n := int(r.Head.Items)
	if r.Head.Absent != model.ReasonInvalid {
		if n != 0 || len(r.Fn)+len(r.Row)+len(r.Defaults)+len(r.On)+len(r.OnCompl)+len(r.OnReason)+len(r.OnKind)+len(r.Mounts)+
			len(r.Served)+len(r.Nowhere)+len(r.NowhereReason)+len(r.NowhereKind)+len(r.Handlers)+len(r.HandlerCompl)+
			len(r.HandlerReason)+len(r.HandlerKind)+len(r.Roots)+len(r.RootCompl)+len(r.RootReason)+len(r.RootKind)+
			len(r.Cycle)+len(r.OnTo)+len(r.MountBy)+len(r.HandlerTo)+len(r.RootTo)+len(r.Wrap)+len(r.WrapTo)+len(r.WrapSlot)+
			len(r.WrapCompl)+len(r.WrapReason)+len(r.WrapAux)+len(r.ChainCompl)+len(r.Chain)+len(r.ChainKeys)+len(r.Full)+
			len(r.FullText)+len(r.FullRoot)+len(r.FullOpenKind)+len(r.FullOpenReason)+len(r.FullOpenDetail)+len(r.Front)+
			len(r.FrontFn)+len(r.FrontName)+len(r.FrontAt)+len(r.FrontRefuse)+len(r.FrontHow) != 0 || s("Strings") && r.Strings.Len() != 1 {
			return corrupt("absent wiring record with facts")
		}
		return nil
	}
	for _, c := range []struct {
		field string
		rows  int
	}{{"Fn", len(r.Fn)}, {"Row", len(r.Row)}, {"On", len(r.On)}, {"OnCompl", len(r.OnCompl)}, {"OnReason", len(r.OnReason)},
		{"OnKind", len(r.OnKind)}, {"Mounts", len(r.Mounts)}, {"Served", len(r.Served)}, {"Nowhere", len(r.Nowhere)},
		{"NowhereReason", len(r.NowhereReason)}, {"NowhereKind", len(r.NowhereKind)}, {"Handlers", len(r.Handlers)},
		{"HandlerCompl", len(r.HandlerCompl)}, {"HandlerReason", len(r.HandlerReason)}, {"HandlerKind", len(r.HandlerKind)},
		{"Roots", len(r.Roots)}, {"RootCompl", len(r.RootCompl)}, {"RootReason", len(r.RootReason)}, {"RootKind", len(r.RootKind)},
		{"Cycle", len(r.Cycle)}, {"Wrap", len(r.Wrap)}, {"ChainCompl", len(r.ChainCompl)}, {"Chain", len(r.Chain)},
		{"Full", len(r.Full)}, {"FullRoot", len(r.FullRoot)}, {"FullOpenKind", len(r.FullOpenKind)},
		{"FullOpenReason", len(r.FullOpenReason)}, {"FullOpenDetail", len(r.FullOpenDetail)}, {"Front", len(r.Front)}} {
		if s.rows(c.field, c.rows, n) {
			return corrupt("wiring record columns differ")
		}
	}
	if s.table(col{"WrapTo", len(r.WrapTo)}, col{"WrapSlot", len(r.WrapSlot)}, col{"WrapCompl", len(r.WrapCompl)},
		col{"WrapReason", len(r.WrapReason)}, col{"WrapAux", len(r.WrapAux)}) {
		return corrupt("wiring record wrap columns differ")
	}
	if s.table(col{"FrontFn", len(r.FrontFn)}, col{"FrontName", len(r.FrontName)}, col{"FrontAt", len(r.FrontAt)},
		col{"FrontRefuse", len(r.FrontRefuse)}, col{"FrontHow", len(r.FrontHow)}) {
		return corrupt("wiring record front columns differ")
	}
	makers := uint64(n + len(r.Defaults))
	inside := func(spans, rows string, sp []model.Span, n int) bool {
		if !s.all(spans, rows) {
			return true
		}
		for _, s := range sp {
			if uint64(s.Off)+uint64(s.N) > uint64(n) {
				return false
			}
		}
		return true
	}
	below := func(field string, xs []uint32, lim uint64, of ...string) bool {
		if !s.all(append(of, field)...) {
			return true
		}
		for _, x := range xs {
			if uint64(x) >= lim {
				return false
			}
		}
		return true
	}
	kinds := func(field string, ks []model.StrIx) bool {
		if !s.all(field, "Strings") {
			return true
		}
		for _, k := range ks {
			if k != model.NoStr && int(k) >= r.Strings.Len() {
				return false
			}
		}
		return true
	}
	if !inside("On", "OnTo", r.On, len(r.OnTo)) || !inside("Mounts", "MountBy", r.Mounts, len(r.MountBy)) ||
		!inside("Handlers", "HandlerTo", r.Handlers, len(r.HandlerTo)) || !inside("Roots", "RootTo", r.Roots, len(r.RootTo)) ||
		!below("OnTo", r.OnTo, makers, "Defaults") || !below("RootTo", r.RootTo, makers, "Defaults") ||
		!below("MountBy", r.MountBy, uint64(n)) || !kinds("OnKind", r.OnKind) || !kinds("NowhereKind", r.NowhereKind) ||
		!kinds("HandlerKind", r.HandlerKind) || !kinds("RootKind", r.RootKind) ||
		!inside("Wrap", "WrapTo", r.Wrap, len(r.WrapTo)) || !below("WrapTo", r.WrapTo, uint64(n)) ||
		!inside("Chain", "ChainKeys", r.Chain, len(r.ChainKeys)) || !kinds("ChainKeys", r.ChainKeys) ||
		!inside("Full", "FullText", r.Full, len(r.FullText)) || !kinds("FullText", r.FullText) ||
		!inside("Front", "FrontFn", r.Front, len(r.FrontFn)) || !kinds("FrontName", r.FrontName) || !kinds("FrontAt", r.FrontAt) ||
		!kinds("FrontHow", r.FrontHow) || !kinds("FullOpenKind", r.FullOpenKind) || !kinds("FullOpenDetail", r.FullOpenDetail) {
		return corrupt("wiring record rows outside their columns")
	}
	return nil
}

// AbsentWiring is the record of a wiring run that failed alone, with why and what failed.
func AbsentWiring(why model.Reason, detail string) *model.WiringRecord {
	r := &model.WiringRecord{Head: model.WiringHead{Absent: why}}
	model.NewInterner(&r.Strings).Intern(detail)
	return r
}

// Wiring reads the generation's stored wiring run, computed by wiring code code; ok is false when the generation
// has none (the run is made at publication, after the reach run). An Absent record (Head.Absent) is returned as
// stored: the run failed.
func (g *Generation) Wiring(ctx context.Context, code [32]byte) (r *model.WiringRecord, ok bool, err error) {
	return readRecord[model.WiringRecord](ctx, g, GenWiringName(code), KindGenWiring, SecGenWiring, "wiring")
}

// PutWiring stores r as the generation's wiring run computed by wiring code code; it returns the record's bytes.
func (g *Generation) PutWiring(ctx context.Context, code [32]byte, r *model.WiringRecord) (int, error) {
	if err := checkWiring(r, everyField); err != nil {
		return 0, err
	}
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return 0, err
	}
	b := NewBuilder(KindGenWiring, NewStamps(0))
	if err := b.Add(SecGenWiring, 0, 0, r); err != nil {
		return 0, err
	}
	data, err := b.Bytes()
	if err != nil {
		return 0, err
	}
	return len(data), g.src.PutRecord(ctx, g.Pointer.Project, ma, GenWiringName(code), data)
}
