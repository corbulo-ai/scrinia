package golang

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/store"
)

// fragmentBlob is a translate sub-unit's output (a store.KindFragment blob): the sections add writes, then the
// sub-unit's counters.
func (t *unitTrans) fragmentBlob(st *stats, add func(*store.Builder) error) ([]byte, error) {
	b := store.NewBuilder(store.KindFragment, t.p.lang.stamps())
	if err := add(b); err != nil {
		return nil, err
	}
	if err := b.Add(secStats, 0, 0, encodeStats(st)); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// fragmentStats reads the counters of a sub-unit's output.
func fragmentStats(out []byte) (*stats, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(secStats)
	if !ok {
		return nil, fmt.Errorf("%w: a fragment without counters", store.ErrCorrupt)
	}
	var r statsRecord
	if err := b.View(i, secStats, &r); err != nil {
		return nil, err
	}
	return decodeStats(&r)
}

// viewTypes reads a resolve unit's output: its record (export data shares the output's bytes).
func viewTypes(out []byte) (*resolveRecord, *store.Blob, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve record: %w", err)
	}
	i, ok := b.First(secTypes)
	if !ok {
		return nil, nil, fmt.Errorf("resolve record: %w: no record section", store.ErrCorrupt)
	}
	var t typesRecord
	if err := b.View(i, secTypes, &t); err != nil {
		return nil, nil, fmt.Errorf("resolve record: %w", err)
	}
	r, err := decodeTypes(&t)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve record: %w", err)
	}
	if j, ok := b.First(secStats); ok {
		var sr statsRecord
		if err := b.View(j, secStats, &sr); err != nil {
			return nil, nil, fmt.Errorf("resolve counters: %w", err)
		}
		if r.Translate, err = decodeStats(&sr); err != nil {
			return nil, nil, fmt.Errorf("resolve counters: %w", err)
		}
	}
	return r, b, nil
}

func decodeRecord(out []byte) (*resolveRecord, error) {
	r, _, err := viewTypes(out)
	return r, err
}
