package link

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/store"
)

// sharedPortions maps each portion blob once for every reader that holds it: the calls step's key loop and its
// units read the same node portions, and a node-request range's portion is one blob for the whole repository
// (1.4 GB on a 2,486-file repository). Opening it per unit re-checked its sections' CRC and re-mapped it per unit:
// 2,815 times on that repository, about half an hour on one thread. A view, once open, is read-only and safe for
// concurrent readers; close unmaps every view, after the last reader is done.
type sharedPortions struct {
	rd    store.Reader
	mu    sync.Mutex
	views map[store.Addr]*sharedView
}

// sharedView is one blob's view, opened by the first reader that asks for it.
type sharedView struct {
	once sync.Once
	v    *portionView
	err  error
}

func newSharedPortions(rd store.Reader) *sharedPortions {
	return &sharedPortions{rd: rd, views: map[store.Addr]*sharedView{}}
}

// open returns blob a's view, mapping it on first use; a node portion is checked (store.CheckWrittenNodePortion) once, when
// it is first opened. A failure to open is the failure of every reader asking for that blob.
func (s *sharedPortions) open(ctx context.Context, a store.Addr) (*portionView, error) {
	sv, err := s.view(ctx, a)
	if err != nil {
		return nil, err
	}
	return sv.v, nil
}

func (s *sharedPortions) view(ctx context.Context, a store.Addr) (*sharedView, error) {
	s.mu.Lock()
	sv, ok := s.views[a]
	if !ok {
		sv = &sharedView{}
		s.views[a] = sv
	}
	s.mu.Unlock()
	sv.once.Do(func() {
		v, err := openPortions(ctx, s.rd, a)
		if err != nil {
			sv.err = err
			return
		}
		if p := v.nodes; p != nil {
			if err := store.CheckWrittenNodePortion(p); err != nil {
				sv.err = errors.Join(fmt.Errorf("node portion %s: %w", a, err), v.close())
				return
			}
		}
		sv.v = v
	})
	if sv.err != nil {
		return nil, sv.err
	}
	return sv, nil
}

// nodes returns node portion a's view, failing when blob a holds none.
func (s *sharedPortions) nodes(ctx context.Context, a store.Addr) (*sharedView, error) {
	sv, err := s.view(ctx, a)
	if err != nil {
		return nil, err
	}
	if sv.v.nodes == nil {
		return nil, fmt.Errorf("%w: blob %s is not a node portion", store.ErrCorrupt, a)
	}
	return sv, nil
}

// close unmaps every view opened.
func (s *sharedPortions) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for _, sv := range s.views {
		if sv.v != nil {
			errs = append(errs, sv.v.close())
		}
	}
	s.views = map[store.Addr]*sharedView{}
	return errors.Join(errs...)
}
