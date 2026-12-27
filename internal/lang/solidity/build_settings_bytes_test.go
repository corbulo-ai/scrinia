package solidity

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestFilePattern_letterOfSeveralBytes: a pattern matches the bytes of a path, as forge matches it. ü is two bytes and
// 日 three. Every answer is that of forge 1.8.5 (forge build of these six files, each pattern the paths of one
// compilation restriction: the files compiled with the profile it asks for).
func TestFilePattern_letterOfSeveralBytes(t *testing.T) {
	files := []string{"src/a.sol", "src/fur/B.sol", "src/für/A.sol", "src/ûa.sol", "src/ü.sol", "src/日/C.sol"}
	for _, c := range []struct {
		pattern string
		want    []string
	}{
		{"src/für/**", []string{"src/für/A.sol"}},
		{"src/ü.sol", []string{"src/ü.sol"}},
		{`src/f\ür/**`, []string{"src/für/A.sol"}},
		{"src/日/*.sol", []string{"src/日/C.sol"}},
		{"src/{ü,a}.sol", []string{"src/a.sol", "src/ü.sol"}},
		// ? is one byte
		{"src/f?r/**", []string{"src/fur/B.sol"}},
		{"src/f??r/**", []string{"src/für/A.sol"}},
		{"src/?.sol", []string{"src/a.sol"}},
		{"src/??.sol", []string{"src/ü.sol"}},
		{"src/???/C.sol", []string{"src/日/C.sol"}},
		// a class is one byte of the letters in it
		{"src/f[ü]r/**", nil},
		{"src/f[ü][ü]r/**", []string{"src/für/A.sol"}},
		{"src/[ü].sol", nil},
		{"src/[à-ü].sol", nil},
		{"src/f[!u]r/**", nil},
		{"src/f[!u][!u]r/**", []string{"src/für/A.sol"}},
	} {
		f, err := newFilePattern(c.pattern)
		require.NoError(t, err, c.pattern)
		var got []string
		for _, p := range files {
			if f.matches(p) {
				got = append(got, p)
			}
		}
		require.Equal(t, c.want, got, c.pattern)
	}
}
