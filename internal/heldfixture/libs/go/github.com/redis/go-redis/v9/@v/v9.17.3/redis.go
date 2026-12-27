// Declarations of github.com/redis/go-redis/v9 at v9.17.3 (declaration-only, no body; the
// publish and subscribe surface, and the string commands Get, Set and Del of string_commands.go and
// generic_commands.go).

package redis

import (
	p0 "context"
	p1 "time"
)

type Options struct {
	Addr     string
	Password string
	DB       int
}

type Cmder interface {
	Name() string
	Err() error
}

type cmdable func(ctx p0.Context, cmd Cmder) error

type Client struct {
	cmdable
}

func NewClient(opt *Options) *Client

func (cmdable) Publish(ctx p0.Context, channel string, message interface{}) *IntCmd

func (cmdable) Get(ctx p0.Context, key string) *StringCmd
func (cmdable) Set(ctx p0.Context, key string, value interface{}, expiration p1.Duration) *StatusCmd
func (cmdable) Del(ctx p0.Context, keys ...string) *IntCmd

type StringCmd struct{}

func (*StringCmd) Err() error
func (*StringCmd) Name() string
func (*StringCmd) Result() (string, error)

type StatusCmd struct{}

func (*StatusCmd) Err() error
func (*StatusCmd) Name() string
func (*StatusCmd) Result() (string, error)

func (*Client) Subscribe(ctx p0.Context, channels ...string) *PubSub
func (*Client) PSubscribe(ctx p0.Context, channels ...string) *PubSub
func (*Client) Close() error

type IntCmd struct{}

func (*IntCmd) Err() error
func (*IntCmd) Name() string
func (*IntCmd) Result() (int64, error)

type PubSub struct{}

func (*PubSub) ReceiveMessage(ctx p0.Context) (*Message, error)
func (*PubSub) Channel(opts ...ChannelOption) <-chan *Message
func (*PubSub) Close() error

type ChannelOption func(c *channel)

type channel struct{}

type Message struct {
	Channel      string
	Pattern      string
	Payload      string
	PayloadSlice []string
}
