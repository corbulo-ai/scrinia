// Declarations of github.com/cometbft/cometbft/libs/cmap at v0.38.23 (declarations only, no body).

package cmap

import (
	p0 "github.com/cometbft/cometbft/libs/sync"
)

type CMap struct {
	m map[string]interface{}
	l p0.Mutex
}

func (*CMap) Set(key string, value interface{})
func (*CMap) Get(key string) interface{}
func (*CMap) Has(key string) bool
func (*CMap) Delete(key string)
func (*CMap) Size() int
func (*CMap) Clear()
func (*CMap) Keys() []string
func (*CMap) Values() []interface{}
func NewCMap() *CMap
