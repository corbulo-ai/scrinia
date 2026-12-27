// Declarations of github.com/cometbft/cometbft/libs/pubsub at v0.38.23 (declarations only, no body).

package pubsub

import (
	p2 "context"
	p0 "github.com/cometbft/cometbft/libs/service"
	p1 "github.com/cometbft/cometbft/libs/sync"
)

func BufferCapacity(cap int) Option

var ErrAlreadySubscribed error
var ErrOutOfCapacity error
var ErrSubscriptionNotFound error
var ErrUnsubscribed error

type Message struct {
	data   interface{}
	events map[string][]string
}

func (Message) Data() interface{}
func (Message) Events() map[string][]string
func NewMessage(data interface{}, events map[string][]string) Message
func NewServer(options ...Option) *Server
func NewSubscription(outCapacity int) *Subscription

type Option func(*Server)
type Query interface {
	Matches(events map[string][]string) (bool, error)
	String() string
}
type Server struct {
	p0.BaseService
	cmds          chan cmd
	cmdsCap       int
	mtx           p1.RWMutex
	subscriptions map[string]map[string]struct{}
}

func (*Server) BufferCapacity() int
func (*Server) Subscribe(ctx p2.Context, clientID string, query Query, outCapacity ...int) (*Subscription, error)
func (*Server) SubscribeUnbuffered(ctx p2.Context, clientID string, query Query) (*Subscription, error)
func (*Server) subscribe(ctx p2.Context, clientID string, query Query, outCapacity int) (*Subscription, error)
func (*Server) Unsubscribe(ctx p2.Context, clientID string, query Query) error
func (*Server) UnsubscribeAll(ctx p2.Context, clientID string) error
func (*Server) NumClients() int
func (*Server) NumClientSubscriptions(clientID string) int
func (*Server) Publish(ctx p2.Context, msg interface{}) error
func (*Server) PublishWithEvents(ctx p2.Context, msg interface{}, events map[string][]string) error
func (*Server) OnStop()
func (*Server) OnStart() error
func (*Server) OnReset() error
func (*Server) loop(state state)

type Subscription struct {
	out      chan Message
	canceled chan struct{}
	mtx      p1.RWMutex
	err      error
}

func (*Subscription) Out() <-chan Message
func (*Subscription) Canceled() <-chan struct{}
func (*Subscription) Err() error
func (*Subscription) cancel(err error)

type cmd struct {
	op           operation
	query        Query
	subscription *Subscription
	clientID     string
	msg          interface{}
	events       map[string][]string
}
type operation int
type queryPlusRefCount struct {
	q        Query
	refCount int
}
type state struct {
	subscriptions map[string]map[string]*Subscription
	queries       map[string]*queryPlusRefCount
}

func (*state) add(clientID string, q Query, subscription *Subscription)
func (*state) remove(clientID string, qStr string, reason error)
func (*state) removeClient(clientID string, reason error)
func (*state) removeAll(reason error)
func (*state) send(msg interface{}, events map[string][]string) error
