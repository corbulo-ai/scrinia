// Declarations of github.com/cometbft/cometbft/libs/bytes at v0.38.23 (declarations only, no body).

package bytes

import (
	p0 "fmt"
)

func Fingerprint(slice []byte) []byte

type HexBytes []byte

func (HexBytes) Marshal() ([]byte, error)
func (*HexBytes) Unmarshal(data []byte) error
func (HexBytes) MarshalJSON() ([]byte, error)
func (*HexBytes) UnmarshalJSON(data []byte) error
func (HexBytes) Bytes() []byte
func (HexBytes) String() string
func (HexBytes) Format(s p0.State, verb rune)
