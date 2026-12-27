// Declarations of google.golang.org/grpc/grpclog/internal at v1.78.0 (declarations only, no body).

package internal

import (
	p0 "io"
)

type DepthLoggerV2 interface {
	ErrorDepth(depth int, args ...any)
	FatalDepth(depth int, args ...any)
	InfoDepth(depth int, args ...any)
	WarningDepth(depth int, args ...any)
	LoggerV2
}

var DepthLoggerV2Impl DepthLoggerV2

type Logger interface {
	Fatal(args ...any)
	Fatalf(format string, args ...any)
	Fatalln(args ...any)
	Print(args ...any)
	Printf(format string, args ...any)
	Println(args ...any)
}
type LoggerV2 interface {
	Error(args ...any)
	Errorf(format string, args ...any)
	Errorln(args ...any)
	Fatal(args ...any)
	Fatalf(format string, args ...any)
	Fatalln(args ...any)
	Info(args ...any)
	Infof(format string, args ...any)
	Infoln(args ...any)
	V(l int) bool
	Warning(args ...any)
	Warningf(format string, args ...any)
	Warningln(args ...any)
}
type LoggerV2Config struct {
	Verbosity  int
	FormatJSON bool
}

var LoggerV2Impl LoggerV2

type LoggerWrapper struct{ Logger }

func (*LoggerWrapper) Info(args ...any)
func (*LoggerWrapper) Infoln(args ...any)
func (*LoggerWrapper) Infof(format string, args ...any)
func (*LoggerWrapper) Warning(args ...any)
func (*LoggerWrapper) Warningln(args ...any)
func (*LoggerWrapper) Warningf(format string, args ...any)
func (*LoggerWrapper) Error(args ...any)
func (*LoggerWrapper) Errorln(args ...any)
func (*LoggerWrapper) Errorf(format string, args ...any)
func (*LoggerWrapper) V(int) bool
func NewLoggerV2(infoW p0.Writer, warningW p0.Writer, errorW p0.Writer, c LoggerV2Config) LoggerV2
