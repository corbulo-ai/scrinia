// Declarations of github.com/segmentio/kafka-go at v0.4.47 (declaration-only, no body; the reader
// and writer surface only).

package kafka

import (
	"context"
	"time"
)

type Message struct {
	Topic     string
	Partition int
	Offset    int64
	Key       []byte
	Value     []byte
	Time      time.Time
}

type ReaderConfig struct {
	Brokers []string
	GroupID string
	Topic   string
}

type Reader struct{}

func NewReader(config ReaderConfig) *Reader
func (r *Reader) ReadMessage(ctx context.Context) (Message, error)
func (r *Reader) FetchMessage(ctx context.Context) (Message, error)
func (r *Reader) Close() error

type Writer struct {
	Topic string
}

func (w *Writer) WriteMessages(ctx context.Context, msgs ...Message) error
func (w *Writer) Close() error
