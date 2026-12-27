package gql_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/gql/recipes"
)

// TestMissingLimitsRecipe: of three packages that use the network, the recipe leaves over the one that sets no limit, not
// the one with a limit on its client nor the one with a limit on its context.
func TestMissingLimitsRecipe(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.22\n",
		"client/client.go": `package client

import (
	"net/http"
	"time"
)

func Get(u string) (*http.Response, error) {
	c := &http.Client{}
	c.Timeout = 5 * time.Second
	return c.Get(u)
}
`,
		"ctx/ctx.go": `package ctx

import (
	"context"
	"net/http"
	"time"
)

func Get(u string) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	return http.DefaultClient.Do(r)
}
`,
		"none/none.go": `package none

import "net/http"

func Get(u string) (*http.Response, error) {
	c := &http.Client{}
	return c.Get(u)
}
`,
	})
	found, err := recipes.Find("missing-limits")
	require.NoError(t, err)
	require.Len(t, found, 1)
	out, _ := answered(t, pin, found[0].Text, gql.JSON)
	var a struct {
		Data map[string]struct {
			Groups []struct {
				Key string `json:"key"`
			} `json:"groups"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &a), out)
	packages := func(list string) []string {
		var names []string
		for _, g := range a.Data[list].Groups {
			name, _, _ := strings.Cut(g.Key, " ")
			names = append(names, name)
		}
		slices.Sort(names)
		return names
	}
	require.Equal(t, []string{"example.com/m/client", "example.com/m/ctx", "example.com/m/none"}, packages("network"), out)
	require.Equal(t, []string{"example.com/m/client"}, packages("clients"), out)
	require.Equal(t, []string{"example.com/m/ctx"}, packages("contexts"), out)
}
