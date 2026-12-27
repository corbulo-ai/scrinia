package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// GenAdvisoriesName is the record name of the generation's advisories (model.AdvisoryRecord, section SecGenAdvisories
// of a KindGenAdvisories blob), stored under its manifest address: named by the version of the code that places them
// (code: link.AdvisoryCode).
func GenAdvisoriesName(code [32]byte) string {
	return codeName("advisories", run.KeyOf([]byte("advisories"), code[:]))
}

// checkAdvisories reports a record whose columns disagree, a child row naming no advisory, a target that is neither
// placed nor given a reason, or an Absent record with facts.
func checkAdvisories(r *model.AdvisoryRecord, s Stored) error {
	n := int(r.Head.Advisories)
	t := &r.Targets
	if r.Head.Absent != model.ReasonInvalid {
		if n != 0 || len(r.Module)+len(r.Names.Advisory)+len(t.Advisory) != 0 || s("Strings") && r.Strings.Len() != 1 {
			return corrupt("absent advisory record with facts")
		}
		return nil
	}
	if s.differ(n, col{"Ecosystem", len(r.Ecosystem)}, col{"Module", len(r.Module)}, col{"Version", len(r.Version)},
		col{"Severity", len(r.Severity)}, col{"DatabaseSeverity", len(r.DatabaseSeverity)}) {
		return corrupt("advisory record columns differ")
	}
	if s.table(col{"Names.Advisory", len(r.Names.Advisory)}, col{"Names.Kind", len(r.Names.Kind)}, col{"Names.Name", len(r.Names.Name)}) {
		return corrupt("advisory record name columns differ")
	}
	if s.table(col{"Targets.Advisory", len(t.Advisory)}, col{"Targets.Kind", len(t.Kind)}, col{"Targets.Package", len(t.Package)},
		col{"Targets.Symbol", len(t.Symbol)}, col{"Targets.Unit", len(t.Unit)}, col{"Targets.Callable", len(t.Callable)},
		col{"Targets.Reason", len(t.Reason)}) {
		return corrupt("advisory record target columns differ")
	}
	for _, a := range append(append([]uint32(nil), r.Names.Advisory...), t.Advisory...) {
		if int(a) >= n {
			return corrupt("advisory record names advisory %d of %d", a, n)
		}
	}
	if s.all("Targets.Advisory", "Targets.Unit", "Targets.Reason") {
		for i := range t.Advisory {
			if (t.Unit[i] == model.NoIndex) == (t.Reason[i] == model.ReasonInvalid) {
				return corrupt("advisory target %d is neither placed nor given why it is not", i)
			}
		}
	}
	if s.all("Targets.Advisory", "Targets.Kind", "Targets.Symbol") {
		for i := range t.Advisory {
			if (t.Kind[i] == model.AdvisoryTargetCallable) != (t.Symbol[i] != model.NoStr) {
				return corrupt("advisory target %d: only a callable target names a symbol", i)
			}
		}
	}
	if s.all("Targets.Advisory", "Targets.Callable", "Targets.Kind", "Targets.Unit") {
		for i := range t.Advisory {
			if t.Callable[i] != (model.KeyHash{}) && (t.Kind[i] != model.AdvisoryTargetCallable || t.Unit[i] == model.NoIndex) {
				return corrupt("advisory target %d names a callable it does not place", i)
			}
		}
	}
	return nil
}

// AbsentAdvisories is the record of an advisory run that failed alone, with why and what failed.
func AbsentAdvisories(why model.Reason, detail string) *model.AdvisoryRecord {
	r := &model.AdvisoryRecord{Head: model.AdvisoryHead{Absent: why}}
	model.NewInterner(&r.Strings).Intern(detail)
	return r
}

// Advisories reads the generation's stored advisories placed by code code; ok is false when the generation has none
// (a run given no OSV report).
func (g *Generation) Advisories(ctx context.Context, code [32]byte) (r *model.AdvisoryRecord, ok bool, err error) {
	return readRecord[model.AdvisoryRecord](ctx, g, GenAdvisoriesName(code), KindGenAdvisories, SecGenAdvisories, "advisory")
}

// PutAdvisories stores r as the generation's advisories placed by code code; it returns the bytes.
func (g *Generation) PutAdvisories(ctx context.Context, code [32]byte, r *model.AdvisoryRecord) (int, error) {
	if err := checkAdvisories(r, everyField); err != nil {
		return 0, err
	}
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return 0, err
	}
	b := NewBuilder(KindGenAdvisories, NewStamps(0))
	if err := b.Add(SecGenAdvisories, 0, 0, r); err != nil {
		return 0, err
	}
	data, err := b.Bytes()
	if err != nil {
		return 0, err
	}
	return len(data), g.src.PutRecord(ctx, g.Pointer.Project, ma, GenAdvisoriesName(code), data)
}
