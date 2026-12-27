// Declarations of google.golang.org/grpc/mem at v1.78.0 (declarations only, no body).

package mem

import (
	p0 "io"
)

type Buffer interface {
	Free()
	Len() int
	ReadOnlyData() []byte
	Ref()
	read(buf []byte) (int, Buffer)
	split(n int) (left Buffer, right Buffer)
}
type BufferPool interface {
	Get(length int) *[]byte
	Put(*[]byte)
}
type BufferSlice []Buffer

func (BufferSlice) Len() int
func (BufferSlice) Ref()
func (BufferSlice) Free()
func (BufferSlice) CopyTo(dst []byte) int
func (BufferSlice) Materialize() []byte
func (BufferSlice) MaterializeToBuffer(pool BufferPool) Buffer
func (BufferSlice) Reader() *Reader
func Copy(data []byte, pool BufferPool) Buffer
func DefaultBufferPool() BufferPool
func IsBelowBufferPoolingThreshold(size int) bool
func NewBuffer(data *[]byte, pool BufferPool) Buffer
func NewTieredBufferPool(poolSizes ...int) BufferPool
func NewWriter(buffers *BufferSlice, pool BufferPool) p0.Writer

type NopBufferPool struct{}

func (NopBufferPool) Get(length int) *[]byte
func (NopBufferPool) Put(*[]byte)
func ReadAll(r p0.Reader, pool BufferPool) (BufferSlice, error)
func ReadUnsafe(dst []byte, buf Buffer) (int, Buffer)

type Reader struct {
	data      BufferSlice
	len       int
	bufferIdx int
}

func (*Reader) Remaining() int
func (*Reader) Reset(s BufferSlice)
func (*Reader) Close() error
func (*Reader) freeFirstBufferIfEmpty() bool
func (*Reader) Read(buf []byte) (n int, _ error)
func (*Reader) ReadByte() (byte, error)
func (*Reader) Discard(n int) (discarded int, err error)
func (*Reader) Peek(n int, res [][]byte) ([][]byte, error)

type SliceBuffer []byte

func (SliceBuffer) ReadOnlyData() []byte
func (SliceBuffer) Ref()
func (SliceBuffer) Free()
func (SliceBuffer) Len() int
func (SliceBuffer) split(n int) (left Buffer, right Buffer)
func (SliceBuffer) read(buf []byte) (int, Buffer)
func SplitUnsafe(buf Buffer, n int) (left Buffer, right Buffer)
