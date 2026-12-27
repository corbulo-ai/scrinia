// Declarations of cloud.google.com/go/pubsub at v1.33.0 (declaration-only, no body; the client,
// topic and subscription surface only. Message is an alias of internal/pubsub's Message there: declared here).

package pubsub

import "context"

type Client struct{}

func NewClient(ctx context.Context, projectID string) (c *Client, err error)
func (c *Client) Topic(id string) *Topic
func (c *Client) Subscription(id string) *Subscription
func (c *Client) Close() error

type Message struct {
	ID          string
	Data        []byte
	Attributes  map[string]string
	OrderingKey string
}

func (m *Message) Ack()
func (m *Message) Nack()

type PublishResult struct{}

func (r *PublishResult) Get(ctx context.Context) (serverID string, err error)

type Topic struct{}

func (t *Topic) Publish(ctx context.Context, msg *Message) *PublishResult
func (t *Topic) Stop()

type Subscription struct{}

func (s *Subscription) Receive(ctx context.Context, f func(context.Context, *Message)) error
