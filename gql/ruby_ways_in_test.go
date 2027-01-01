package gql_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql/recipes"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRecipe_waysIn: of the ways in to one act, a page, an API, a mutation and a job, the ones that never ask for the right
// are told from the others, and a check in a filter stands in front of its action.
func TestRecipe_waysIn(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"config/routes.rb": "Rails.application.routes.draw do\n  post \"runs\", to: \"runs#create\"\n  mount Api, at: \"api\"\nend\n",
		"act.rb":           "class StartRun\n  def execute(x) = x\nend\nclass Right\n  def self.allowed!(what) = raise(\"no\")\nend\n",
		"runs.rb": `class RunsController < ActionController::Base
  before_action :may_start
  def create = StartRun.new.execute(params[:x])
  def may_start = Right.allowed!(:start)
end
`,
		"api.rb": `class Api < Grape::API
  post(:checked) do
    Right.allowed!(:start)
    StartRun.new.execute(params[:x])
  end
  post(:open) { StartRun.new.execute(params[:x]) }
end
`,
		"graphql.rb": `class Start < GraphQL::Schema::Mutation
  def authorized?(x:) = Right.allowed!(:start)
  def resolve(x:) = StartRun.new.execute(x)
end
class MutationType < GraphQL::Schema::Object
  field :start, mutation: Start
end
`,
		"job.rb": "class StartJob\n  include Sidekiq::Job\n  def perform(x) = StartRun.new.execute(x)\nend\n",
	})
	require.Empty(t, h.Failed)
	found, err := recipes.Find("ways-in")
	require.NoError(t, err)
	require.Equal(t, "ways-in", found[0].Name)
	doc := strings.NewReplacer("store.Remove", "StartRun.execute", "os.Getenv", "allowed!").Replace(found[0].Text)
	var got struct {
		Function struct {
			Function struct {
				Routes            gqlRows[routeRow]
				TransitiveCallers struct {
					Rows []struct {
						Name  string
						Entry []string
					}
					Cohorts []struct {
						Key  string
						Rows []struct{ Name string }
					}
				}
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), doc, &got)
	f := got.Function.Function
	require.Equal(t, map[string]string{
		"config/routes.rb:2 Post /runs": "RunsController.create < may_start runs.rb:4",
		"api.rb:2 Post /api/checked":    "#<Endpoint:Api>.POST /checked <",
		"api.rb:6 Post /api/open":       "#<Endpoint:Api>.POST /open <",
	}, routesByPlace(f.Routes.Rows))
	entries := map[string]string{}
	for _, r := range f.TransitiveCallers.Rows {
		entries[strings.TrimPrefix(r.Name, "ruby/program.")] = strings.Join(r.Entry, " ")
	}
	require.Equal(t, "Exported Registered", entries["Start.field Mutation.start"])
	require.Equal(t, "Exported Registered", entries["StartJob.perform"])
	cohort := map[string]string{}
	for _, c := range f.TransitiveCallers.Cohorts {
		for _, r := range c.Rows {
			cohort[strings.TrimPrefix(r.Name, "ruby/program.")] = c.Key
		}
	}
	require.Equal(t, "reached", cohort["#<Endpoint:Api>.POST /checked"])
	require.NotEqual(t, "reached", cohort["#<Endpoint:Api>.POST /open"])
	require.Equal(t, "reached", cohort["Start.field Mutation.start"])
	require.NotEqual(t, "reached", cohort["StartJob.perform"])
	require.NotEqual(t, "reached", cohort["RunsController.create"], "its filter asks, which is in front of it")
}
