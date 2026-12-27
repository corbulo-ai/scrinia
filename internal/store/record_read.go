package store

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Stored reports whether the generation stores a field of a record (its dotted path below the record type:
// "ReadAny", "ChanElems.Bytes"). A record a generation holds is read as stored (a reader returns whatever
// the generation has, columns by name, and what it does not store is empty): a generation an earlier model wrote,
// without a field added since, reads with that field empty. A record's check therefore tests only the fields
// stored; a field the generation does not store is no disagreement.
type Stored func(field string) bool

// everyField is Stored of a record this code writes: every field.
func everyField(string) bool { return true }

// storedOf is Stored of a record of r's type in blob b: by the names of the layout that wrote b.
func (b *Blob) storedOf(r any) (Stored, error) {
	if b.names == nil {
		return everyField, nil
	}
	t := reflect.Indirect(reflect.ValueOf(r)).Type()
	bd, err := b.names.bind(t)
	if err != nil || bd == nil {
		return everyField, err
	}
	fields := make([]string, len(bd.lacks))
	for i, l := range bd.lacks {
		fields[i] = strings.TrimPrefix(l, t.Name()+".")
	}
	return StoredWithout(r, fields...), nil
}

// storedExcept is Stored of a record of type name whose leaves lacked ("Type.Field", "Type.Field.Sub",
// "Type.Field/Path") are not stored: a field is stored when no lacked leaf is it or lies below it.
func storedExcept(name string, lacked []string) Stored {
	if len(lacked) == 0 {
		return everyField
	}
	return func(field string) bool {
		f := name + "." + field
		for _, l := range lacked {
			if l == f || strings.HasPrefix(l, f+".") || strings.HasPrefix(l, f+"/") {
				return false
			}
		}
		return true
	}
}

// rows reports whether a stored column holds a row count other than want: a column the generation does not store
// holds none and disagrees with nothing.
func (s Stored) rows(field string, got, want int) bool { return s(field) && got != want }

// col is a column's field and its row count.
type col struct {
	field string
	rows  int
}

// differ reports whether a stored one of cols holds a row count other than want.
func (s Stored) differ(want int, cols ...col) bool {
	for _, c := range cols {
		if s.rows(c.field, c.rows, want) {
			return true
		}
	}
	return false
}

// table reports whether the stored columns of a table disagree on its row count, the count of its first column
// (lead): a table whose lead the generation does not store has no count to disagree with.
func (s Stored) table(lead col, cols ...col) bool {
	return s(lead.field) && s.differ(lead.rows, cols...)
}

// all reports whether every one of fields is stored: a check that reads several columns together (one indexes
// another) runs only on a generation that stores them all.
func (s Stored) all(fields ...string) bool {
	for _, f := range fields {
		if !s(f) {
			return false
		}
	}
	return true
}

// readRecord reads the generation's record name (section sec of a kind blob) into a T, checked by its Check against
// the fields the generation stores; ok is false when the generation has no record of the kind. A record that
// fails its check is corrupt, never read as missing.
func readRecord[T any](ctx context.Context, g *Generation, name string, kind Kind, sec SectionKind, what string) (r *T, ok bool, err error) {
	r, _, ok, err = readRecordStored[T](ctx, g, name, kind, sec, what)
	return r, ok, err
}

// readRecordStored is readRecord, with what the record's blob stores of it (by the layout that wrote the blob).
func readRecordStored[T any](ctx context.Context, g *Generation, name string, kind Kind, sec SectionKind, what string) (r *T, st Stored, ok bool, err error) {
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return nil, nil, false, err
	}
	data, _, ok, err := g.record(ctx, ma, name)
	if err != nil || !ok {
		return nil, nil, false, err
	}
	b, err := g.parse(data)
	if err != nil {
		return nil, nil, false, err
	}
	i, found := b.First(sec)
	if !found || b.Kind != kind {
		return nil, nil, false, corrupt("record %s is not a %s record", name, what)
	}
	r = new(T)
	if err := b.View(i, sec, r); err != nil {
		return nil, nil, false, err
	}
	st, err = b.storedOf(r)
	if err != nil {
		return nil, nil, false, err
	}
	if err := Check(r, st); err != nil {
		return nil, nil, false, fmt.Errorf("record %s: %w", name, err)
	}
	return r, st, true, nil
}

// Check is the check a reader applies to record r (a pointer to a generation record type) on a generation that
// stores the fields s reports. Every record type a generation stores has one: a record lacking a field it does not
// read reads as stored (TestRecords_readWhateverIsStored).
func Check(r any, s Stored) error {
	switch r := r.(type) {
	case *model.BelowRecord:
		return checkBelow(r, s)
	case *model.ReachRecord:
		return checkReach(r, s)
	case *model.CallLayer:
		return checkCallLayer(r, s)
	case *model.SyncRecord:
		return checkSync(r, s)
	case *model.WiringRecord:
		return checkWiring(r, s)
	case *model.NetworkRecord:
		return checkNetwork(r, s)
	case *model.PersistRecord:
		return checkPersist(r, s)
	case *model.ValueFlowRecord:
		return checkValueFlow(r, s)
	case *model.SimilarityRecord:
		return checkSimilarity(r, s)
	case *model.CloserRecord:
		return checkCloser(r, s)
	case *model.LibraryCallRecord:
		return checkLibraryCalls(r, s)
	case *model.AdvisoryRecord:
		return checkAdvisories(r, s)
	case *model.StartRecord:
		return checkStarts(r, s)
	default:
		return fmt.Errorf("store: no record check for %T", r)
	}
}

// StoredWithout is Stored of a generation whose records of r's type lack fields (dotted paths below the type, as the
// generation's names state them).
func StoredWithout(r any, fields ...string) Stored {
	name := reflect.Indirect(reflect.ValueOf(r)).Type().Name()
	lacked := make([]string, len(fields))
	for i, f := range fields {
		lacked[i] = name + "." + f
	}
	return storedExcept(name, lacked)
}
