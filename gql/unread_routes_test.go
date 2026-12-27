package gql_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestRoutes_unreadFrameworkIsAGap: a program registering its routes with a framework no rule reads has none in the
// list, and the list says it is not complete and which file to read; beside it, a program of net/http alone is listed
// and complete. The prefix the question gives holds for the gap too.
func TestRoutes_unreadFrameworkIsAGap(t *testing.T) {
	read := map[string]string{
		"go.mod":     "module example.com/m\n\ngo 1.22\n",
		"api/api.go": "package api\n\nimport \"net/http\"\n\nfunc get(w http.ResponseWriter, r *http.Request) {}\n\nfunc Set() { http.HandleFunc(\"GET /a\", get) }\n",
	}
	ask := func(files map[string]string, doc string) string {
		t.Helper()
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Pin: pinnedUnder(t, files, nil), Session: sess}, doc, gql.JSON)
		require.NoError(t, err, out)
		return out
	}
	const all = `{ routes { total complete gaps { kind reason read } } entries(kind: [HTTPRoute]) { total complete } }`
	require.JSONEq(t, `{"data":{"routes":{"total":1,"complete":true,"gaps":[]},"entries":{"total":1,"complete":true}}}`, ask(read, all))

	unread := map[string]string{"web/app.ts": "import { Hono } from \"hono\";\nconst app = new Hono();\napp.get(\"/b\", (c) => c.text(\"b\"));\n"}
	for p, c := range read {
		unread[p] = c
	}
	require.JSONEq(t, `{"data":{"routes":{"total":1,"complete":false,"gaps":[{"kind":"no_rule","reason":"NotBuilt",`+
		`"read":"no rule reads the routes of the web framework used here: read web/app.ts"}]},"entries":{"total":1,"complete":false}}}`, ask(unread, all))
	require.JSONEq(t, `{"data":{"routes":{"total":1,"complete":true}}}`, ask(unread, `{ routes(in: "api/") { total complete } }`))
	const handler = `{ function(name: "api.get") { function { routes { total complete } } } }`
	require.JSONEq(t, `{"data":{"function":{"function":{"routes":{"total":1,"complete":true}}}}}`, ask(read, handler))
	require.JSONEq(t, `{"data":{"function":{"function":{"routes":{"total":1,"complete":false}}}}}`, ask(unread, handler))
}
