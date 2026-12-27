package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// Addr is a blob's content address: SHA-256 of its raw bytes, header included. A durable source may hold the
// bytes compressed; the address is always of the raw bytes.
type Addr [32]byte

// AddrOf returns the address of raw blob bytes.
func AddrOf(b []byte) Addr { return Addr(sha256.Sum256(b)) }

func (a Addr) String() string { return hex.EncodeToString(a[:]) }

// ParseAddr parses a hex address.
func ParseAddr(s string) (Addr, error) {
	var a Addr
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != len(a) {
		return a, fmt.Errorf("%w: address %q", ErrCorrupt, s)
	}
	copy(a[:], b)
	return a, nil
}
