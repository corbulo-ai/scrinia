package solidity

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestArithmetic: what version ranges decide of arithmetic, from npm semver's rules as solc applies them (each
// range's acceptance checked offline with solc 0.6.12, 0.7.6, 0.8.19 and 0.8.24): checked when every admitted
// release is >= 0.8.0, wrapping when every one is below, mixed otherwise; several pragmas must all hold.
func TestArithmetic(t *testing.T) {
	tests := []struct {
		ranges []string
		want   arith
	}{
		{nil, arithUnstated},
		{[]string{"^0.8.20"}, arithChecked},
		{[]string{"^0.7.6"}, arithWrapping},
		{[]string{">=0.6.2 <0.9.0"}, arithMixed},
		{[]string{"0.8.0"}, arithChecked},
		{[]string{"=0.7.6"}, arithWrapping},
		{[]string{"<=0.8.0"}, arithMixed},
		{[]string{">0.7.6"}, arithChecked}, // no 0.7 release after 0.7.6
		{[]string{"~0.7.0"}, arithWrapping},
		{[]string{"0.7.0 - 0.7.6"}, arithWrapping},
		{[]string{"0.7.0 - 0.8"}, arithMixed},
		{[]string{"^0.8.0 || ^0.7.0"}, arithMixed},
		{[]string{"0.8.x"}, arithChecked},
		{[]string{"*"}, arithMixed},
		{[]string{">= 0.8.0"}, arithChecked},
		{[]string{"^0.8.0 <0.8.5"}, arithChecked},
		{[]string{">=0.8.0 <0.8.0"}, arithEmpty},
		{[]string{"^0.8.0", ">=0.7.0"}, arithChecked},
		{[]string{"^0.7.0", ">=0.8.0"}, arithEmpty},
		{[]string{"^0.8.x.y"}, arithUnread},
	}
	for _, tt := range tests {
		got, err := classify(tt.ranges)
		require.Equal(t, tt.want == arithUnread, err != nil, "%q: %v", tt.ranges, err)
		require.Equal(t, arithNames[tt.want], arithNames[got], "%q", tt.ranges)
	}
}

// TestHeader: the names a file declares at top level (what import resolution needs), a file-level using … global,
// the import forms solc refuses recorded unread, and a syntax gap counted on its row; the version pragma's range
// as written, with whitespace normalised.
func TestHeader(t *testing.T) {
	src := `pragma solidity  >=0.6.2   <0.9.0;
import A from "a.sol";
import * from "b.sol";
import "c\\d.sol";
abstract contract K {}
contract C {}
interface I {}
library L {}
struct S { uint x; }
enum E { One }
error Err();
event Ev();
type P is uint;
function f(P) pure {}
uint constant N = 1;
using {f} for P global;
using L for uint;
contract Broken { function g( }
`
	h, err := sharedLanguage(t).readHeader(context.Background(), []byte(src))
	require.NoError(t, err)
	require.Len(t, h.Pragmas, 1)
	require.Equal(t, ">=0.6.2 <0.9.0", h.Pragmas[0].Value)
	require.Equal(t, arithMixed, h.Arith)
	var got []string
	for _, d := range h.Decls {
		got = append(got, declKindNames[d.Kind]+" "+d.Name)
	}
	require.Equal(t, []string{"abstract-contract K", "contract C", "interface I", "library L", "struct S", "enum E",
		"error Err", "event Ev", "value-type P", "function f", "constant N", "contract Broken"}, got)
	require.Len(t, h.Usings, 1)
	require.Equal(t, "P", h.Usings[0].Type)
	require.Empty(t, h.Imports)
	require.Len(t, h.Unread, 3)
	require.NotEmpty(t, h.Gaps)
	require.Equal(t, int64(len(h.Gaps)), h.Rows[rSyntaxGap])
}
