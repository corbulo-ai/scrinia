// Declarations of github.com/nats-io/nats.go at v1.37.0 (declaration-only, no body; the publish
// and subscribe surface only).

package nats

type Options struct {
	Url  string
	Name string
}

type Option func(*Options) error

type Conn struct{}

func Connect(url string, options ...Option) (*Conn, error)

func (*Conn) Publish(subj string, data []byte) error
func (*Conn) Subscribe(subj string, cb MsgHandler) (*Subscription, error)
func (*Conn) QueueSubscribe(subj, queue string, cb MsgHandler) (*Subscription, error)
func (*Conn) Close()

type MsgHandler func(msg *Msg)

type Header map[string][]string

type Msg struct {
	Subject string
	Reply   string
	Header  Header
	Data    []byte
	Sub     *Subscription
}

type Subscription struct {
	Subject string
	Queue   string
}

func (*Subscription) Unsubscribe() error
