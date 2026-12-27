package main

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuiltVersion(t *testing.T) {
	commit := []debug.BuildSetting{{Key: "vcs.revision", Value: "abc123"}}
	for name, c := range map[string]struct {
		info *debug.BuildInfo
		want string
	}{
		"installed at a version": {&debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}}, "v0.1.0"},
		"built in a checkout":    {&debug.BuildInfo{Main: debug.Module{Version: "(devel)"}, Settings: commit}, "development build abc123"},
		"without a commit":       {&debug.BuildInfo{}, "development build"},
		"without build facts":    {nil, "development build"},
	} {
		t.Run(name, func(t *testing.T) { require.Equal(t, c.want, builtVersion(c.info)) })
	}
}
