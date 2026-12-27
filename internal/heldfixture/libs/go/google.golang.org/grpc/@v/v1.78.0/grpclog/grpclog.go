// Declarations of google.golang.org/grpc/grpclog at v1.78.0 (declarations only, no body).

package grpclog

import (
	p0 "google.golang.org/grpc/grpclog/internal"
	p1 "io"
)

func Component(componentName string) DepthLoggerV2

type DepthLoggerV2 interface {
	ErrorDepth(depth int, args ...any)
	FatalDepth(depth int, args ...any)
	InfoDepth(depth int, args ...any)
	WarningDepth(depth int, args ...any)
	p0.LoggerV2
}

func Error(args ...any)
func ErrorDepth(depth int, args ...any)
func Errorf(format string, args ...any)
func Errorln(args ...any)
func Fatal(args ...any)
func FatalDepth(depth int, args ...any)
func Fatalf(format string, args ...any)
func Fatalln(args ...any)
func Info(args ...any)
func InfoDepth(depth int, args ...any)
func Infof(format string, args ...any)
func Infoln(args ...any)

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

func NewLoggerV2(infoW p1.Writer, warningW p1.Writer, errorW p1.Writer) LoggerV2
func NewLoggerV2WithVerbosity(infoW p1.Writer, warningW p1.Writer, errorW p1.Writer, v int) LoggerV2
func Print(args ...any)
func Printf(format string, args ...any)
func Println(args ...any)
func SetLogger(l Logger)
func SetLoggerV2(l LoggerV2)
func V(l int) bool
func Warning(args ...any)
func WarningDepth(depth int, args ...any)
func Warningf(format string, args ...any)
func Warningln(args ...any)
