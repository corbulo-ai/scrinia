// Declarations of google.golang.org/grpc/internal/status at v1.78.0 (declarations only, no body).

package status

import (
	p1 "google.golang.org/genproto/googleapis/rpc/status"
	p0 "google.golang.org/grpc/codes"
	p2 "google.golang.org/protobuf/protoadapt"
)

func Err(c p0.Code, msg string) error

type Error struct{ s *Status }

func (*Error) Error() string
func (*Error) GRPCStatus() *Status
func (*Error) Is(target error) bool
func Errorf(c p0.Code, format string, a ...any) error
func FromProto(s *p1.Status) *Status
func IsRestrictedControlPlaneCode(s *Status) bool
func New(c p0.Code, msg string) *Status
func NewWithProto(code p0.Code, message string, statusProto []string) *Status
func Newf(c p0.Code, format string, a ...any) *Status
func RawStatusProto(s *Status) *p1.Status

type Status struct{ s *p1.Status }

func (*Status) Code() p0.Code
func (*Status) Message() string
func (*Status) Proto() *p1.Status
func (*Status) Err() error
func (*Status) WithDetails(details ...p2.MessageV1) (*Status, error)
func (*Status) Details() []any
func (*Status) String() string
