package registry

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// What the assembled rules of functions that hold values say of a panic, each compared with the library's source. One
// that a program meets with ordinary values is a statement of the rule: a key that cannot be hashed, a pool's New, a
// future set twice. One that takes a nil receiver or the like is said in words, with the line, and the call is not
// marked: a mark on every atomic load would say nothing.
func TestWhatLibraryRulesSayOfAPanic(t *testing.T) {
	c, err := Catalogue()
	require.NoError(t, err)
	summary := func(callee catalog.Callee) *catalog.Summary {
		for _, e := range c.Lookup(callee) {
			if e.Summary != nil {
				return e.Summary
			}
		}
		t.Fatalf("no summary of %s", callee)
		return nil
	}
	for _, callee := range []catalog.Callee{
		catalog.M("sync", "Map", "Load"), catalog.M("sync", "Map", "Store"), catalog.M("sync", "Map", "LoadOrStore"),
		catalog.M("sync", "Map", "LoadAndDelete"), catalog.M("sync", "Map", "Swap"), catalog.M("sync", "Map", "Delete"),
		catalog.M("sync", "Pool", "Get"), catalog.M("sync/atomic", "Value", "Store"),
		catalog.M("go.temporal.io/sdk/internal", "Settable", "Set"), catalog.Fn("go.temporal.io/sdk/workflow", "NewFuture"),
	} {
		require.True(t, summary(callee).Panics, callee.String())
	}
	cited := regexp.MustCompile(`\.(go|rs):\d+|type\.go and value\.go`)
	for _, callee := range []catalog.Callee{
		catalog.M("container/list", "List", "Front"), catalog.M("container/list", "List", "InsertBefore"), catalog.M("container/list", "List", "Remove"),
		catalog.M("container/list", "Element", "Next"), catalog.M("container/list", "List", "PushBack"),
		catalog.M("container/ring", "Ring", "Next"), catalog.M("container/ring", "Ring", "Prev"), catalog.M("container/ring", "Ring", "Move"),
		catalog.M("sync", "Pool", "Put"), catalog.M("sync/atomic", "Int64", "Load"), catalog.M("sync/atomic", "Value", "Load"),
		catalog.Fn("context", "Cause"),
	} {
		s := summary(callee)
		require.False(t, s.Panics, callee.String())
		require.Regexp(t, cited, s.PanicsOnly, callee.String())
	}
}
