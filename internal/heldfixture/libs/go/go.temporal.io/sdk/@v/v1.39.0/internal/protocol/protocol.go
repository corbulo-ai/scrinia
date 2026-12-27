// Declarations of go.temporal.io/sdk/internal/protocol at v1.39.0 (declarations only, no body).

package protocol

import (
	p0 "go.temporal.io/api/protocol/v1"
	p1 "google.golang.org/protobuf/proto"
	p2 "google.golang.org/protobuf/types/known/anypb"
	p3 "sync"
)

var ErrProtoNameNotFound error

type Instance interface {
	HandleMessage(*p0.Message) error
	HasCompleted() bool
}

func MustMarshalAny(msg p1.Message) *p2.Any
func NameFromMessage(msg *p0.Message) (string, error)
func NewRegistry() *Registry

type Registry struct {
	mut       p3.Mutex
	instances map[string]Instance
}

func (*Registry) FindOrAdd(instID string, ctor func() Instance) Instance
func (*Registry) ClearCompleted()
