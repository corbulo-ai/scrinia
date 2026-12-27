// Declarations of github.com/hibiken/asynq at v0.24.1 (declaration-only, no body; the task, handler
// and mux surface only).

package asynq

import "context"

type Task struct {
	typename string
	payload  []byte
}

type Option interface{}

func NewTask(typename string, payload []byte, opts ...Option) *Task
func (t *Task) Type() string
func (t *Task) Payload() []byte

type Handler interface {
	ProcessTask(context.Context, *Task) error
}

type HandlerFunc func(context.Context, *Task) error

func (fn HandlerFunc) ProcessTask(ctx context.Context, task *Task) error

type ServeMux struct{}

func NewServeMux() *ServeMux
func (mux *ServeMux) ProcessTask(ctx context.Context, task *Task) error
func (mux *ServeMux) Handle(pattern string, handler Handler)
func (mux *ServeMux) HandleFunc(pattern string, handler func(context.Context, *Task) error)

type TaskInfo struct {
	ID    string
	Queue string
	Type  string
}

type RedisClientOpt struct {
	Addr string
}

type Client struct{}

func NewClient(r RedisClientOpt) *Client
func (c *Client) Enqueue(task *Task, opts ...Option) (*TaskInfo, error)
func (c *Client) Close() error
