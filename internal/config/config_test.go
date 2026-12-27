package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func valid() Config {
	return Config{Checkout: "/src/repo", Out: "/runs/r1", Cache: "/cache", Scratch: "/scratch", Project: "p",
		Repository: "r", Commit: "abc", Claim: 1 << 30, Width: 4, CacheBound: 1 << 30, ScratchBound: 1 << 30,
		Store: "/store", Retain: 3}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"valid", func(*Config) {}, ""},
		{"missing checkout", func(c *Config) { c.Checkout = "" }, "checkout is required"},
		{"relative out", func(c *Config) { c.Out = "runs" }, "absolute"},
		{"unclean cache", func(c *Config) { c.Cache = "/cache/../c" }, "clean"},
		{"out inside checkout", func(c *Config) { c.Out = "/src/repo/out" }, "checkout and out"},
		{"claim below minimum", func(c *Config) { c.Claim = 10 }, "below the smallest"},
		{"no width", func(c *Config) { c.Width = 0 }, "width 0"},
		{"commit with slash", func(c *Config) { c.Commit = "a/b" }, "separators"},
		{"no bounds", func(c *Config) { c.CacheBound = 0 }, "cache-bound"},
		{"missing store", func(c *Config) { c.Store = "" }, "store is required"},
		{"store inside cache", func(c *Config) { c.Store = "/cache/s" }, "cache and store"},
		{"no retention", func(c *Config) { c.Retain = 0 }, "at least one generation"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := valid()
			tt.mutate(&c)
			err := c.Validate(1 << 20)
			if tt.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestDerivedPaths(t *testing.T) {
	c := valid()
	require.Equal(t, "p/r/abc", c.RunID())
	require.Equal(t, "/cache/p", c.ProjectCache())
	require.Equal(t, "/scratch/p_r_abc", c.RunScratch())
}
