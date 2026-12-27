// Declarations of go.temporal.io/sdk/log at v1.39.0 (declarations only, no body).

package log

import (
	p0 "log/slog"
)

type Logger interface {
	Debug(msg string, keyvals ...interface{})
	Error(msg string, keyvals ...interface{})
	Info(msg string, keyvals ...interface{})
	Warn(msg string, keyvals ...interface{})
}

func NewStructuredLogger(logger *p0.Logger) Logger
func Skip(logger Logger, depth int) Logger
func With(logger Logger, keyvals ...interface{}) Logger

type WithLogger interface {
	With(keyvals ...interface{}) Logger
}
type WithSkipCallers interface{ WithCallerSkip(int) Logger }
