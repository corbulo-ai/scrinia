package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// GenNetworkName is the record name of the generation's network run (model.NetworkRecord, section SecGenNetwork of
// a KindGenNetwork blob), stored under its manifest address after the call layer it is numbered by: named by the
// version of the code that computes it (code, the reader's: memgraph.NetworkCode) and of the call-layer code, as the
// wiring record is (GenWiringName).
func GenNetworkName(code [32]byte) string {
	return codeName("network", run.KeyOf([]byte("network"), code[:], callLayerCode[:]))
}

// checkNetwork reports a record whose columns disagree: per match row one entry in each match column, per unmapped
// row one in each unmapped column; or an Absent record, no row, empty columns and one string.
func checkNetwork(r *model.NetworkRecord, s Stored) error {
	n := int(r.Head.Rows)
	if r.Head.Absent != model.ReasonInvalid {
		if n != 0 || len(r.CallFn)+len(r.CallOp)+len(r.SentFn)+len(r.SentOp)+len(r.RouteFn)+len(r.RouteRow)+len(r.Handler)+len(r.Match)+
			len(r.Host)+len(r.Method)+len(r.UnmappedFn)+len(r.UnmappedOp)+len(r.UnmappedSentFn)+len(r.UnmappedSentOp)+
			len(r.UnmappedReason) != 0 || s("Strings") && r.Strings.Len() != 1 {
			return corrupt("absent network record with facts")
		}
		return nil
	}
	for _, c := range []struct {
		field string
		rows  int
	}{{"CallFn", len(r.CallFn)}, {"CallOp", len(r.CallOp)}, {"SentFn", len(r.SentFn)}, {"SentOp", len(r.SentOp)},
		{"RouteFn", len(r.RouteFn)}, {"RouteRow", len(r.RouteRow)}, {"Handler", len(r.Handler)}, {"Match", len(r.Match)},
		{"Host", len(r.Host)}, {"Method", len(r.Method)}} {
		if s.rows(c.field, c.rows, n) {
			return corrupt("network record match columns differ")
		}
	}
	u := len(r.UnmappedFn)
	if !s("UnmappedFn") {
		return nil // the unmapped rows' count is their first column's
	}
	if s.rows("UnmappedOp", len(r.UnmappedOp), u) || s.rows("UnmappedSentFn", len(r.UnmappedSentFn), u) ||
		s.rows("UnmappedSentOp", len(r.UnmappedSentOp), u) || s.rows("UnmappedReason", len(r.UnmappedReason), u) {
		return corrupt("network record unmapped columns differ")
	}
	return nil
}

// AbsentNetwork is the record of a network run that failed alone, with why and what failed.
func AbsentNetwork(why model.Reason, detail string) *model.NetworkRecord {
	r := &model.NetworkRecord{Head: model.NetworkHead{Absent: why}}
	model.NewInterner(&r.Strings).Intern(detail)
	return r
}

// Network reads the generation's stored network run, computed by network code code; ok is false when the
// generation has none (the run is made at publication, after the wiring run). An Absent record (Head.Absent) is
// returned as stored: the run failed.
func (g *Generation) Network(ctx context.Context, code [32]byte) (r *model.NetworkRecord, ok bool, err error) {
	return readRecord[model.NetworkRecord](ctx, g, GenNetworkName(code), KindGenNetwork, SecGenNetwork, "network")
}

// NetworkStored is Network, with what the record's blob stores of it: by the layout that wrote that blob, whatever
// layout wrote the rest of the generation.
func (g *Generation) NetworkStored(ctx context.Context, code [32]byte) (r *model.NetworkRecord, st Stored, ok bool, err error) {
	return readRecordStored[model.NetworkRecord](ctx, g, GenNetworkName(code), KindGenNetwork, SecGenNetwork, "network")
}

// PutNetwork stores r as the generation's network run computed by network code code; it returns the record's bytes.
func (g *Generation) PutNetwork(ctx context.Context, code [32]byte, r *model.NetworkRecord) (int, error) {
	if err := checkNetwork(r, everyField); err != nil {
		return 0, err
	}
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return 0, err
	}
	b := NewBuilder(KindGenNetwork, NewStamps(0))
	if err := b.Add(SecGenNetwork, 0, 0, r); err != nil {
		return 0, err
	}
	data, err := b.Bytes()
	if err != nil {
		return 0, err
	}
	return len(data), g.src.PutRecord(ctx, g.Pointer.Project, ma, GenNetworkName(code), data)
}
