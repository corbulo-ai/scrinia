package gql_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// routeRow is a route as an answer lists it.
type routeRow struct {
	Method, Path, Place string
	Handler             *struct{ Name, Place string }
	Middleware          []struct{ Name, Place string }
	MiddlewareComplete  bool
	MiddlewareOpen      []string
}

const routeQuery = `{ routes { total complete rows(first: 200) { method path place handler { name place } middleware { name place } middlewareComplete middlewareOpen } } }`

// TestGrapeRoutes: each endpoint of a Grape API is a route at its whole path, answered by its block, behind the before
// blocks that stand before it in its scope and those of the class it is mounted in.
func TestGrapeRoutes(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"items.rb": `class Items < Grape::API::Instance
  before { authenticate! }
  helpers do
    def item = Item.find(params[:id])
  end
  resource :projects do
    params { requires :id, type: String }
    namespace ':id' do
      get('items') { Item.all }
      before { authorize!(:create) }
      post 'items' do
        Item.create!(name: params[:name])
      end
    end
    get(':id') { item }
  end
end
`,
		"root.rb": `module Shared
  def authenticate! = error!('401', 401)
  def authorize!(what) = error!('403', 403)
end
class Root < Grape::API::Instance
  prefix :api
  version 'v4'
  helpers Shared
  mount Items
  %w[one two].each do |kind|
    get("#{kind.pluralize}/all") { kind }
  end
  get(path_of(:x)) { 1 }
  after { log }
end
`,
	})
	require.Empty(t, h.Failed)
	var got struct{ Routes gqlRows[routeRow] }
	askGQL(t.Context(), t, h.Reader, newSession(t), routeQuery, &got)
	rs := routesByPlace(got.Routes.Rows)
	require.Equal(t, map[string]string{
		"items.rb:9 Get /api/v4/projects/:id/items":   "#<Endpoint:Items>.GET /projects/:id/items < before items.rb:2",
		"items.rb:11 Post /api/v4/projects/:id/items": "#<Endpoint:Items>.POST /projects/:id/items < before items.rb:2, before 2 items.rb:10",
		"items.rb:15 Get /api/v4/projects/:id":        "#<Endpoint:Items>.GET /projects/:id < before items.rb:2",
		"root.rb:11 Get /api/v4/ones/all":             "#<Endpoint:Root>.GET /ones/all <",
		"root.rb:11 Get /api/v4/twos/all":             "#<Endpoint:Root>.GET /ones/all <",
		"root.rb:13 Get <dynamic>":                    "#<Endpoint:Root>.GET ? <", // its path is computed
	}, rs)
	calls := callsOf(t, h, "")
	require.Contains(t, calls["#<Endpoint:Items>.before"], "Shared.authenticate!", "a helper of the class that mounts it")
	require.Contains(t, calls["#<Endpoint:Items>.before 2"], "Shared.authorize!")
	require.Contains(t, calls["#<Endpoint:Items>.GET /projects/:id"], "#<Helpers:Items>.item")
	require.Contains(t, calls["#<Endpoint:Items>.POST /projects/:id/items"], "Grape::Endpoint.params")
}

// routesByPlace are routes as text, by place, method and path: the handler < what runs before it, in order (...: more may).
func routesByPlace(rows []routeRow) map[string]string {
	out := map[string]string{}
	for _, r := range rows {
		v := "?"
		if r.Handler != nil {
			v = strings.TrimPrefix(r.Handler.Name, "ruby/program.")
		}
		var before []string
		for _, m := range r.Middleware {
			before = append(before, m.Name[strings.LastIndex(m.Name, ".")+1:]+" "+m.Place)
		}
		if !r.MiddlewareComplete {
			before = append(before, "...")
		}
		out[r.Place+" "+r.Method+" "+r.Path] = strings.TrimSpace(v + " < " + strings.Join(before, ", "))
	}
	return out
}

// callsOf are the names of what each function of the files under in calls, Ruby's package left out.
func callsOf(t *testing.T, h *heldfixture.Held, in string) map[string][]string {
	t.Helper()
	var ops struct {
		Ops gqlRows[struct {
			Owner  struct{ Name string }
			Callee []struct{ Name string }
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), fmt.Sprintf(`{ ops(op: [Call, OpaqueCall], in: %q) { total rows(first: 500) { owner { name } callee { name } } } }`, in), &ops)
	short := func(s string) string { return strings.TrimPrefix(strings.TrimPrefix(s, "ruby/program."), "ruby.") }
	out := map[string][]string{}
	for _, o := range ops.Ops.Rows {
		for _, c := range o.Callee {
			out[short(o.Owner.Name)] = append(out[short(o.Owner.Name)], short(c.Name))
		}
	}
	return out
}
