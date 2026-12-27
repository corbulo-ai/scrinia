package run

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
)

// Key is the content key of a unit's inputs: equal keys mean the unit's output can be reused.
type Key [32]byte

// KeyOf hashes parts, each length-prefixed so that no two different part lists share a key.
func KeyOf(parts ...[]byte) Key {
	h := sha256.New()
	var n [8]byte
	for _, p := range parts {
		binary.LittleEndian.PutUint64(n[:], uint64(len(p)))
		h.Write(n[:])
		h.Write(p)
	}
	var k Key
	copy(k[:], h.Sum(nil))
	return k
}

// String returns the key in hexadecimal.
func (k Key) String() string { return hex.EncodeToString(k[:]) }
