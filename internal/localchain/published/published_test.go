package published

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
)

// The curve the keys are of (SEC 2, secp256k1): y² = x³ + 7 over p, the point (gx, gy) of order n.
var (
	p, _  = new(big.Int).SetString("FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEFFFFFC2F", 16)
	n, _  = new(big.Int).SetString("FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEBAAEDCE6AF48A03BBFD25E8CD0364141", 16)
	gx, _ = new(big.Int).SetString("79BE667EF9DCBBAC55A06295CE870B07029BFCDB2DCE28D959F2815B16F81798", 16)
	gy, _ = new(big.Int).SetString("483ADA7726A3C4655DA4FBFC0E1108A8FD17B448A68554199C47D08FFB10D4B8", 16)
)

// sum is the sum of two points of the curve, nil for the one at infinity.
func sum(x1, y1, x2, y2 *big.Int) (x, y *big.Int) {
	if x1 == nil {
		return x2, y2
	}
	var slope *big.Int
	if x1.Cmp(x2) == 0 {
		slope = new(big.Int).Mul(big.NewInt(3), new(big.Int).Mul(x1, x1))
		slope.Mul(slope, new(big.Int).ModInverse(new(big.Int).Lsh(y1, 1), p))
	} else {
		slope = new(big.Int).Sub(y2, y1)
		slope.Mul(slope, new(big.Int).ModInverse(new(big.Int).Mod(new(big.Int).Sub(x2, x1), p), p))
	}
	x = new(big.Int).Mul(slope, slope)
	x.Sub(x, x1).Sub(x, x2).Mod(x, p)
	y = new(big.Int).Sub(x1, x)
	y.Mul(y, slope).Sub(y, y1).Mod(y, p)
	return x, y
}

// public is the compressed public key of key k.
func public(k *big.Int) []byte {
	var x, y *big.Int
	ax, ay := gx, gy
	for i := range k.BitLen() {
		if k.Bit(i) == 1 {
			x, y = sum(x, y, ax, ay)
		}
		ax, ay = sum(ax, ay, ax, ay)
	}
	return append([]byte{2 + byte(y.Bit(0))}, x.FillBytes(make([]byte, 32))...)
}

// derived are the first count keys of phrase by Path.
func derived(t *testing.T, phrase string, count uint32) [][]byte {
	t.Helper()
	seed, err := pbkdf2.Key(sha512.New, phrase, []byte("mnemonic"), 2048, 64)
	require.NoError(t, err)
	mac := func(key, data []byte) []byte {
		h := hmac.New(sha512.New, key)
		h.Write(data)
		return h.Sum(nil)
	}
	child := func(key, chain []byte, i uint32) (k, c []byte) {
		data := append([]byte{0}, key...)
		if i < 1<<31 {
			data = public(new(big.Int).SetBytes(key))
		}
		out := mac(chain, binary.BigEndian.AppendUint32(data, i))
		sum := new(big.Int).Add(new(big.Int).SetBytes(out[:32]), new(big.Int).SetBytes(key))
		return sum.Mod(sum, n).FillBytes(make([]byte, 32)), out[32:]
	}
	root := mac([]byte("Bitcoin seed"), seed)
	key, chain := root[:32], root[32:]
	require.Equal(t, "m/44'/60'/0'/0/", Path)
	for _, i := range []uint32{1<<31 + 44, 1<<31 + 60, 1 << 31, 0} {
		key, chain = child(key, chain, i)
	}
	var out [][]byte
	for i := range count {
		k, _ := child(key, chain, i)
		out = append(out, k)
	}
	return out
}

// TestDigests: the digests are those of the keys the phrase gives by its path, no more and no fewer. The first is the one
// anvil prints when it starts, of which the first bytes stand here.
func TestDigests(t *testing.T) {
	require.Equal(t, "0279be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798", hex.EncodeToString(public(big.NewInt(1))))
	keys := derived(t, Phrase, 20)
	require.Equal(t, "ac0974be", hex.EncodeToString(keys[0][:4]))
	want := map[string]bool{}
	for _, k := range keys {
		d := sha256.Sum256(k)
		want[hex.EncodeToString(d[:])] = true
		require.True(t, Known(hex.EncodeToString(k)), "a key of the phrase is known: digest %x", d)
		require.True(t, Known("0x"+hex.EncodeToString(k)))
	}
	require.Equal(t, want, digests)
	other := derived(t, Phrase, 21)[20]
	require.False(t, Known(hex.EncodeToString(other)), "an account no tool starts with")
}

func TestKnown(t *testing.T) {
	require.True(t, Known(" test test  test test test test test test test test test junk\n"))
	for _, text := range []string{"", "0x", "$PRIVATE_KEY", "test test test", "0x" + hex.EncodeToString(make([]byte, 32)), hex.EncodeToString(make([]byte, 20))} {
		require.False(t, Known(text), text)
	}
}
