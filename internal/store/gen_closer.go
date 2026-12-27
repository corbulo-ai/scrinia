package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// GenCloserName is the record name of the closer run of a generation published before the sync run (GenSyncName,
// which folds it in): read only, so such a generation keeps its closer answers. It names the generation's closer run (model.CloserRecord, section SecGenCloser of a
// KindGenCloser blob), stored under its manifest address after the call layer it is numbered by: named by the
// version of the code that computes it (code, the reader's: memgraph.CloserCode) and of the call-layer code, as the
// network record is (GenNetworkName).
func GenCloserName(code [32]byte) string {
	return codeName("closer", run.KeyOf([]byte("closer"), code[:], callLayerCode[:]))
}

// checkCloser reports a record whose columns disagree: per send row one entry in each column, and no string; or an
// Absent record, no row, empty columns and one string.
func checkCloser(r *model.CloserRecord, s Stored) error {
	n := int(r.Head.Sends)
	if r.Head.Absent != model.ReasonInvalid {
		if n != 0 || len(r.SendFn)+len(r.SendOp)+len(r.Closed)+len(r.Why) != 0 || s("Strings") && r.Strings.Len() != 1 {
			return corrupt("absent closer record with facts")
		}
		return nil
	}
	if s.rows("SendFn", len(r.SendFn), n) || s.rows("SendOp", len(r.SendOp), n) || s.rows("Closed", len(r.Closed), n) ||
		s.rows("Why", len(r.Why), n) || r.Strings.Len() != 0 {
		return corrupt("closer record columns differ")
	}
	if s.all("Closed", "Why") {
		for i, c := range r.Closed {
			if c > 1 || c == 1 && r.Why[i] != model.ReasonInvalid {
				return corrupt("closer record row %d is closed and not known", i)
			}
		}
	}
	return nil
}

// Closer reads the generation's stored closer run, computed by closer code code; ok is false when the generation
// has none (the run is made at publication, after the reach run). An Absent record (Head.Absent) is returned as
// stored: the run failed.
func (g *Generation) Closer(ctx context.Context, code [32]byte) (r *model.CloserRecord, ok bool, err error) {
	return readRecord[model.CloserRecord](ctx, g, GenCloserName(code), KindGenCloser, SecGenCloser, "closer")
}
