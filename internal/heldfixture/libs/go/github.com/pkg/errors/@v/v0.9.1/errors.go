// Declarations of github.com/pkg/errors at v0.9.1 (declarations only, no body).

package errors

import (
	p0 "fmt"
)

func As(err error, target interface{}) bool
func Cause(err error) error
func Errorf(format string, args ...interface{}) error

type Frame uintptr

func (Frame) pc() uintptr
func (Frame) file() string
func (Frame) line() int
func (Frame) name() string
func (Frame) Format(s p0.State, verb rune)
func (Frame) MarshalText() ([]byte, error)
func Is(err error, target error) bool
func New(message string) error

type StackTrace []Frame

func (StackTrace) Format(s p0.State, verb rune)
func (StackTrace) formatSlice(s p0.State, verb rune)
func Unwrap(err error) error
func WithMessage(err error, message string) error
func WithMessagef(err error, format string, args ...interface{}) error
func WithStack(err error) error
func Wrap(err error, message string) error
func Wrapf(err error, format string, args ...interface{}) error
