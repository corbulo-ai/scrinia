// Declarations of google.golang.org/grpc/internal/grpcsync at v1.78.0 (declarations only, no body).

package grpcsync

import (
	p1 "context"
	p0 "google.golang.org/grpc/internal/buffer"
	p3 "sync"
	p2 "sync/atomic"
)

type CallbackSerializer struct {
	done      chan struct{}
	callbacks *p0.Unbounded
}

func (*CallbackSerializer) TrySchedule(f func(ctx p1.Context))
func (*CallbackSerializer) ScheduleOr(f func(ctx p1.Context), onFailure func())
func (*CallbackSerializer) run(ctx p1.Context)
func (*CallbackSerializer) Done() <-chan struct{}

type Event struct {
	fired p2.Bool
	c     chan struct{}
}

func (*Event) Fire() bool
func (*Event) Done() <-chan struct{}
func (*Event) HasFired() bool
func NewCallbackSerializer(ctx p1.Context) *CallbackSerializer
func NewEvent() *Event
func NewPubSub(ctx p1.Context) *PubSub

type PubSub struct {
	cs          *CallbackSerializer
	mu          p3.Mutex
	msg         any
	subscribers map[Subscriber]bool
}

func (*PubSub) Subscribe(sub Subscriber) (cancel func())
func (*PubSub) Publish(msg any)
func (*PubSub) Done() <-chan struct{}

type Subscriber interface{ OnMessage(msg any) }
