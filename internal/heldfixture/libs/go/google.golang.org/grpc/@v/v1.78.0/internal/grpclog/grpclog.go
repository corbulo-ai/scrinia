// Declarations of google.golang.org/grpc/internal/grpclog at v1.78.0 (declarations only, no body).

package grpclog

import (
	p0 "google.golang.org/grpc/grpclog"
)

func NewPrefixLogger(logger p0.DepthLoggerV2, prefix string) *PrefixLogger

type PrefixLogger struct {
	logger p0.DepthLoggerV2
	prefix string
}

func (*PrefixLogger) Infof(format string, args ...any)
func (*PrefixLogger) Warningf(format string, args ...any)
func (*PrefixLogger) Errorf(format string, args ...any)
func (*PrefixLogger) V(l int) bool
