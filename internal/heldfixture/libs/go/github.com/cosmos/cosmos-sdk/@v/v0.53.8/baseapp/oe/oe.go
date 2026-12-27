// Declarations of github.com/cosmos/cosmos-sdk/baseapp/oe at v0.53.8 (declarations only, no body).

package oe

import (
	p0 "context"
	p2 "cosmossdk.io/log"
	p1 "github.com/cometbft/cometbft/abci/types"
	p3 "sync"
)

type FinalizeBlockFunc func(p0.Context, *p1.RequestFinalizeBlock) (*p1.ResponseFinalizeBlock, error)

func NewOptimisticExecution(logger p2.Logger, fn FinalizeBlockFunc, opts ...func(*OptimisticExecution)) *OptimisticExecution

type OptimisticExecution struct {
	finalizeBlockFunc FinalizeBlockFunc
	logger            p2.Logger
	mtx               p3.Mutex
	stopCh            chan struct{}
	request           *p1.RequestFinalizeBlock
	response          *p1.ResponseFinalizeBlock
	err               error
	cancelFunc        func()
	initialized       bool
	abortRate         int
}

func (*OptimisticExecution) Reset()
func (*OptimisticExecution) Enabled() bool
func (*OptimisticExecution) Initialized() bool
func (*OptimisticExecution) Execute(req *p1.RequestProcessProposal)
func (*OptimisticExecution) AbortIfNeeded(reqHash []byte) bool
func (*OptimisticExecution) Abort()
func (*OptimisticExecution) WaitResult() (*p1.ResponseFinalizeBlock, error)
func WithAbortRate(rate int) func(*OptimisticExecution)
