package lang

import (
	"math/big"
	"strings"
)

// base58Digits are the digits of base 58 as Bitcoin orders them: no 0, O, I or l.
const base58Digits = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

// AccountBytes is how many bytes the address of a Solana account has.
const AccountBytes = 32

// Base58 are the bytes text writes in base 58, each leading 1 a zero byte; false for a text that is none.
func Base58(text string) ([]byte, bool) {
	n, base := new(big.Int), big.NewInt(int64(len(base58Digits)))
	for _, c := range text {
		d := strings.IndexRune(base58Digits, c)
		if d < 0 {
			return nil, false
		}
		n.Add(n.Mul(n, base), big.NewInt(int64(d)))
	}
	zeros := len(text) - len(strings.TrimLeft(text, base58Digits[:1]))
	return append(make([]byte, zeros), n.Bytes()...), text != ""
}

// Account are the bytes of the address of a Solana account; false for a text that is none.
func Account(text string) ([]byte, bool) {
	if len(text) > 2*AccountBytes { // no such address is that long
		return nil, false
	}
	b, ok := Base58(text)
	return b, ok && len(b) == AccountBytes
}
