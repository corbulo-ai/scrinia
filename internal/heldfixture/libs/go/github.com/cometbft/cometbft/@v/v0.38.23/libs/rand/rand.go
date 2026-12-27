// Declarations of github.com/cometbft/cometbft/libs/rand at v0.38.23 (declarations only, no body).

package rand

import (
	p0 "github.com/cometbft/cometbft/libs/sync"
	p1 "math/rand"
	p2 "time"
)

func Bool() bool
func Bytes(n int) []byte
func Float32() float32
func Float64() float64
func Int() int
func Int16() int16
func Int31() int32
func Int31n(n int32) int32
func Int32() int32
func Int63() int64
func Int63n(n int64) int64
func Int64() int64
func Intn(n int) int
func NewRand() *Rand
func Perm(n int) []int

type Rand struct {
	p0.Mutex
	rand *p1.Rand
}

func (*Rand) init()
func (*Rand) reset(seed int64)
func (*Rand) Seed(seed int64)
func (*Rand) Str(length int) string
func (*Rand) Uint16() uint16
func (*Rand) Uint32() uint32
func (*Rand) Uint64() uint64
func (*Rand) Uint() uint
func (*Rand) Int16() int16
func (*Rand) Int32() int32
func (*Rand) Int64() int64
func (*Rand) Int() int
func (*Rand) Int31() int32
func (*Rand) Int31n(n int32) int32
func (*Rand) Int63() int64
func (*Rand) Int63n(n int64) int64
func (*Rand) Float32() float32
func (*Rand) Float64() float64
func (*Rand) Time() p2.Time
func (*Rand) Bytes(n int) []byte
func (*Rand) Intn(n int) int
func (*Rand) Bool() bool
func (*Rand) Perm(n int) []int
func Seed(seed int64)
func Str(length int) string
func Time() p2.Time
func Uint() uint
func Uint16() uint16
func Uint32() uint32
func Uint64() uint64
