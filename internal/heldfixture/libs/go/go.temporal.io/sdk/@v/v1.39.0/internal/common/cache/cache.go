// Declarations of go.temporal.io/sdk/internal/common/cache at v1.39.0 (declarations only, no body).

package cache

import (
	p0 "time"
)

type Cache interface {
	Clear()
	Delete(key string)
	Exist(key string) bool
	Get(key string) interface{}
	Put(key string, value interface{}) interface{}
	PutIfNotExist(key string, value interface{}) (interface{}, error)
	Release(key string)
	Size() int
}

var ErrCacheFull error

func New(maxSize int, opts *Options) Cache
func NewLRU(maxSize int) Cache
func NewLRUWithInitialCapacity(initialCapacity int, maxSize int) Cache

type Options struct {
	TTL             p0.Duration
	InitialCapacity int
	Pin             bool
	RemovedFunc     RemovedFunc
}
type RemovedFunc func(interface{})
