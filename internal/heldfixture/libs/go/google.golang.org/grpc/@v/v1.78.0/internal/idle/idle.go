// Declarations of google.golang.org/grpc/internal/idle at v1.78.0 (declarations only, no body).

package idle

import (
	p1 "sync"
	p0 "time"
)

type ClientConn interface {
	EnterIdleMode()
	ExitIdleMode()
}
type Manager struct {
	lastCallEndTime           int64
	activeCallsCount          int32
	activeSinceLastTimerCheck int32
	closed                    int32
	cc                        ClientConn
	timeout                   p0.Duration
	idleMu                    p1.RWMutex
	actuallyIdle              bool
	timer                     *p0.Timer
}

func (*Manager) resetIdleTimerLocked(d p0.Duration)
func (*Manager) resetIdleTimer(d p0.Duration)
func (*Manager) handleIdleTimeout()
func (*Manager) tryEnterIdleMode(checkActivity bool) bool
func (*Manager) EnterIdleModeForTesting()
func (*Manager) OnCallBegin()
func (*Manager) ExitIdleMode()
func (*Manager) UnsafeSetNotIdle()
func (*Manager) OnCallEnd()
func (*Manager) isClosed() bool
func (*Manager) Close()
func NewManager(cc ClientConn, timeout p0.Duration) *Manager
