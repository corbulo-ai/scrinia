// Declarations of github.com/cosmos/cosmos-sdk/server/api at v0.53.8 (declarations only, no body).

package api

import (
	p8 "context"
	p1 "cosmossdk.io/log"
	p0 "github.com/cosmos/cosmos-sdk/client"
	p9 "github.com/cosmos/cosmos-sdk/server/config"
	p5 "github.com/cosmos/cosmos-sdk/telemetry"
	p3 "github.com/gorilla/mux"
	p4 "github.com/grpc-ecosystem/grpc-gateway/runtime"
	p2 "google.golang.org/grpc"
	p7 "net"
	p6 "sync"
)

func CustomGRPCHeaderMatcher(key string) (string, bool)
func New(clientCtx p0.Context, logger p1.Logger, grpcSrv *p2.Server) *Server

type Server struct {
	Router            *p3.Router
	GRPCGatewayRouter *p4.ServeMux
	ClientCtx         p0.Context
	GRPCSrv           *p2.Server
	logger            p1.Logger
	metrics           *p5.Metrics
	mtx               p6.Mutex
	listener          p7.Listener
}

func (*Server) Start(ctx p8.Context, cfg p9.Config) error
func (*Server) Close() error
func (*Server) SetTelemetry(m *p5.Metrics)
func (*Server) registerMetrics()
