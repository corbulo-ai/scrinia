package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// GenReachName is the record name of the generation's reach run (model.ReachRecord, section SecGenReach of a
// KindGenReach blob), stored under its manifest address after the call layer it is numbered by: named by the
// version of the code that computes it (code, the reader's: memgraph.ReachCode) and of the call-layer code.
func GenReachName(code [32]byte) string {
	return codeName("reach", run.KeyOf([]byte("reach"), code[:], callLayerCode[:]))
}

// checkReach reports a record whose columns disagree: a record of the run's facts, one entry per node in each
// column and no detail; or an Absent record, no node, empty columns and one detail.
func checkReach(r *model.ReachRecord, s Stored) error {
	n := int(r.Head.Nodes)
	if r.Head.Absent != model.ReasonInvalid {
		if n != 0 || len(r.Reached)+len(r.Complete)+len(r.Escapes)+len(r.Why)+len(r.Indirect)+r.Creations.Len()+len(r.CreationClosed)+
			len(r.CreationCalls)+len(r.CallSites)+r.Sites.Len()+len(r.Dispatch)+len(r.DispatchWhy)+len(r.SiteClosed) != 0 || s("Detail") && r.Detail.Len() != 1 {
			return corrupt("absent reach record with facts")
		}
		return nil
	}
	if s.rows("Reached", len(r.Reached), n) || s.rows("Complete", len(r.Complete), n) || s.rows("Escapes", len(r.Escapes), n) ||
		s.rows("Why", len(r.Why), n) || s.rows("Indirect", len(r.Indirect), n) ||
		s.all("Creations", "CreationClosed") && len(r.CreationClosed) != r.Creations.Len() ||
		s.all("Creations", "CreationCalls") && len(r.CreationCalls) != r.Creations.Len() || r.Detail.Len() != 0 ||
		s.all("Dispatch", "DispatchWhy") && len(r.Dispatch) != len(r.DispatchWhy) {
		return corrupt("reach record columns differ")
	}
	if s.all("Dispatch", "DispatchWhy") {
		for i, d := range r.Dispatch {
			if !d.Valid() && d != model.CandidateInvalid || (d == model.CandidateUndecided) != (r.DispatchWhy[i] != model.ReasonInvalid) {
				return corrupt("reach record dispatch row %d: %v with reason %v", i, d, r.DispatchWhy[i])
			}
		}
	}
	// SiteClosed is empty in a record written before it was stored (every site open), else one per site
	if s.all("SiteClosed", "Sites") && len(r.SiteClosed) != 0 && len(r.SiteClosed) != r.Sites.Len() {
		return corrupt("reach record site closure differs from its sites")
	}
	for _, c := range r.SiteClosed {
		if c > 1 {
			return corrupt("reach record site closure %d is no 0 or 1", c)
		}
	}
	if s.all("CreationCalls", "CallSites", "Sites") {
		for _, sp := range r.CreationCalls {
			if uint64(sp.Off)+uint64(sp.N) > uint64(len(r.CallSites)) {
				return corrupt("reach record calls past their sites")
			}
			for i := sp.Off; i < sp.Off+sp.N; i++ {
				if int(r.CallSites[i]) >= r.Sites.Len() || i > sp.Off && r.CallSites[i] <= r.CallSites[i-1] {
					return corrupt("reach record calls are not ascending rows of its sites")
				}
			}
		}
	}
	return nil
}

// AbsentReach is the record of a reach run that failed alone, with why and what failed.
func AbsentReach(why model.Reason, detail string) *model.ReachRecord {
	r := &model.ReachRecord{Head: model.ReachHead{Absent: why}}
	model.NewInterner(&r.Detail).Intern(detail)
	return r
}

// Reach reads the generation's stored reach run, computed by reach code code; ok is false when the generation has
// none (the run is made at publication, after the call layer it reads). An Absent record (Head.Absent) is returned
// as stored: the run failed.
func (g *Generation) Reach(ctx context.Context, code [32]byte) (r *model.ReachRecord, ok bool, err error) {
	return readRecord[model.ReachRecord](ctx, g, GenReachName(code), KindGenReach, SecGenReach, "reach")
}

// PutReach stores r as the generation's reach run computed by reach code code; it returns the record's bytes.
func (g *Generation) PutReach(ctx context.Context, code [32]byte, r *model.ReachRecord) (int, error) {
	if err := checkReach(r, everyField); err != nil {
		return 0, err
	}
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return 0, err
	}
	b := NewBuilder(KindGenReach, NewStamps(0))
	if err := b.Add(SecGenReach, 0, 0, r); err != nil {
		return 0, err
	}
	data, err := b.Bytes()
	if err != nil {
		return 0, err
	}
	return len(data), g.src.PutRecord(ctx, g.Pointer.Project, ma, GenReachName(code), data)
}
