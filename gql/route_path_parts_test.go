package gql_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// routePaths are the paths of all routes of h by the line they are registered on, and whether the list is complete.
func routePaths(t *testing.T, h *heldfixture.Held) map[string]string {
	t.Helper()
	require.Empty(t, h.Failed)
	var v struct {
		Routes struct {
			Rows []struct {
				Place, Path, Method string
			} `json:"rows"`
		} `json:"routes"`
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ routes { rows(first: 1000) { place path method } } }`, &v)
	out := map[string]string{}
	for _, r := range v.Routes.Rows {
		out[r.Place] = r.Method + " " + r.Path
	}
	return out
}

// A route whose path is put together where it is registered is told with the parts that are constant there; what is not is
// "<dynamic>" in its place. A path of no constant part is "<dynamic>" alone.
func TestRoutePathsOfParts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		files map[string]string
		want  map[string]string
	}{
		{"go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import (
	"fmt"
	"net/http"
)

type Options struct{ Base string }

func h(w http.ResponseWriter, r *http.Request) {}

func Register(mux *http.ServeMux, o Options, name string) {
	mux.HandleFunc(o.Base+"/api/one", h)
	mux.HandleFunc("GET "+o.Base+"/api/two", h)
	mux.HandleFunc("/api/"+name+"/three", h)
	four := o.Base + "/api"
	mux.HandleFunc(four+"/four", h)
	mux.HandleFunc(fmt.Sprintf("%s/api/%s/five", o.Base, name), h)
	mux.HandleFunc(o.Base+name, h)
	mux.HandleFunc("/six", h)
}
`}, map[string]string{
			"m.go:13": "Any <dynamic>/api/one", "m.go:14": "Get <dynamic>/api/two", "m.go:15": "Any /api/<dynamic>/three",
			"m.go:17": "Any <dynamic>/api/four", "m.go:18": "Any <dynamic>/api/<dynamic>/five", "m.go:19": "Any <dynamic>", "m.go:20": "Any /six"}},
		{"typescript", map[string]string{"package.json": `{"name": "m", "dependencies": {"express": "^4.18.0"}}`, "m.ts": `import express from "express";

export function register(base: string, name: string) {
  const app = express();
  app.get(base + "/api/one", (req, res) => { res.send("1"); });
  app.post(` + "`${base}/api/${name}/two`" + `, (req, res) => { res.send("2"); });
  app.get(base, (req, res) => { res.send("3"); });
}
`}, map[string]string{"m.ts:5": "Get <dynamic>/api/one", "m.ts:6": "Post <dynamic>/api/<dynamic>/two", "m.ts:7": "Get <dynamic>"}},
		{"python", map[string]string{"m.py": `from flask import Flask


def register(base, name):
    app = Flask(__name__)

    @app.route(base + "/api/one")
    def one():
        return "1"

    @app.route(f"{base}/api/{name}/two")
    def two():
        return "2"

    return app
`}, map[string]string{"m.py:7": "Get <dynamic>/api/one", "m.py:11": "Get <dynamic>/api/<dynamic>/two"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, c.want, routePaths(t, heldfixture.Hold(t, c.files)))
		})
	}
}
