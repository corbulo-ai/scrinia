// Declarations of google.golang.org/grpc/status at v1.78.0 (declarations only, no body).

package status

import (
	p1 "google.golang.org/genproto/googleapis/rpc/status"
	p0 "google.golang.org/grpc/codes"
	p2 "google.golang.org/grpc/internal/status"
)

func Code(err error) p0.Code
func Convert(err error) *Status
func Error(c p0.Code, msg string) error
func ErrorProto(s *p1.Status) error
func Errorf(c p0.Code, format string, a ...any) error
func FromContextError(err error) *Status
func FromError(err error) (s *Status, ok bool)
func FromProto(s *p1.Status) *Status
func New(c p0.Code, msg string) *Status
func Newf(c p0.Code, format string, a ...any) *Status

type Status = p2.Status
