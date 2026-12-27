// Declarations of github.com/cometbft/cometbft/libs/math at v0.38.23 (declarations only, no body).

package math

var ErrOverflowInt32 error
var ErrOverflowInt8 error
var ErrOverflowUint8 error

type Fraction struct {
	Numerator   uint64 "json:\"numerator\""
	Denominator uint64 "json:\"denominator\""
}

func (Fraction) String() string
func MaxInt(a int, b int) int
func MaxInt64(a int64, b int64) int64
func MinInt(a int, b int) int
func MinInt64(a int64, b int64) int64
func ParseFraction(f string) (Fraction, error)
func SafeAddInt32(a int32, b int32) int32
func SafeConvertInt32(a int64) int32
func SafeConvertInt8(a int64) (int8, error)
func SafeConvertUint8(a int64) (uint8, error)
func SafeSubInt32(a int32, b int32) int32
