package codeversion

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Comments and white space do not change a code version; code does, and comment markers inside literals are code.
func TestStripComments(t *testing.T) {
	a := "package p\n\n// f does nothing.\nfunc f() { /* x */ g(\"// not a comment\", '/') }\n"
	b := "package p\nfunc f() {\n\tg(\"// not a comment\", '/')\n}\n"
	require.Equal(t, stripComments(b), stripComments(a))
	require.NotEqual(t, stripComments(b), stripComments("package p\nfunc f() { h() }\n"))
	require.Contains(t, stripComments("x := `/* raw */`"), "`/* raw */`")
}
