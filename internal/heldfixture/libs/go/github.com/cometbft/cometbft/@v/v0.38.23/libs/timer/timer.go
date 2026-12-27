// Declarations of github.com/cometbft/cometbft/libs/timer at v0.38.23 (declarations only, no body).

package timer

import (
	p1 "github.com/cometbft/cometbft/libs/sync"
	p0 "time"
)

func NewThrottleTimer(name string, dur p0.Duration) *ThrottleTimer

type ThrottleTimer struct {
	Name  string
	Ch    chan struct{}
	quit  chan struct{}
	dur   p0.Duration
	mtx   p1.Mutex
	timer *p0.Timer
	isSet bool
}

func (*ThrottleTimer) fireRoutine()
func (*ThrottleTimer) Set()
func (*ThrottleTimer) Unset()
func (*ThrottleTimer) Stop() bool
