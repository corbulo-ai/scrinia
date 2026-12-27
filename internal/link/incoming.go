package link

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// incomingKey is a target unit's key in the incoming lists: the digest of its identity.
func incomingKey(id unitID) model.KeyHash {
	return digest([]byte("incoming"), []byte(id.path), []byte(id.config), []byte(id.variant), []byte(id.dir))
}

// inBlob is one incoming links blob a link unit wrote: its target, the source part and shard, its address.
type inBlob struct {
	target      unitID
	part, shard uint32
	addr        store.Addr
}

// incomingList is a link unit's incoming list (store.IncomingList): its incoming blobs sorted by target key, part
// and shard; self, the writing unit, is row 0 of its unit table.
func incomingList(self unitID, ins []inBlob) *store.IncomingList {
	sort.Slice(ins, func(i, j int) bool {
		a, b := ins[i], ins[j]
		ka, kb := incomingKey(a.target), incomingKey(b.target)
		if c := bytes.Compare(ka[:], kb[:]); c != 0 {
			return c < 0
		}
		if a.part != b.part {
			return a.part < b.part
		}
		return a.shard < b.shard
	})
	il := &store.IncomingList{}
	in := model.NewInterner(&il.Strings)
	ut := newUnitTable(&il.Units, in)
	src := ut.row(self)
	for _, b := range ins {
		il.Key, il.Target, il.Source = append(il.Key, incomingKey(b.target)), append(il.Target, ut.row(b.target)), append(il.Source, src)
		il.Part, il.Shard, il.Addr = append(il.Part, b.part), append(il.Shard, b.shard), append(il.Addr, b.addr)
	}
	return il
}

// checkIncoming checks an incoming list's columns and unit rows, so readers never index past them.
func checkIncoming(il *store.IncomingList) error {
	n := len(il.Key)
	if len(il.Target) != n || len(il.Source) != n || len(il.Part) != n || len(il.Shard) != n || len(il.Addr) != n {
		return fmt.Errorf("%w: incoming list columns differ", store.ErrCorrupt)
	}
	nu := uint32(len(il.Units.Path))
	for i := 0; i < n; i++ {
		if il.Target[i] >= nu || il.Source[i] >= nu {
			return fmt.Errorf("%w: incoming list names a unit row past its table", store.ErrCorrupt)
		}
	}
	return nil
}

// IncomingOf builds the incoming directory, the manifest's In table, from the link units' incoming lists
// (links[i] is unit i's result): a bounded streaming merge of the per-unit lists (store.MergeRange, one cursor per
// list over the whole key range), each row's target and source named by their unit rows, then in (target, source,
// part, shard) order. It holds the mapped lists and the table it returns, nothing per link row.
func IncomingOf(ctx context.Context, in Input, links []run.Result) (*store.InTable, error) {
	ux := newUnitIndex(in.Units)
	views := make([]*portionView, len(links))
	release := func() error {
		var errs []error
		for _, v := range views {
			if v != nil {
				errs = append(errs, v.close())
			}
		}
		return errors.Join(errs...)
	}
	keys := make([][]model.KeyHash, len(links))
	for i, r := range links {
		if r.State == run.StateFailed {
			continue
		}
		v, err := openLink(ctx, in.Reader, r.Output)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("%s: %w", r.ID.Name, err), release())
		}
		views[i], keys[i] = v, v.incoming.Key
	}
	type row struct {
		target, source, part, shard uint32
		addr                        store.Addr
	}
	var rows []row
	var merr error
	store.MergeRange(keys, store.KeyRange{}, nil, func(p, r int) {
		il := views[p].incoming
		id := unitAt(&il.Units, &il.Strings, il.Target[r])
		t, ok := ux.row(id)
		if !ok {
			merr = errors.Join(merr, fmt.Errorf("%w: %s writes into unit %s, not published", store.ErrCorrupt, in.Units[p].Name, id.path))
			return
		}
		rows = append(rows, row{target: uint32(t), source: uint32(p), part: il.Part[r], shard: il.Shard[r], addr: il.Addr[r]})
	})
	if err := errors.Join(merr, release()); err != nil {
		return nil, err
	}
	// The merge emits each target's rows together (in source, part, shard order); targets come in key order.
	sort.SliceStable(rows, func(a, b int) bool { return rows[a].target < rows[b].target })
	t := &store.InTable{}
	for _, r := range rows {
		t.Target, t.Source, t.Part, t.Shard = append(t.Target, r.target), append(t.Source, r.source), append(t.Part, r.part), append(t.Shard, r.shard)
		t.Addr = append(t.Addr, r.addr)
	}
	return t, nil
}

// inRows are the rows [lo, hi) of the incoming directory t whose target is unit u.
func inRows(t *store.InTable, u int) (lo, hi int) {
	lo = sort.Search(len(t.Target), func(i int) bool { return int(t.Target[i]) >= u })
	hi = lo + sort.Search(len(t.Target)-lo, func(i int) bool { return int(t.Target[lo+i]) > u })
	return lo, hi
}

// openLink maps the portion blob a link unit's output names, with its tables and incoming list.
func openLink(ctx context.Context, rd store.Reader, out []byte) (*portionView, error) {
	o, err := readOutput(out)
	if err != nil {
		return nil, err
	}
	v, err := openPortions(ctx, rd, o.Portions)
	if err != nil {
		return nil, err
	}
	if v.tables == nil || v.incoming == nil {
		return nil, errors.Join(fmt.Errorf("%w: link portion blob %s without its tables", store.ErrCorrupt, o.Portions), v.close())
	}
	if err := checkIncoming(v.incoming); err != nil {
		return nil, errors.Join(err, v.close())
	}
	return v, nil
}
