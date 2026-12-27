// Declarations of google.golang.org/grpc/encoding at v1.78.0 (declarations only, no body).

package encoding

import (
	p0 "google.golang.org/grpc/mem"
	p1 "io"
)

type Codec interface {
	Marshal(v any) ([]byte, error)
	Name() string
	Unmarshal(data []byte, v any) error
}
type CodecV2 interface {
	Marshal(v any) (out p0.BufferSlice, err error)
	Name() string
	Unmarshal(data p0.BufferSlice, v any) error
}
type Compressor interface {
	Compress(w p1.Writer) (p1.WriteCloser, error)
	Decompress(r p1.Reader) (p1.Reader, error)
	Name() string
}

func GetCodec(contentSubtype string) Codec
func GetCodecV2(contentSubtype string) CodecV2
func GetCompressor(name string) Compressor

const Identity = "identity"

func RegisterCodec(codec Codec)
func RegisterCodecV2(codec CodecV2)
func RegisterCompressor(c Compressor)
