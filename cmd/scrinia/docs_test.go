package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql/recipes"
	"github.com/corbulo-ai/scrinia/internal/local"
)

// TestDocumentedQuestions: every question the documentation shows is answered on the examples it is said to run on, and so is every recipe.
func TestDocumentedQuestions(t *testing.T) {
	t.Setenv(local.EnvHome, t.TempDir())
	root := filepath.Join("..", "..")
	api, web := filepath.Join(root, "examples", "shop-api"), filepath.Join(root, "examples", "shop-web")
	for _, args := range [][]string{with("index", api), with("index", "-as", "shop", api, web)} {
		_, errs, code := scrinia(t, args...)
		require.Equal(t, exitOK, code, errs)
	}
	block := regexp.MustCompile("(?s)```graphql\n(.*?)```")
	command := regexp.MustCompile(`(?m)^\$ scrinia ask (?:-in (\S+) )?(?:-json )?'([^']+)'`)
	asked := 0
	for _, doc := range []string{"README.md", "docs/manual.md", "docs/graphql.md", "docs/agents.md"} {
		b, err := os.ReadFile(filepath.Join(root, doc))
		require.NoError(t, err)
		ask := func(in, question string) {
			asked++
			out, errs, code := scrinia(t, with("ask", "-in", in, question)...)
			require.Equal(t, exitOK, code, "%s: %s\n%s%s", doc, question, out, errs)
		}
		for _, m := range block.FindAllStringSubmatch(string(b), -1) {
			ask("shop-api", m[1])
		}
		for _, m := range command.FindAllStringSubmatch(string(b), -1) {
			in := m[1]
			if in == "" {
				in = "shop-api"
			}
			ask(in, m[2])
		}
	}
	require.Greater(t, asked, 15, "the documentation's questions were found")
	all, err := recipes.All()
	require.NoError(t, err)
	for _, r := range all {
		out, errs, code := scrinia(t, with("ask", "-in", "shop-api", r.Text)...)
		require.Equal(t, exitOK, code, "%s\n%s%s", r.Name, out, errs)
		require.NotContains(t, out, "\nerror: ", r.Name)
	}
}
