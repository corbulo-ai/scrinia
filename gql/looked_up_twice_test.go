package gql_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// twiceIn are the rows of lookedUpTwice for a program, each as "line [names] in front N: line [names]; …", and how many lookups are in none.
func twiceIn(t *testing.T, language string, files map[string]string) (rows []string, same int) {
	t.Helper()
	type keyed struct {
		At     struct{ Place string }
		Keys   []struct{ Name string }
		Either bool
	}
	var got struct {
		LookedUpTwice struct {
			Complete  bool
			SameNames int
			Rows      []struct {
				First         keyed
				Others        []keyed
				RoutesInFront int
				RouteCount    int
			}
		}
	}
	askGQL(t.Context(), t, languageReader(t, language, files), newSession(t), `{ lookedUpTwice { complete sameNames rows {
		first { at { place } keys { name } either } others { at { place } keys { name } either } routesInFront routeCount } } }`, &got)
	require.False(t, got.LookedUpTwice.Complete, "a lookup may be missing: the list is never said to be all")
	told := func(k keyed) string {
		var names []string
		for _, n := range k.Keys {
			names = append(names, n.Name)
		}
		join := " "
		if k.Either {
			join = "|"
		}
		return fmt.Sprintf("%s [%s]", strings.TrimSpace(lineOf(t, files, k.At.Place)), strings.Join(names, join))
	}
	for _, r := range got.LookedUpTwice.Rows {
		var others []string
		for _, o := range r.Others {
			others = append(others, told(o))
		}
		rows = append(rows, fmt.Sprintf("%s in front %d of %d: %s", told(r.First), r.RoutesInFront, r.RouteCount, strings.Join(others, "; ")))
	}
	return rows, got.LookedUpTwice.SameNames
}

// TestLookedUpTwice: a check that looks an object up by one name of the request, and an action that looks one of the same kind up by another.
func TestLookedUpTwice(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		language string
		files    map[string]string
		rows     []string
		same     int
	}{
		// the module of the helpers is also included by a class of the API itself, as no code ever runs with an instance of it
		"grape: the check takes the first of two names": {"ruby", map[string]string{
			"Gemfile":      "source 'https://rubygems.org'\ngem 'grape'\ngem 'activerecord'\n",
			"Gemfile.lock": "GEM\n  remote: https://rubygems.org/\n  specs:\n    activerecord (7.1.3)\n    grape (2.0.0)\n\nPLATFORMS\n  ruby\n\nDEPENDENCIES\n  activerecord\n  grape\n",
			"api.rb": `class Project < ActiveRecord::Base
end
module Helpers
  def find_project(id)
    Project.find_by_id(id)
  end

  def user_project
    @project ||= find_project(params[:id])
  end

  def boundary
    find_project(params[:project_id] || params[:id])
  end
end
class Members < Grape::API
  include Helpers
end
class Files < Grape::API
  helpers Helpers
  before { authorize!(boundary) }
  get ":id/file" do
    user_project.file
  end
end
`}, []string{"find_project(params[:project_id] || params[:id]) [id|project_id] in front 1 of 1: @project ||= find_project(params[:id]) [id]"}, 0},
		"grape: the check takes a name that it is given, or one of two": {"ruby", map[string]string{
			"Gemfile":      "source 'https://rubygems.org'\ngem 'grape'\n",
			"Gemfile.lock": "GEM\n  remote: https://rubygems.org/\n  specs:\n    grape (2.0.0)\n\nPLATFORMS\n  ruby\n\nDEPENDENCIES\n  grape\n",
			"api.rb": `module Helpers
  def find_group(id)
    Groups.named(id)
  end

  def boundary(name = nil)
    group = find_group(name ? params[name] : (params[:group_id] || params[:id]))
    group if group
  end
end
class Files < Grape::API
  helpers Helpers
  before { authorize!(boundary) }
  get ":id/file" do
    find_group(params[:id]).file
  end
end
`}, []string{"group = find_group(name ? params[name] : (params[:group_id] || params[:id])) [?|group_id|id] in front 1 of 1: find_group(params[:id]).file [id]"}, 0},
		"express: a check in front asks for another object": {"typescript", map[string]string{
			"package.json": `{"name":"m","dependencies":{"express":"^4.18.0"}}`, "m.ts": `import express from "express";
function findProject(id: unknown) { return { id }; }
const app = express();
function member(req: express.Request, res: express.Response, next: express.NextFunction) {
  if (!findProject(req.query.project)) { res.end(); return; }
  next();
}
app.delete("/projects/:id", member, (req, res) => {
  res.json(findProject(req.params.id));
});
app.get("/projects/:id", (req, res) => {
  res.json(findProject(req.params.id));
});
`}, []string{"if (!findProject(req.query.project)) { res.end(); return; } [project] in front 1 of 1: res.json(findProject(req.params.id)); [id]"}, 1},
		"express: the check and the action ask by one name": {"typescript", map[string]string{
			"package.json": `{"name":"m","dependencies":{"express":"^4.18.0"}}`, "m.ts": `import express from "express";
function findProject(id: unknown) { return { id }; }
const app = express();
function member(req: express.Request, res: express.Response, next: express.NextFunction) {
  if (!findProject(req.params.id)) { res.end(); return; }
  next();
}
app.delete("/projects/:id", member, (req, res) => {
  res.json(findProject(req.params.id));
});
`}, nil, 2},
		"express: a get of a store is no read of the request": {"typescript", map[string]string{
			"package.json": `{"name":"m","dependencies":{"express":"^4.18.0"}}`, "m.ts": `import express from "express";
class Projects { rows: Record<string, object> = {}; get(id: string) { return this.rows[id]; } }
const projects = new Projects();
const app = express();
app.delete("/projects/:id", (req, res) => {
  if (!projects.get(req.body.project)) { res.end(); return; }
  res.json(projects.get(req.params.id));
});
`}, []string{"if (!projects.get(req.body.project)) { res.end(); return; } [project] in front 0 of 1: res.json(projects.get(req.params.id)); [id]"}, 0},
		"express: one name in two parts of the request": {"typescript", map[string]string{
			"package.json": `{"name":"m","dependencies":{"express":"^4.18.0"}}`, "m.ts": `import express from "express";
function findOrg(id: unknown) { return { id }; }
const app = express();
function member(req: express.Request, res: express.Response, next: express.NextFunction) {
  if (!findOrg(req.body.org || req.query.org)) { res.end(); return; }
  next();
}
app.post("/cancel", member, (req, res) => {
  res.json(findOrg(req.body.org));
});
app.post("/rename", (req, res) => {
  if (!findOrg(req.query.org)) { res.end(); return; }
  res.json(findOrg(req.body.org));
});
`}, []string{
			"if (!findOrg(req.body.org || req.query.org)) { res.end(); return; } [org|org] in front 1 of 1: res.json(findOrg(req.body.org)); [org]",
			"if (!findOrg(req.query.org)) { res.end(); return; } [org] in front 0 of 1: res.json(findOrg(req.body.org)); [org]"}, 0},
		"express: one of two calls by one name also narrows by another": {"typescript", map[string]string{
			"package.json": `{"name":"m","dependencies":{"express":"^4.18.0"}}`, "m.ts": `import express from "express";
function findRuns(id: unknown, since?: unknown) { return { id, since }; }
const app = express();
app.get("/projects/:id", (req, res) => {
  findRuns(req.params.id);
  res.json(findRuns(req.params.id, req.query.since));
});
`}, nil, 2},
		"a function that answers a request by its form": {"typescript", map[string]string{"package.json": `{"name":"m"}`, "m.ts": `declare const procedure: any;
function findProject(id: unknown) { return { id }; }
export const remove = procedure.mutation(async ({ input, ctx }: any) => {
  if (!findProject(input.projectId)) return;
  return findProject(input.target);
});
`}, []string{"if (!findProject(input.projectId)) return; [projectId] in front 0 of 1: return findProject(input.target); [target]"}, 0},
		"net/http": {"go", map[string]string{"go.mod": "module m\n\ngo 1.25\n", "m.go": `package m

import "net/http"

func findProject(id string) *string { return &id }

func serve(w http.ResponseWriter, r *http.Request) {
	if findProject(r.URL.Query().Get("project")) == nil {
		return
	}
	findProject(r.PathValue("id"))
}

func main() { http.HandleFunc("DELETE /projects/{id}", serve) }
`}, []string{`if findProject(r.URL.Query().Get("project")) == nil { [project] in front 0 of 1: findProject(r.PathValue("id")) [id]`}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rows, same := twiceIn(t, tt.language, tt.files)
			require.Equal(t, tt.rows, rows)
			require.Equal(t, tt.same, same)
		})
	}
}
