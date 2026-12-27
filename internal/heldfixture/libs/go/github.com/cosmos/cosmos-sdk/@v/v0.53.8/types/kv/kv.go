// Declarations of github.com/cosmos/cosmos-sdk/types/kv at v0.53.8 (declarations only, no body).

package kv

func AssertKeyAtLeastLength(bz []byte, length int)
func AssertKeyLength(bz []byte, length int)

type Pair struct {
	Key   []byte
	Value []byte
}
type Pairs struct{ Pairs []Pair }
