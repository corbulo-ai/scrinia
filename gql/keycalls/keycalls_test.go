package keycalls_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/gql/keycalls"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

const program = `package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"os"
)

func sign() []byte { return hmac.New(sha256.New, []byte(os.Getenv("SEAL_WORDS"))).Sum(nil) }

func main() { fmt.Println(os.Getenv("GREETING_WORDS"), sign()) }
`

const compose = `services:
  app:
    build: .
    environment:
      SEAL_WORDS: correct-horse-battery
      GREETING_WORDS: plain-words-stay
`

// TestTable: the value a file gives a variable that ends as a key of a call is left out of an answer though neither its name nor its
// form says so, the value of a variable that is no key is shown, and a question for a role this table does not have is refused in its own
// field while the rest of the document is answered.
func TestTable(t *testing.T) {
	t.Parallel()
	reader := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "main.go": program, "docker-compose.yml": compose, "Dockerfile": "FROM golang:1.22\nCOPY . .\nRUN go build -o /app .\nCMD [\"/app\"]\n"}).Reader
	table, err := keycalls.Table()
	require.NoError(t, err)
	ask := func(doc string) string {
		session, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Reader: reader, Session: session, CallRoles: table}, doc, gql.JSON)
		require.NoError(t, err)
		return out
	}

	settings := ask(`{ ops(effect: [EnvRead]) { rows { origins { rows { config { key values { value } } } } } } }`)
	require.Contains(t, settings, `"key":"SEAL_WORDS"`)
	require.NotContains(t, settings, "correct-horse-battery")
	require.Contains(t, settings, "plain-words-stay")

	roles := ask(`{ ops(callRole: [sink]) { total } functions { total } }`)
	require.Contains(t, roles, "no table of call roles")
	require.Contains(t, roles, `"functions":{"total":`)
}
