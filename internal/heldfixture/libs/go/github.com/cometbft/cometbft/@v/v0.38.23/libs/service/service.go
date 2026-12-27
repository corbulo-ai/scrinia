// Declarations of github.com/cometbft/cometbft/libs/service at v0.38.23 (declarations only, no body).

package service

import (
	p0 "github.com/cometbft/cometbft/libs/log"
)

type BaseService struct {
	Logger  p0.Logger
	name    string
	started uint32
	stopped uint32
	quit    chan struct{}
	impl    Service
}

func (*BaseService) SetLogger(l p0.Logger)
func (*BaseService) Start() error
func (*BaseService) OnStart() error
func (*BaseService) Stop() error
func (*BaseService) OnStop()
func (*BaseService) Reset() error
func (*BaseService) OnReset() error
func (*BaseService) IsRunning() bool
func (*BaseService) Wait()
func (*BaseService) String() string
func (*BaseService) Quit() <-chan struct{}

var ErrAlreadyStarted error
var ErrAlreadyStopped error
var ErrNotStarted error

func NewBaseService(logger p0.Logger, name string, impl Service) *BaseService

type Service interface {
	IsRunning() bool
	OnReset() error
	OnStart() error
	OnStop()
	Quit() <-chan struct{}
	Reset() error
	SetLogger(p0.Logger)
	Start() error
	Stop() error
	String() string
}
