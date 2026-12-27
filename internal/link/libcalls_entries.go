package link

import (
	"bytes"
	"context"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// entryType is a declared type: its unit and its declaration there.
type entryType struct {
	unit uint32
	key  model.KeyHash
}

// addEntries adds the entry rows (model.LibraryEntries): of each summary, in the record's order, the types that give code
// outside its function, and of gaps the types whose functions are not all known. By type; of one, the gaps last.
func addEntries(ctx context.Context, g *store.Generation, rec *model.LibraryCallRecord, sums []*lang.LibrarySummary, gaps []lang.LibraryEntry) error {
	type row struct {
		of      entryType
		summary uint32
		effect  model.StateEffect
		reason  model.Reason
	}
	files := map[string]map[string]entryType{}
	var rows []row
	add := func(e lang.LibraryEntry, summary uint32, effect model.StateEffect) error {
		if files[e.File] == nil {
			ts, err := declaredTypes(ctx, g, e.File)
			if err != nil {
				return err
			}
			files[e.File] = ts
		}
		of, ok := files[e.File][e.Type]
		if !ok {
			return fmt.Errorf("library-call record: %s declares no type %s", e.File, e.Type)
		}
		rows = append(rows, row{of, summary, effect, e.Reason})
		return nil
	}
	for i, s := range sums {
		for _, e := range s.Entries {
			if err := add(e, uint32(i), s.State); err != nil {
				return err
			}
		}
	}
	for _, e := range gaps {
		if err := add(e, model.NoIndex, model.StateEffectInvalid); err != nil {
			return err
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.of.unit != b.of.unit {
			return a.of.unit < b.of.unit
		}
		if c := bytes.Compare(a.of.key[:], b.of.key[:]); c != 0 {
			return c < 0
		}
		return a.summary < b.summary || a.summary == b.summary && a.reason < b.reason
	})
	t := &rec.Entries
	for _, r := range rows {
		t.Unit, t.Type = append(t.Unit, r.of.unit), append(t.Type, r.of.key)
		t.Summary, t.Effect, t.Reason = append(t.Summary, r.summary), append(t.Effect, r.effect), append(t.Reason, r.reason)
	}
	return nil
}

// declaredTypes are the types a file of the repository declares, by name.
func declaredTypes(ctx context.Context, g *store.Generation, path string) (map[string]entryType, error) {
	fs, err := g.Files(ctx, path)
	if err != nil {
		return nil, err
	}
	out := map[string]entryType{}
	for _, at := range fs {
		f, err := g.Fragment(ctx, at)
		if err != nil {
			return nil, err
		}
		d := &f.Decls
		for x, k := range d.Kind {
			if k == model.DeclTypeDecl && d.Parent[x] == model.NoDecl && d.Name[x] != model.NoStr {
				out[f.Strings.At(d.Name[x])] = entryType{at.Unit, d.Key[x]}
			}
		}
	}
	return out, nil
}
