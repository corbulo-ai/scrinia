// Declarations of golang.org/x/sync/errgroup at v0.19.0 (declarations only, no body).

package errgroup

import (
	p0 "context"
	p1 "sync"
)

type token struct{}

func WithContext(ctx p0.Context) (*Group, p0.Context)

type Group struct {
	cancel  func(error)
	wg      p1.WaitGroup
	sem     chan token
	errOnce p1.Once
	err     error
}

func (g *Group) Go(f func() error)
func (g *Group) SetLimit(n int)
func (g *Group) TryGo(f func() error) bool
func (g *Group) Wait() error
