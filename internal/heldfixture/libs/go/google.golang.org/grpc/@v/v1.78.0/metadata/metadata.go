// Declarations of google.golang.org/grpc/metadata at v1.78.0 (declarations only, no body).

package metadata

import (
	p0 "context"
)

func AppendToOutgoingContext(ctx p0.Context, kv ...string) p0.Context
func DecodeKeyValue(k string, v string) (string, string, error)
func FromIncomingContext(ctx p0.Context) (MD, bool)
func FromOutgoingContext(ctx p0.Context) (MD, bool)
func Join(mds ...MD) MD

type MD map[string][]string

func (MD) Len() int
func (MD) Copy() MD
func (MD) Get(k string) []string
func (MD) Set(k string, vals ...string)
func (MD) Append(k string, vals ...string)
func (MD) Delete(k string)
func New(m map[string]string) MD
func NewIncomingContext(ctx p0.Context, md MD) p0.Context
func NewOutgoingContext(ctx p0.Context, md MD) p0.Context
func Pairs(kv ...string) MD
func ValueFromIncomingContext(ctx p0.Context, key string) []string
