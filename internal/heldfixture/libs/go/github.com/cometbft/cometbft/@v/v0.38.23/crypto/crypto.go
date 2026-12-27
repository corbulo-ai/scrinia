// Declarations of github.com/cometbft/cometbft/crypto at v0.38.23 (declarations only, no body).

package crypto

import (
	p0 "github.com/cometbft/cometbft/libs/bytes"
	p1 "io"
)

type Address = p0.HexBytes

func AddressHash(bz []byte) Address

const AddressSize = 20

type BatchVerifier interface {
	Add(key PubKey, message []byte, signature []byte) error
	Verify() (bool, []bool)
}

func CRandBytes(numBytes int) []byte
func CRandHex(numDigits int) string
func CReader() p1.Reader

type PrivKey interface {
	Bytes() []byte
	Equals(PrivKey) bool
	PubKey() PubKey
	Sign(msg []byte) ([]byte, error)
	Type() string
}
type PubKey interface {
	Address() Address
	Bytes() []byte
	Equals(PubKey) bool
	Type() string
	VerifySignature(msg []byte, sig []byte) bool
}

func Sha256(bytes []byte) []byte

type Symmetric interface {
	Decrypt(ciphertext []byte, secret []byte) (plaintext []byte, err error)
	Encrypt(plaintext []byte, secret []byte) (ciphertext []byte)
	Keygen() []byte
}

const Version = "0.9.0-dev"
