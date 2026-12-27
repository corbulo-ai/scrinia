// Declarations of github.com/cometbft/cometbft/libs/protoio at v0.38.23 (declarations only, no body).

package protoio

import (
	p0 "github.com/cosmos/gogoproto/proto"
	p1 "io"
)

func MarshalDelimited(msg p0.Message) ([]byte, error)
func NewDelimitedReader(r p1.Reader, maxSize int) ReadCloser
func NewDelimitedWriter(w p1.Writer) WriteCloser

type ReadCloser interface {
	Reader
	p1.Closer
}
type Reader interface {
	ReadMsg(msg p0.Message) (int, error)
}

func UnmarshalDelimited(data []byte, msg p0.Message) error

type WriteCloser interface {
	Writer
	p1.Closer
}
type Writer interface{ WriteMsg(p0.Message) (int, error) }
