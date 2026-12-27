// Declarations of google.golang.org/grpc/internal/buffer at v1.78.0 (declarations only, no body).

package buffer

import (
	p0 "sync"
)

func NewUnbounded() *Unbounded

type Unbounded struct {
	c       chan any
	closed  bool
	closing bool
	mu      p0.Mutex
	backlog []any
}

func (*Unbounded) Put(t any) error
func (*Unbounded) Load()
func (*Unbounded) Get() <-chan any
func (*Unbounded) Close()
