// Declarations of golang.org/x/sync/semaphore at v0.19.0 (declarations only, no body).

package semaphore

import (
	p1 "container/list"
	p0 "context"
	p2 "sync"
)

func NewWeighted(n int64) *Weighted

type Weighted struct {
	size    int64
	cur     int64
	mu      p2.Mutex
	waiters p1.List
}

func (s *Weighted) Acquire(ctx p0.Context, n int64) error
func (s *Weighted) Release(n int64)
func (s *Weighted) TryAcquire(n int64) bool
