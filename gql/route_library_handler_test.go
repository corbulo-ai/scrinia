package gql_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// A route served by a function a library makes has no handler in the repository. The route says where the value comes from: the
// library's call, whose code reads the request; the graph holds no operation of it. A handler of the repository comes from itself.
func TestRouteHandlerMadeByALibrary(t *testing.T) {
	t.Parallel()
	libs, req, sum := goLibrary("example.com/lib", `package lib

import (
	"io"
	"net/http"
)

type Server struct{ limit int64 }

func (s *Server) Attach() (http.HandlerFunc, error) { return s.serve, nil }

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	w.Write(b)
}
`)
	h := heldfixture.HoldLibraries(t, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.22\n\n" + req, "go.sum": sum,
		"main.go": `package main

import (
	"net/http"

	"example.com/lib"
)

func own(w http.ResponseWriter, r *http.Request) {}

func main() {
	s := &lib.Server{}
	handler, err := s.Attach()
	if err != nil {
		panic(err)
	}
	http.HandleFunc("/lib", handler)
	http.HandleFunc("/own", own)
	http.ListenAndServe(":8080", nil)
}
`}, libs)
	require.Empty(t, h.Failed)
	var v struct {
		Routes struct {
			Rows []struct {
				Path           *string
				Handler        *struct{ Name string }
				HandlerOrigins *struct {
					Rows []struct {
						Path *struct {
							Rows []struct{ Place string }
						}
					}
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ routes { rows(first: 100) { path handler { name } handlerOrigins { rows { path { rows { place } } } } } } }`, &v)
	seen := 0
	for _, r := range v.Routes.Rows {
		switch {
		case r.Path == nil:
		case *r.Path == "/lib":
			seen++
			require.Nil(t, r.Handler)
			require.NotNil(t, r.HandlerOrigins)
			require.Len(t, r.HandlerOrigins.Rows, 1)
			var places []string
			for _, p := range r.HandlerOrigins.Rows[0].Path.Rows {
				places = append(places, p.Place)
			}
			require.Contains(t, places, "main.go:13", "the library's call that made the handler")
		case *r.Path == "/own":
			seen++
			require.NotNil(t, r.Handler)
			require.Equal(t, "example.com/app.own", r.Handler.Name)
		}
	}
	require.Equal(t, 2, seen)
}
