// Declarations of github.com/cometbft/cometbft/libs/log at v0.38.23 (declarations only, no body).

package log

import (
	p3 "github.com/cometbft/cometbft/libs/bytes"
	p1 "github.com/go-kit/log"
	p2 "github.com/go-kit/log/term"
	p0 "io"
)

func AllowAll() Option
func AllowDebug() Option
func AllowDebugWith(key interface{}, value interface{}) Option
func AllowError() Option
func AllowErrorWith(key interface{}, value interface{}) Option
func AllowInfo() Option
func AllowInfoWith(key interface{}, value interface{}) Option
func AllowLevel(lvl string) (Option, error)
func AllowNone() Option
func AllowNoneWith(key interface{}, value interface{}) Option

type LazyBlockHash struct{ block hashable }

func (*LazyBlockHash) String() string

type LazySprintf struct {
	format string
	args   []interface{}
}

func (*LazySprintf) String() string

type Logger interface {
	Debug(msg string, keyvals ...interface{})
	Error(msg string, keyvals ...interface{})
	Info(msg string, keyvals ...interface{})
	With(keyvals ...interface{}) Logger
}

func NewFilter(next Logger, options ...Option) Logger
func NewLazyBlockHash(block hashable) *LazyBlockHash
func NewLazySprintf(format string, args ...interface{}) *LazySprintf
func NewNopLogger() Logger
func NewSyncWriter(w p0.Writer) p0.Writer
func NewTMFmtLogger(w p0.Writer) p1.Logger
func NewTMJSONLogger(w p0.Writer) Logger
func NewTMJSONLoggerNoTS(w p0.Writer) Logger
func NewTMLogger(w p0.Writer) Logger
func NewTMLoggerWithColorFn(w p0.Writer, colorFn func(keyvals ...interface{}) p2.FgBgColor) Logger
func NewTracingLogger(next Logger) Logger

type Option func(*filter)

func TestingLogger() Logger
func TestingLoggerWithColorFn(colorFn func(keyvals ...interface{}) p2.FgBgColor) Logger
func TestingLoggerWithOutput(w p0.Writer) Logger

type filter struct {
	next             Logger
	allowed          level
	initiallyAllowed level
	allowedKeyvals   map[keyval]level
}

func (*filter) Info(msg string, keyvals ...interface{})
func (*filter) Debug(msg string, keyvals ...interface{})
func (*filter) Error(msg string, keyvals ...interface{})
func (*filter) With(keyvals ...interface{}) Logger

type hashable interface{ Hash() p3.HexBytes }
type keyval struct {
	key   interface{}
	value interface{}
}
type level byte
