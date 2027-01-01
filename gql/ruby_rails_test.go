package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRailsRoutes: each route of config/routes.rb and of the files it draws is listed at its whole path, answered by the
// controller's action behind its before_action filters.
func TestRailsRoutes(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  namespace :admin do
    resources :items, only: [:index, :create] do
      member { post :retry }
      collection { get :charts }
    end
  end
  get "health", to: "health#show"
  get "search/count" => "health#show"
  devise_for :users
  draw :more
  mount Status, at: "status"
  resource :list, module: :users, controller: :list, only: [:show, :edit]
end
`,
		"config/routes/more.rb": `scope(path: ":project_id", module: :projects) do
  resource :setting, only: :show
  resources :jobs, only: [] do
    get :log
    resources :steps, only: :show, param: :slug
  end
end
`,
		"app/controllers/base.rb": `class ApplicationController < ActionController::Base
  before_action :sign_in!
  before_action :locale, if: :html?
  def sign_in! = redirect_to("/login")
  def locale = 1
end
`,
		"app/controllers/items.rb": `class Admin::ItemsController < ApplicationController
  before_action :check!, only: [:create, :retry]
  skip_before_action :sign_in!, only: :index
  before_action(except: :index) { helper_one }
  after_action :log
  def create = Item.create!(name: params[:name])
  def index = Item.all
  def retry = 1
  def charts = 2
  private
  def check! = (head :forbidden unless current_user.admin?)
  def helper_one = 1
end
class HealthController < ApplicationController
  skip_before_action :sign_in!
  def show = 1
end
class Projects::SettingsController < ApplicationController
  skip_before_action :sign_in!, if: -> { request.format == :json }
  before_action computed(:x)
  def show = 1
end
class Projects::JobsController < ApplicationController
  before_action :authorize_read_job!
  def log = 1
  def method_missing(name, *args) = head(:forbidden)
end
class Projects::StepsController < ApplicationController
  before_action :known, only: names_of(:x)
  def known = 1
  def show = 1
end
class Users::ListController < ApplicationController
  before_action :authenticate_user!, except: :show
  skip_before_action :sign_in!, only: :show, unless: :internal?
  def show = 1
  def edit = 1
end
class Status
  def self.call(env) = [200, {}, []]
end
`,
	})
	require.Empty(t, h.Failed)
	var got struct{ Routes gqlRows[routeRow] }
	askGQL(t.Context(), t, h.Reader, newSession(t), routeQuery, &got)
	const signIn, locale = "sign_in! app/controllers/base.rb:4", "locale if app/controllers/base.rb:3"
	const check, block = "check! app/controllers/items.rb:11", "before_action app/controllers/items.rb:4"
	require.Equal(t, map[string]string{
		"config/routes.rb:3 Get /admin/items":            "Admin::ItemsController.index < " + locale,
		"config/routes.rb:3 Post /admin/items":           "Admin::ItemsController.create < " + signIn + ", " + locale + ", " + check + ", " + block,
		"config/routes.rb:4 Post /admin/items/:id/retry": "Admin::ItemsController.retry < " + signIn + ", " + locale + ", " + check + ", " + block,
		"config/routes.rb:5 Get /admin/items/charts":     "Admin::ItemsController.charts < " + signIn + ", " + locale + ", " + block,
		"config/routes.rb:8 Get /health":                 "HealthController.show < " + locale,
		"config/routes.rb:9 Get /search/count":           "HealthController.show < " + locale,
		"config/routes.rb:10 Any <dynamic>":              "? <", // a library's own routes: not known, and said so
		"config/routes.rb:12 Any /status":                "#<Class:Status>.call <",
		// a skip's only and unless are turned round one by one: never for show, and for the others only if internal?
		"config/routes.rb:13 Get /list":                                     "Users::ListController.show < " + locale,
		"config/routes.rb:13 Get /list/edit":                                "Users::ListController.edit < sign_in! if app/controllers/items.rb:35, " + locale + ", before_action authenticate_user! app/controllers/items.rb:34",
		"config/routes/more.rb:2 Get /:project_id/setting":                  "Projects::SettingsController.show < sign_in! if app/controllers/items.rb:19, " + locale + ", ...",
		"config/routes/more.rb:4 Get /:project_id/jobs/:job_id/log":         "Projects::JobsController.log < " + signIn + ", " + locale + ", before_action authorize_read_job! by method_missing app/controllers/items.rb:24",
		"config/routes/more.rb:5 Get /:project_id/jobs/:job_id/steps/:slug": "Projects::StepsController.show < " + signIn + ", " + locale + ", known app/controllers/items.rb:30, ...",
	}, routesByPlace(got.Routes.Rows))
	calls := callsOf(t, h, "app/")
	require.Contains(t, calls["Projects::SettingsController.sign_in! if"], "ApplicationController.sign_in!")
	require.Contains(t, calls["ApplicationController.locale if"], "ApplicationController.locale")
	require.Equal(t, []string{"Projects::JobsController.method_missing"}, calls["Projects::JobsController.before_action authorize_read_job! by method_missing"])
	require.Contains(t, calls["Admin::ItemsController.before_action"], "Admin::ItemsController.helper_one")
}

// TestRailsMapper: the routes of a file that uses most of the mapper's forms, and what answers each. The expected list is
// what Rails 8.1's own mapper prints for the same two files.
func TestRailsMapper(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  concern(:batch) { post :batch, on: :collection }
  with_options only: [:index], concerns: :batch do
    resources :tags
  end
  resources :photos, path: "pics", param: :slug, except: [:destroy, :new] do
    get :preview
    get "raw", on: :member
    post :index, on: :collection
    resource :cover, only: [:show, :edit], path_names: { edit: "change" }
  end
  resources :posts, :pages, only: :show, module: "blog", shallow: true do
    resources :notes, only: [:index, :destroy]
  end
  get "/@:name/(*any)", to: "photos#show", format: false
  get "blog/archive"
  get "dump/*id", format: true, to: "photos#raw"
  match "both", to: "photos#index", via: [:get, :post]
  root "home#index"
  %i[one two].each { |k| get "/kind/#{k}", to: "photos##{k}" }
  scope "/:locale", controller: :home do
    get :about, as: :about_page
    namespace :deep, path: "d" do
      post "x", action: :make
    end
  end
  unless @twice
    get "once", to: "home#once"
  end
  def shared(name) = get("s/#{name}", to: "home#shared")
  shared "a"
  draw :more
end
`,
		"config/routes/more.rb": `namespace :admin do
  resource :session, only: [:create] do
    post "destroy", action: :destroy
    get :status
  end
end
`,
		"app/controllers/all.rb": `class Admin::SessionsController
  def create = 1
  def destroy = 1
  def status = 1
end
class Blog::NotesController
  def destroy = 1
  def index = 1
end
class Blog::PagesController
  def show = 1
end
class Blog::PostsController
  def show = 1
end
class BlogController
  def archive = 1
end
class CoversController
  def edit = 1
  def show = 1
end
class Deep::HomeController
  def make = 1
end
class HomeController
  def about = 1
  def index = 1
  def once = 1
  def shared = 1
end
class PhotosController
  def create = 1
  def edit = 1
  def index = 1
  def one = 1
  def preview = 1
  def raw = 1
  def show = 1
  def two = 1
  def update = 1
end
class TagsController
  def batch = 1
  def index = 1
end
`,
	})
	require.Empty(t, h.Failed)
	var got struct{ Routes gqlRows[routeRow] }
	askGQL(t.Context(), t, h.Reader, newSession(t), routeQuery, &got)
	var rs []string
	for _, r := range got.Routes.Rows {
		require.NotNil(t, r.Handler, "%s %s %s", r.Place, r.Method, r.Path)
		rs = append(rs, r.Method+" "+r.Path+" "+strings.TrimPrefix(r.Handler.Name, "ruby/program."))
	}
	slices.Sort(rs)
	require.Equal(t, `Delete /notes/:id Blog::NotesController.destroy
Get / HomeController.index
Get /:locale/about HomeController.about
Get /@:name(/*any) PhotosController.show
Get /admin/session/status Admin::SessionsController.status
Get /blog/archive BlogController.archive
Get /both PhotosController.index
Get /dump/*id.:format PhotosController.raw
Get /kind/one PhotosController.one
Get /kind/two PhotosController.two
Get /once HomeController.once
Get /pages/:id Blog::PagesController.show
Get /pages/:page_id/notes Blog::NotesController.index
Get /pics PhotosController.index
Get /pics/:photo_slug/cover CoversController.show
Get /pics/:photo_slug/cover/change CoversController.edit
Get /pics/:photo_slug/preview PhotosController.preview
Get /pics/:slug PhotosController.show
Get /pics/:slug/edit PhotosController.edit
Get /pics/:slug/raw PhotosController.raw
Get /posts/:id Blog::PostsController.show
Get /posts/:post_id/notes Blog::NotesController.index
Get /s/a HomeController.shared
Get /tags TagsController.index
Patch /pics/:slug PhotosController.update
Post /:locale/d/x Deep::HomeController.make
Post /admin/session Admin::SessionsController.create
Post /admin/session/destroy Admin::SessionsController.destroy
Post /both PhotosController.index
Post /pics PhotosController.create
Post /pics PhotosController.index
Post /tags/batch TagsController.batch
Put /pics/:slug PhotosController.update`, strings.Join(slices.Compact(rs), "\n"))
}

// TestRailsLoadedNames: a class named below a module that only a folder makes is the one of that folder, so its routes
// find it, and an API mounted in the routes answers below its path there.
func TestRailsLoadedNames(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"config/routes.rb": "Rails.application.routes.draw do\n  namespace :admin do\n    namespace(:users) { resource :role, only: :show }\n  end\n" +
			"  mount API::Root, at: \"v1\"\nend\n",
		"app/controllers/admin/users/roles_controller.rb": "module Admin\n  class Users::RolesController\n    def show = 1\n  end\nend\n",
		"lib/api/root.rb":        "module API\n  class Root < Grape::API\n    mount ::API::Things::List\n  end\nend\n",
		"lib/api/things/list.rb": "module API\n  class Things::List < Grape::API\n    get(:things) { params[:q] }\n  end\nend\n",
	})
	require.Empty(t, h.Failed)
	var got struct{ Routes gqlRows[routeRow] }
	askGQL(t.Context(), t, h.Reader, newSession(t), routeQuery, &got)
	require.Equal(t, map[string]string{
		"config/routes.rb:3 Get /admin/users/role": "Admin::Users::RolesController.show <",
		"lib/api/things/list.rb:3 Get /v1/things":  "#<Endpoint:API::Things::List>.GET /things <",
	}, routesByPlace(got.Routes.Rows))
}

// TestRailsLibraryControllers: a controller below one of Devise's or Doorkeeper's runs the filters of the program's class
// that these derive from, and has its methods.
func TestRailsLibraryControllers(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"config/routes.rb":                  "Rails.application.routes.draw do\n  get \"in\", to: \"sessions#new\"\n  get \"token\", to: \"tokens#show\"\nend\n",
		"config/initializers/doorkeeper.rb": "Doorkeeper.configure do\n  base_controller \"Outer\"\nend\n",
		"app/controllers/application.rb":    "class ApplicationController < ActionController::Base\n  before_action :check\n  def check = 1\n  def mine = 2\nend\n",
		"app/controllers/outer.rb":          "class Outer < ActionController::Base\n  before_action :outer\n  def outer = 1\nend\n",
		"app/controllers/sessions.rb":       "class SessionsController < Devise::SessionsController\n  def new = [mine, resource]\nend\n",
		"app/controllers/tokens.rb":         "class TokensController < Doorkeeper::TokensController\n  def show = 1\nend\n",
	})
	require.Empty(t, h.Failed)
	var got struct{ Routes gqlRows[routeRow] }
	askGQL(t.Context(), t, h.Reader, newSession(t), routeQuery, &got)
	require.Equal(t, map[string]string{
		"config/routes.rb:2 Get /in":    "SessionsController.new < check app/controllers/application.rb:3",
		"config/routes.rb:3 Get /token": "TokensController.show < outer app/controllers/outer.rb:3",
	}, routesByPlace(got.Routes.Rows))
	require.ElementsMatch(t, []string{"ApplicationController.mine", "Devise::SessionsController.resource"}, callsOf(t, h, "app/")["SessionsController.new"])
}
