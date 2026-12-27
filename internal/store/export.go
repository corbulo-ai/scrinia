package store

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// ExportRef names a unit's export data blob: its address and the run-cache key it was settled under.
type ExportRef struct {
	Addr Addr
	Key  Addr
}

// ExportRecord is a build unit's export data (the KindExport blob's one section): the language's own encoding of
// the declarations another repository's code may name, opaque to the store.
type ExportRecord struct {
	Data []byte
}

// SettleBlob settles data, a blob a unit publishes, as the Publish sub-unit id of ru and returns its reference. The
// key is the blob's address: one key is one content however many runs settle it, so the runs of one project that
// share its run cache (two pull request heads at once) can never leave one run's bytes under another run's key — a key
// derived from the blob's inputs instead is only as safe as its list is complete (a failed group's reason, an
// ordinal, a read outside the list). A cached entry whose bytes no longer have the address (left by an earlier
// derivation) is absent: the sub-unit settles data again over it.
func SettleBlob(ru run.Unit, id run.UnitID, data []byte) (BlobRef, error) {
	a := AddrOf(data)
	key := run.KeyOf([]byte("blob"), a[:])
	res, err := ru.SubReuse(id, key, func(out []byte) (bool, error) { return AddrOf(out) == a, nil },
		func() ([]byte, error) { return data, nil })
	if err != nil {
		return BlobRef{}, err
	}
	if res.State == run.StateFailed {
		return BlobRef{}, res.Err
	}
	return BlobRef{Addr: a, Key: Addr(key)}, nil
}

// Fetch returns a blob settled as a Publish sub-unit from the run cache.
func Fetch(u run.Unit, name string, key Addr) ([]byte, error) {
	out, ok, err := u.Cached(model.StagePublish, run.Key(key))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, run.Fail(run.ClassTransient, model.ReasonInternalFailure,
			"%s is no longer in the run cache; rerun with -from resolve", name)
	}
	return out, nil
}
