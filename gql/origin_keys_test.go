package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// keysOf are, by the text of each line of files that calls the function sink, the names by which the values it is given were taken out of
// the request.
func keysOf(t *testing.T, language string, files map[string]string) map[string][]string {
	t.Helper()
	var got struct {
		Ops struct {
			Rows []struct {
				Place     string
				Callee    []struct{ Name string }
				Arguments []struct {
					Op struct {
						Origins struct {
							Rows []struct {
								Kind   string
								Inputs []string
								Keys   []string
								At     struct{ Op string }
							}
						}
					}
				}
			}
		}
	}
	askGQL(t.Context(), t, languageReader(t, language, files), newSession(t),
		`{ ops(op: [Call]) { rows(first: 200) { place callee { name } arguments { op { origins { rows { kind inputs keys at { op } } } } } } } }`, &got)
	out := map[string][]string{}
	for _, r := range got.Ops.Rows {
		if len(r.Callee) != 1 || !strings.Contains(r.Callee[0].Name, "sink") {
			continue
		}
		line := strings.TrimSpace(lineOf(t, files, r.Place))
		for _, a := range r.Arguments {
			for _, o := range a.Op.Origins.Rows {
				if len(o.Inputs) > 0 || o.Kind == "EntryInput" && o.At.Op == "Param" {
					out[line] = append(out[line], o.Keys...)
				}
			}
		}
		slices.Sort(out[line])
		out[line] = slices.Compact(out[line])
	}
	return out
}

// TestOriginKeys: a value that comes from a request says under which name it was taken out of it, whichever way the framework gives it.
func TestOriginKeys(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		language string
		files    map[string]string
	}{
		"express": {"typescript", map[string]string{"package.json": `{"name":"m","dependencies":{"express":"^4.18.0"}}`, "m.ts": `import express from "express";
function sink(x: unknown) {}
const app = express();
app.get("/a/:id", (req, res) => {
  sink(req.params.id); // id
  sink(req.query.name); // name
  sink(req.body.title); // title
  sink(req.headers["x-org"]); // x-org
  sink(req.query.project_id || req.params.id); // id project_id
  const { owner } = req.query; sink(owner); // owner
});
`}},
		"net/http": {"go", map[string]string{"go.mod": "module m\n\ngo 1.25\n", "m.go": `package m

import (
	"encoding/json"
	"net/http"
)

type body struct{ Title string }

func sink(x string) {}

func h(w http.ResponseWriter, r *http.Request) {
	sink(r.FormValue("name"))      // name
	sink(r.URL.Query().Get("q"))   // q
	sink(r.PathValue("id"))        // id
	sink(r.Header.Get("X-Org"))    // X-Org
	var b body
	_ = json.NewDecoder(r.Body).Decode(&b)
	sink(b.Title) // Title
}

func Main() { http.HandleFunc("GET /a/{id}", h) }
`}},
		"flask": {"python", map[string]string{"requirements.txt": "flask==3.0\n", "m.py": `from flask import Flask, request
app = Flask(__name__)


def sink(x):
    pass


@app.route("/a/<id>", methods=["POST"])
def show(id):
    sink(id)  # id
    sink(request.args.get("name"))  # name
    sink(request.form["f"])  # f
    sink(request.headers.get("X-Org"))  # X-Org
    data = request.get_json()
    sink(data["t"])  # t
`}},
		"fastapi": {"python", map[string]string{"requirements.txt": "fastapi==0.115\n", "m.py": `from fastapi import FastAPI
from pydantic import BaseModel
app = FastAPI()


class Body(BaseModel):
    title: str


def sink(x):
    pass


@app.post("/a/{id}")
def show(id: str, name: str, b: Body):
    sink(id)  # id
    sink(name)  # name
    sink(b.title)  # title
`}},
		"django": {"python", map[string]string{"requirements.txt": "django==5.0\n", "urls.py": "from django.urls import path\nfrom views import show\nurlpatterns = [path(\"a/<str:id>\", show)]\n",
			"views.py": `import json

from django.http import JsonResponse


def sink(x):
    pass


def show(request, id):
    sink(id)  # id
    sink(request.GET.get("name"))  # name
    sink(request.GET["q"])  # q
    sink(request.POST["f"])  # f
    sink(request.headers.get("X-Org"))  # X-Org
    sink(json.loads(request.body)["title"])  # title
    return JsonResponse({})
`}},
		"nestjs": {"typescript", map[string]string{"package.json": `{"name":"m","dependencies":{"@nestjs/common":"^10.0.0"}}`,
			"tsconfig.json": `{"compilerOptions":{"strict":true,"experimentalDecorators":true,"target":"es2022","module":"commonjs"}}`, "m.ts": `import { Body, Controller, Get, Param, Query } from "@nestjs/common";
function sink(x: unknown) {}
@Controller("a")
export class A {
  @Get(":id")
  show(@Param("id") one: string, @Query("project_id") two: string, @Body("title") three: string) {
    sink(one); // id
    sink(two); // project_id
    sink(three); // title
  }
}
`}},
		"rails": {"ruby", map[string]string{"Gemfile": "gem \"rails\"\n", "config/routes.rb": "Rails.application.routes.draw do\n  get \"a/:id\", to: \"files#show\"\nend\n",
			"app/controllers/application_controller.rb": "class ApplicationController < ActionController::Base\nend\n", "app/controllers/files_controller.rb": `class FilesController < ApplicationController
  def show
    sink(params[:id]) # id
    sink(params[:project_id] || params[:id]) # id project_id
    sink(params.require(:file)[:name]) # file.name
    sink(file_params[:path]) # file.path
    sink(request.headers["X-Org"]) # X-Org
  end

  private

  def sink(x)
  end

  def file_params
    params.require(:file).permit(:path)
  end
end
`}},
		"grape": {"ruby", map[string]string{"Gemfile": "gem \"grape\"\n", "lib/api/files.rb": `module API
  class Files < Grape::API
    helpers do
      def sink(x)
      end
    end
    get ":id/file" do
      sink(params[:id]) # id
      sink(declared(params)[:name]) # name
      sink(headers["X-Org"]) # X-Org
    end
  end
end
`}},
		"graphql of ruby": {"ruby", map[string]string{"Gemfile": "gem \"graphql\"\n", "app/graphql/a.rb": `class A < GraphQL::Schema::Mutation
  argument :id, String, required: true
  def resolve(id:, **args)
    sink(id) # id
    sink(args[:title]) # title
  end

  def sink(x)
  end
end

class MutationType < GraphQL::Schema::Object
  field :a, mutation: A
end
`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := map[string][]string{}
			for _, src := range tt.files {
				for _, line := range strings.Split(src, "\n") {
					for _, mark := range []string{" // ", " # "} {
						if _, says, ok := strings.Cut(line, mark); ok && strings.Contains(line, "sink(") {
							want[strings.TrimSpace(line)] = strings.Fields(says)
						}
					}
				}
			}
			require.Equal(t, want, keysOf(t, tt.language, tt.files))
		})
	}
}
