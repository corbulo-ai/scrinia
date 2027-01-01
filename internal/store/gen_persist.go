package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// GenPersistName is the record name of the generation's persisted-data run (model.PersistRecord, section
// SecGenPersist of a KindGenPersist blob), stored under its manifest address after the call layer it is numbered
// by: named by the version of the code that computes it (code, the reader's: memgraph.PersistCode) and of the
// call-layer code, as the sync record is (GenSyncName).
func GenPersistName(code [32]byte) string {
	return codeName("persist", run.KeyOf([]byte("persist"), code[:], callLayerCode[:]))
}

// checkPersist reports a record whose columns disagree: per row of each table one entry in each of its columns,
// every row reference and span within the rows it names; or an Absent record, no row, empty columns and one string.
func checkPersist(r *model.PersistRecord, s Stored) error {
	h := &r.Head
	cols := []int{len(r.StoreKind), len(r.StoreName), len(r.CollStore), len(r.CollName), len(r.CollFlags), len(r.FieldColl),
		len(r.FieldName), len(r.FieldType), len(r.FieldDefault), len(r.FieldFlags), len(r.FieldOrdinal), len(r.ConsColl),
		len(r.ConsKind), len(r.ConsName), len(r.ConsFields), len(r.ConsRefColl), len(r.ConsRefs), len(r.ConsDelete),
		len(r.ConsUpdate), len(r.ConsValues), len(r.ConsFlags), len(r.ConsCondition), len(r.ConsPath), len(r.ConsLine), len(r.ConsField), len(r.ConsValue), len(r.StepColl),
		len(r.StepField), len(r.StepKind), len(r.StepPath), len(r.StepLine), len(r.StepFlags), len(r.AccFn), len(r.AccOp),
		len(r.AccColl), len(r.AccName), len(r.AccMode), len(r.AccLock), len(r.AccFlags), len(r.AccUses), len(r.AccCause),
		len(r.AccTrigger), len(r.AccStmt), len(r.AccText), len(r.AccTxs), len(r.TxFn), len(r.TxOp), len(r.UseField), len(r.UseName), len(r.UseRole), len(r.UsePos), len(r.UseKeyOp), len(r.UseValue),
		len(r.UseOperand), len(r.UseAt), len(r.UseElem), len(r.UseText), len(r.UseFrom), len(r.GapFn), len(r.GapOp), len(r.GapReason), len(r.GapDetail), len(r.OpenPath), len(r.OpenLine), len(r.OpenWhy)}
	if h.Absent != model.ReasonInvalid {
		n := 0
		for _, c := range cols {
			n += c
		}
		if h.Stores+h.Collections+h.Fields+h.Constraints+h.Steps+h.Accesses+h.Uses+h.Gaps+h.Open+h.Txs != 0 || n != 0 || s("Strings") && r.Strings.Len() != 1 {
			return corrupt("absent persist record with facts")
		}
		return nil
	}
	same := func(what string, n uint32, cs ...col) error {
		if s.differ(int(n), cs...) {
			return corrupt("persist record %s columns differ", what)
		}
		return nil
	}
	for _, e := range []error{
		same("store", h.Stores, col{"StoreKind", len(r.StoreKind)}, col{"StoreName", len(r.StoreName)}),
		same("collection", h.Collections, col{"CollStore", len(r.CollStore)}, col{"CollName", len(r.CollName)}, col{"CollFlags", len(r.CollFlags)}),
		same("field", h.Fields, col{"FieldColl", len(r.FieldColl)}, col{"FieldName", len(r.FieldName)}, col{"FieldType", len(r.FieldType)}, col{"FieldDefault", len(r.FieldDefault)}, col{"FieldFlags", len(r.FieldFlags)}, col{"FieldOrdinal", len(r.FieldOrdinal)}),
		same("constraint", h.Constraints, col{"ConsColl", len(r.ConsColl)}, col{"ConsKind", len(r.ConsKind)}, col{"ConsName", len(r.ConsName)}, col{"ConsFields", len(r.ConsFields)}, col{"ConsRefColl", len(r.ConsRefColl)},
			col{"ConsRefs", len(r.ConsRefs)}, col{"ConsDelete", len(r.ConsDelete)}, col{"ConsUpdate", len(r.ConsUpdate)}, col{"ConsValues", len(r.ConsValues)}, col{"ConsFlags", len(r.ConsFlags)},
			col{"ConsCondition", len(r.ConsCondition)}, col{"ConsPath", len(r.ConsPath)}, col{"ConsLine", len(r.ConsLine)}),
		same("step", h.Steps, col{"StepColl", len(r.StepColl)}, col{"StepField", len(r.StepField)}, col{"StepKind", len(r.StepKind)}, col{"StepPath", len(r.StepPath)}, col{"StepLine", len(r.StepLine)}, col{"StepFlags", len(r.StepFlags)}),
		same("access", h.Accesses, col{"AccFn", len(r.AccFn)}, col{"AccOp", len(r.AccOp)}, col{"AccColl", len(r.AccColl)}, col{"AccName", len(r.AccName)}, col{"AccMode", len(r.AccMode)}, col{"AccLock", len(r.AccLock)},
			col{"AccFlags", len(r.AccFlags)}, col{"AccUses", len(r.AccUses)}, col{"AccCause", len(r.AccCause)}, col{"AccTrigger", len(r.AccTrigger)}, col{"AccStmt", len(r.AccStmt)}, col{"AccText", len(r.AccText)}, col{"AccTxs", len(r.AccTxs)}),
		same("transaction", h.Txs, col{"TxFn", len(r.TxFn)}, col{"TxOp", len(r.TxOp)}),
		same("use", h.Uses, col{"UseField", len(r.UseField)}, col{"UseName", len(r.UseName)}, col{"UseRole", len(r.UseRole)}, col{"UsePos", len(r.UsePos)}, col{"UseKeyOp", len(r.UseKeyOp)}, col{"UseValue", len(r.UseValue)},
			col{"UseOperand", len(r.UseOperand)}, col{"UseAt", len(r.UseAt)}, col{"UseElem", len(r.UseElem)}, col{"UseText", len(r.UseText)}, col{"UseFrom", len(r.UseFrom)}),
		same("gap", h.Gaps, col{"GapFn", len(r.GapFn)}, col{"GapOp", len(r.GapOp)}, col{"GapReason", len(r.GapReason)}, col{"GapDetail", len(r.GapDetail)}),
		same("open", h.Open, col{"OpenPath", len(r.OpenPath)}, col{"OpenLine", len(r.OpenLine)}, col{"OpenWhy", len(r.OpenWhy)}),
	} {
		if e != nil {
			return e
		}
	}
	row := func(what string, x, n uint32, none bool) error {
		if x == model.NoIndex && none {
			return nil
		}
		if x >= n {
			return corrupt("persist record %s names row %d of %d", what, x, n)
		}
		return nil
	}
	span := func(what string, sp model.Span, n int) error {
		if uint64(sp.Off)+uint64(sp.N) > uint64(n) {
			return corrupt("persist record %s span %d+%d past %d", what, sp.Off, sp.N, n)
		}
		return nil
	}
	for _, c := range r.CollStore {
		if err := row("collection store", c, h.Stores, false); err != nil {
			return err
		}
	}
	for _, c := range r.FieldColl {
		if err := row("field collection", c, h.Collections, false); err != nil {
			return err
		}
	}
	for _, c := range r.ConsColl {
		if err := row("constraint collection", c, h.Collections, false); err != nil {
			return err
		}
	}
	for _, c := range r.ConsRefColl {
		if err := row("constraint reference", c, h.Collections, true); err != nil {
			return err
		}
	}
	for _, sp := range []struct {
		what, spans, rows string
		of                []model.Span
		n                 int
	}{{"constraint fields", "ConsFields", "ConsField", r.ConsFields, len(r.ConsField)},
		{"constraint refs", "ConsRefs", "ConsField", r.ConsRefs, len(r.ConsField)},
		{"constraint values", "ConsValues", "ConsValue", r.ConsValues, len(r.ConsValue)}} {
		if !s.all(sp.spans, sp.rows) {
			continue
		}
		for _, x := range sp.of {
			if err := span(sp.what, x, sp.n); err != nil {
				return err
			}
		}
	}
	for _, f := range r.ConsField {
		if err := row("constraint field", f, h.Fields, true); err != nil {
			return err
		}
	}
	for _, c := range r.StepColl {
		if err := row("step collection", c, h.Collections, false); err != nil {
			return err
		}
	}
	for _, f := range r.StepField {
		if err := row("step field", f, h.Fields, true); err != nil {
			return err
		}
	}
	for _, c := range r.AccColl {
		if err := row("access collection", c, h.Collections, false); err != nil {
			return err
		}
	}
	for _, c := range r.AccCause {
		if err := row("access cause", c, h.Constraints, true); err != nil {
			return err
		}
	}
	for _, sp := range r.AccUses {
		if err := span("access uses", sp, int(h.Uses)); err != nil {
			return err
		}
	}
	for _, sp := range r.AccTxs {
		if err := span("access transactions", sp, int(h.Txs)); err != nil {
			return err
		}
	}
	for _, f := range r.UseField {
		if err := row("use field", f, h.Fields, true); err != nil {
			return err
		}
	}
	for _, f := range r.UseFrom {
		if err := row("use value field", f, h.Fields, true); err != nil {
			return err
		}
	}
	return nil
}

// AbsentPersist is the record of a persisted-data run that failed alone, with why and what failed.
func AbsentPersist(why model.Reason, detail string) *model.PersistRecord {
	r := &model.PersistRecord{Head: model.PersistHead{Absent: why}}
	model.NewInterner(&r.Strings).Intern(detail)
	return r
}

// Persist reads the generation's stored persisted-data run, computed by persist code code; ok is false when the
// generation has none (a generation published before the run existed, or before publication stores it). An Absent
// record (Head.Absent) is returned as stored: the run failed.
func (g *Generation) Persist(ctx context.Context, code [32]byte) (r *model.PersistRecord, ok bool, err error) {
	return readRecord[model.PersistRecord](ctx, g, GenPersistName(code), KindGenPersist, SecGenPersist, "persist")
}

// PutPersist stores r as the generation's persisted-data run computed by persist code code; it returns the record's
// bytes.
func (g *Generation) PutPersist(ctx context.Context, code [32]byte, r *model.PersistRecord) (int, error) {
	if err := checkPersist(r, everyField); err != nil {
		return 0, err
	}
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return 0, err
	}
	b := NewBuilder(KindGenPersist, NewStamps(0))
	if err := b.Add(SecGenPersist, 0, 0, r); err != nil {
		return 0, err
	}
	data, err := b.Bytes()
	if err != nil {
		return 0, err
	}
	return len(data), g.src.PutRecord(ctx, g.Pointer.Project, ma, GenPersistName(code), data)
}
