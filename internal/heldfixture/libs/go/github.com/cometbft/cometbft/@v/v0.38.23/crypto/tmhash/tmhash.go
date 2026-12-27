// Declarations of github.com/cometbft/cometbft/crypto/tmhash at v0.38.23 (declarations only, no body).

package tmhash

import (
	p0 "hash"
)

const BlockSize = 64

func New() p0.Hash
func NewTruncated() p0.Hash

const Size = 32

func Sum(bz []byte) []byte
func SumMany(data []byte, rest ...[]byte) []byte
func SumTruncated(bz []byte) []byte

const TruncatedSize = 20
