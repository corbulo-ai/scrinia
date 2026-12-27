// Declarations of github.com/cometbft/cometbft/libs/bits at v0.38.23 (declarations only, no body).

package bits

import (
	p1 "github.com/cometbft/cometbft/proto/tendermint/libs/bits"
	p0 "sync"
)

type BitArray struct {
	mtx   p0.Mutex
	Bits  int      "json:\"bits\""
	Elems []uint64 "json:\"elems\""
}

func (*BitArray) Size() int
func (*BitArray) GetIndex(i int) bool
func (*BitArray) getIndex(i int) bool
func (*BitArray) SetIndex(i int, v bool) bool
func (*BitArray) setIndex(i int, v bool) bool
func (*BitArray) Copy() *BitArray
func (*BitArray) copy() *BitArray
func (*BitArray) copyBits(bits int) *BitArray
func (*BitArray) Or(o *BitArray) *BitArray
func (*BitArray) And(o *BitArray) *BitArray
func (*BitArray) and(o *BitArray) *BitArray
func (*BitArray) Not() *BitArray
func (*BitArray) not() *BitArray
func (*BitArray) Sub(o *BitArray) *BitArray
func (*BitArray) IsEmpty() bool
func (*BitArray) IsFull() bool
func (*BitArray) PickRandom() (int, bool)
func (*BitArray) getNumTrueIndices() int
func (*BitArray) getNthTrueIndex(n int) int
func (*BitArray) String() string
func (*BitArray) StringIndented(indent string) string
func (*BitArray) stringIndented(indent string) string
func (*BitArray) Bytes() []byte
func (*BitArray) Update(o *BitArray)
func (*BitArray) MarshalJSON() ([]byte, error)
func (*BitArray) UnmarshalJSON(bz []byte) error
func (*BitArray) ToProto() *p1.BitArray
func (*BitArray) FromProto(protoBitArray *p1.BitArray)
func (*BitArray) ValidateBasic() error
func NewBitArray(bits int) *BitArray
func NewBitArrayFromFn(bits int, fn func(int) bool) *BitArray
