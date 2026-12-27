package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A generator's call runs nothing; an async callable's does (it runs eagerly up to its first await), and so does
// every other callable.
func TestLazyCall(t *testing.T) {
	require.True(t, LazyCall(DeclGenerator))
	require.True(t, LazyCall(DeclGenerator|DeclAsync))
	require.False(t, LazyCall(DeclAsync))
	require.False(t, LazyCall(0))
	require.False(t, LazyCall(DeclExported))
}
