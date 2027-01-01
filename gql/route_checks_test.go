package gql_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

const goMod = "module example.com/m\n\ngo 1.22\n\nrequire "

func cargo(deps string, locked ...string) map[string]string {
	lock := "version = 3\n\n[[package]]\nname = \"m\"\nversion = \"0.1.0\"\n"
	for _, l := range locked {
		n, v, _ := strings.Cut(l, "@")
		lock += "\n[[package]]\nname = \"" + n + "\"\nversion = \"" + v + "\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\n"
	}
	return map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\n" + deps + "\n", "Cargo.lock": lock}
}

func with(m map[string]string, p, c string) map[string]string { m[p] = c; return m }

const axumApp = `use axum::{extract::Request, middleware::{self, Next}, response::Response, routing::{get, post}, Router};

async fn key(req: Request, next: Next) -> Response { next.run(req).await }
async fn a() {}
async fn b() {}
async fn c() {}

pub fn app() -> Router {
    let api = Router::new().route("/a", get(a)).route_layer(middleware::from_fn(key));
    let v2 = Router::new().nest("/v2", Router::new().route("/b", get(b)).route_layer(middleware::from_fn(key)));
    Router::new().route("/admin/c", post(c)).merge(api).merge(v2)
}
`

// checkPrograms are, per framework, the smallest program with a route behind a check and one without (/admin/c), and per form the
// smallest program whose check may not run.
var checkPrograms = map[string]map[string]string{
	"axum-main": with(cargo(`axum = "0.7"`, "axum@0.7.9"), "src/main.rs", `use axum::{async_trait, extract::{FromRequestParts, State}, http::request::Parts, routing::get, Json, Router};
#[derive(Clone)] struct Db;
struct Body { a: String }
struct User;
#[async_trait]
impl<S: Send + Sync> FromRequestParts<S> for User { type Rejection = (); async fn from_request_parts(p: &mut Parts, s: &S) -> Result<Self, ()> { Ok(User) } }
async fn a(u: User) {}
async fn c(State(d): State<Db>, Json(b): Json<Body>) {}
#[tokio::main]
async fn main() {
    let app = Router::new().route("/a", get(a)).route("/c", get(c)).with_state(Db);
    let l = tokio::net::TcpListener::bind("0.0.0.0:3000").await.unwrap();
    axum::serve(l, app).await.unwrap();
}
`),
	"axum07": with(cargo(`axum = "0.7"`, "axum@0.7.9"), "src/lib.rs", axumApp),
	"axum08": with(cargo(`axum = "0.8"`, "axum@0.8.9"), "src/lib.rs", axumApp),
	"actix": with(cargo(`actix-web = "4"`, "actix-web@4.13.0"), "src/lib.rs", `use actix_web::{dev::{ServiceRequest, ServiceResponse}, middleware::{from_fn, Next}, web, App, Error, HttpResponse};
async fn key(req: ServiceRequest, next: Next<actix_web::body::BoxBody>) -> Result<ServiceResponse<actix_web::body::BoxBody>, Error> { next.call(req).await }
async fn a() -> HttpResponse { HttpResponse::Ok().finish() }
async fn c() -> HttpResponse { HttpResponse::Ok().finish() }
pub fn app() {
    let _ = App::new()
        .service(web::scope("/api").wrap(from_fn(key)).route("/a", web::get().to(a)))
        .route("/admin/c", web::post().to(c));
}
`),
	"utoipa": with(cargo(`utoipa-axum = "0.2"`, "utoipa-axum@0.2.0"), "src/lib.rs", `use utoipa_axum::{router::OpenApiRouter, routes};
async fn h() -> &'static str { "h" }
pub fn r() -> OpenApiRouter { OpenApiRouter::new().routes(routes!(h)) }
`),
	"rocket": with(cargo(`rocket = "0.5"`, "rocket@0.5.4"), "src/lib.rs", `use rocket::{get, routes, request::{FromRequest, Outcome, Request}};
struct Key;
#[rocket::async_trait]
impl<'r> FromRequest<'r> for Key { type Error = (); async fn from_request(r: &'r Request<'_>) -> Outcome<Self, ()> { Outcome::Success(Key) } }
#[get("/a")] fn a(k: Key) -> &'static str { "a" }
#[get("/c")] fn c() -> &'static str { "c" }
pub fn app() -> rocket::Rocket<rocket::Build> { rocket::build().mount("/", routes![a, c]) }
`),
	"warp": with(cargo(`warp = "0.3"`, "warp@0.3.7"), "src/lib.rs", `use warp::Filter;
pub async fn run() {
    let key = warp::header::exact("x-key", "1");
    let a = warp::path("a").and(key).map(|| "a");
    let c = warp::path("c").map(|| "c");
    warp::serve(a.or(c)).run(([127, 0, 0, 1], 3030)).await;
}
`),
	"hono": {"package.json": `{"name":"m","dependencies":{"hono":"^4.0.0"}}`, "m.ts": `import { Hono } from "hono";
const key = async (c: any, next: any) => { await next(); };
export const app = new Hono();
app.post("/admin/c", (c) => c.text("c"));
app.use("/api/*", key);
app.get("/api/a", (c) => c.text("a"));
app.get("/api/b", (c) => c.text("b"));
app.get("/api/d", (c) => c.text("d"));
app.get("/api/e", (c) => c.text("e"));
`},
	"express": {"package.json": `{"name":"m","dependencies":{"express":"^4.18.0"}}`, "m.ts": `import express from "express";
function key(req: any, res: any, next: any) { next(); }
export function app() {
  const e = express();
  e.post("/admin/c", (req, res) => { res.send("c"); });
  const api = express.Router();
  api.use(key);
  api.get("/a", (req, res) => { res.send("a"); });
  e.use("/v1", api);
  e.get("/b", key, (req, res) => { res.send("b"); });
  return e;
}
`},
	"express-path": {"package.json": `{"name":"m","dependencies":{"express":"^4.18.0"}}`, "m.ts": `import express from "express";
function key(req: any, res: any, next: any) { next(); }
export function app() {
  const e = express();
  e.use("/api", key);
  e.get("/api/a", (req, res) => { res.send("a"); });
  e.post("/admin/c", (req, res) => { res.send("c"); });
  return e;
}
`},
	"fastapi": {"m.py": `from fastapi import APIRouter, Depends, FastAPI


def key():
    pass


app = FastAPI()
api = APIRouter(prefix="/v1", dependencies=[Depends(key)])


@api.get("/a")
def a():
    return 1


@app.get("/b", dependencies=[Depends(key)])
def b():
    return 1


@app.get("/d")
def d(user=Depends(key)):
    return 1


@app.post("/admin/c")
def c():
    return 1


app.include_router(api)
`},
	"fastapi-include": {"m.py": `from fastapi import APIRouter, Depends, FastAPI


def key():
    pass


app = FastAPI()
api = APIRouter()


@api.get("/a")
def a():
    return 1


@app.middleware("http")
async def log(request, call_next):
    return await call_next(request)


app.include_router(api, prefix="/v1", dependencies=[Depends(key)])
`},
	"flask": {"m.py": `from functools import wraps
from flask import Blueprint, Flask

app = Flask(__name__)
api = Blueprint("api", __name__, url_prefix="/v1")


@api.before_request
def key():
    pass


def login(f):
    @wraps(f)
    def inner(*a, **k):
        return f(*a, **k)
    return inner


@api.route("/a")
def a():
    return "a"


@app.route("/b")
@login
def b():
    return "b"


@app.route("/admin/c", methods=["POST"])
def c():
    return "c"


app.register_blueprint(api)
`},
	"django": {"manage.py": "", "p/__init__.py": "", "p/settings.py": "ROOT_URLCONF = 'p.urls'\nMIDDLEWARE = ['p.mw.Key']\n", "p/mw.py": "class Key:\n    def __init__(self, get_response):\n        self.get_response = get_response\n\n    def __call__(self, request):\n        return self.get_response(request)\n",
		"p/urls.py": `from django.contrib.auth.decorators import login_required
from django.urls import path


def a(request):
    return None


@login_required
def b(request):
    return None


def c(request):
    return None


urlpatterns = [path("a", login_required(a)), path("b", b), path("admin/c", c)]
`},
	"chi": {"go.mod": goMod + "github.com/go-chi/chi/v5 v5.2.5\n", "m.go": `package m

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func key(next http.Handler) http.Handler { return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) }) }
func h(w http.ResponseWriter, r *http.Request) {}

func App() http.Handler {
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(key)
		r.Get("/a", h)
	})
	sub := chi.NewRouter()
	sub.Use(key)
	sub.Get("/b", h)
	r.Mount("/v2", sub)
	r.Post("/admin/c", h)
	return r
}
`},
	"chi-if": {"go.mod": goMod + "github.com/go-chi/chi/v5 v5.2.5\n", "m.go": `package m

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func key(next http.Handler) http.Handler { return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) }) }
func h(w http.ResponseWriter, r *http.Request) {}

func App(auth bool) http.Handler {
	r := chi.NewRouter()
	if auth {
		r.Use(key)
	}
	r.Get("/if", h)
	return r
}
`},
	"chi-if-callee": {"go.mod": goMod + "github.com/go-chi/chi/v5 v5.2.5\n", "m.go": `package m

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func key(next http.Handler) http.Handler { return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) }) }
func h(w http.ResponseWriter, r *http.Request) {}

func setup(r chi.Router, auth bool) {
	if auth {
		r.Use(key)
	}
}

func App(auth bool) http.Handler {
	r := chi.NewRouter()
	setup(r, auth)
	r.Get("/if", h)
	return r
}
`},
	"chi-twice": {"go.mod": goMod + "github.com/go-chi/chi/v5 v5.2.5\n", "m.go": `package m

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func key(next http.Handler) http.Handler { return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) }) }
func h(w http.ResponseWriter, r *http.Request) {}

func App() http.Handler {
	r := chi.NewRouter()
	api := chi.NewRouter()
	api.Get("/a", h)
	open := chi.NewRouter()
	open.Mount("/public", api)
	shut := chi.NewRouter()
	shut.Use(key)
	shut.Mount("/v1", api)
	r.Mount("/x", open)
	r.Mount("/y", shut)
	return r
}
`},
	"chi-served": {"go.mod": goMod + "github.com/go-chi/chi/v5 v5.2.5\n", "m.go": `package m

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func key(next http.Handler) http.Handler { return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) }) }
func h(w http.ResponseWriter, r *http.Request) {}

func Run() {
	r := chi.NewRouter()
	r.Get("/a", h)
	http.ListenAndServe(":80", key(r))
}
`},
	"nethttp": {"go.mod": "module m\n\ngo 1.22\n", "m.go": `package m

import "net/http"

func key(next http.Handler) http.Handler { return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) }) }
func h(w http.ResponseWriter, r *http.Request) {}

func Run() {
	mux := http.NewServeMux()
	mux.Handle("GET /a", key(http.HandlerFunc(h)))
	mux.HandleFunc("GET /admin/c", h)
	http.ListenAndServe(":80", mux)
}
`},
	"nethttp-served": {"go.mod": "module m\n\ngo 1.22\n", "m.go": `package m

import "net/http"

func key(next http.Handler) http.Handler { return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) }) }
func h(w http.ResponseWriter, r *http.Request) {}

func Run() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /a", h)
	http.ListenAndServe(":80", key(mux))
}
`},
	"echo": {"go.mod": goMod + "github.com/labstack/echo/v4 v4.11.4\n", "m.go": `package m

import "github.com/labstack/echo/v4"

func key(next echo.HandlerFunc) echo.HandlerFunc { return func(c echo.Context) error { return next(c) } }
func h(c echo.Context) error                     { return nil }

func App(auth bool) *echo.Echo {
	e := echo.New()
	g := e.Group("/v1")
	g.Use(key)
	g.GET("/a", h)
	e.GET("/b", h, key)
	e.POST("/admin/c", h)
	return e
}
`},
	"gorilla": {"go.mod": goMod + "github.com/gorilla/mux v1.8.1\n", "m.go": `package m

import (
	"net/http"

	"github.com/gorilla/mux"
)

func key(next http.Handler) http.Handler { return next }
func h(w http.ResponseWriter, r *http.Request) {}

func App() *mux.Router {
	r := mux.NewRouter()
	s := r.PathPrefix("/v1").Subrouter()
	s.HandleFunc("/a", h)
	s.Use(key)
	r.HandleFunc("/admin/c", h)
	return r
}
`},
	"gin": {"go.mod": goMod + "github.com/gin-gonic/gin v1.10.0\n", "m.go": `package m

import (
	"github.com/gin-gonic/gin"
)

func key(c *gin.Context) {}
func h(c *gin.Context)   {}

func App(auth bool) *gin.Engine {
	r := gin.New()
	g := r.Group("/v1", key)
	g.GET("/a", h)
	r.GET("/b", key, h)
	r.POST("/admin/c", h)
	r.Use(key)
	r.GET("/after", h)
	return r
}
`},
	"fiber": {"go.mod": goMod + "github.com/gofiber/fiber/v2 v2.52.16\n", "m.go": `package m

import (
	"github.com/gofiber/fiber/v2"
)

func key(c *fiber.Ctx) error { return c.Next() }
func h(c *fiber.Ctx) error   { return nil }

func App() *fiber.App {
	r := fiber.New()
	r.Use("/v1", key)
	r.Get("/v1/a", h)
	r.Post("/admin/c", h)
	return r
}
`},
	"express-wrap": {"package.json": `{"name":"m","dependencies":{"express":"^4.18.0"}}`, "m.ts": `import express from "express";
function need(h: any) { return (req: any, res: any) => { if (req.key) h(req, res); }; }
function hc(req: any, res: any) { res.send("c"); }
function key(req: any, res: any, next: any) { next(); }
export function app(auth: boolean) {
  const e = express();
  e.get("/wrapped", need(hc));
  e.get("/plain", hc);
  if (auth) e.use(key);
  e.get("/if", hc);
  return e;
}
`},
	"nest": {"package.json": `{"name":"m","dependencies":{"@nestjs/common":"7.0.5","@nestjs/core":"7.0.5"}}`, "m.ts": `import { Controller, Get, Injectable, CanActivate, Module, Post, UseGuards } from "@nestjs/common";
import { APP_GUARD, NestFactory } from "@nestjs/core";
@Injectable() class Key implements CanActivate { canActivate() { return true; } }
@Injectable() class All implements CanActivate { canActivate() { return true; } }
@Controller("x") export class X { @UseGuards(Key) @Get("a") a() { return 1; } @Post("c") c() { return 1; } }
@Module({ controllers: [X], providers: [{ provide: APP_GUARD, useClass: All }] }) export class M {}
export async function main() { const app = await NestFactory.create(M); await app.listen(3000); }
`},
	"nest-global": {"package.json": `{"name":"m","dependencies":{"@nestjs/common":"7.0.5","@nestjs/core":"7.0.5"}}`, "m.ts": `import { Controller, Injectable, CanActivate, Module, Post } from "@nestjs/common";
import { NestFactory } from "@nestjs/core";
@Injectable() class Key implements CanActivate { canActivate() { return true; } }
function log(req: any, res: any, next: any) { next(); }
@Controller("x") export class X { @Post("c") c() { return 1; } }
@Module({ controllers: [X] }) export class M { configure(consumer: any) { consumer.apply(log).forRoutes("*"); } }
export async function main() { const app = await NestFactory.create(M); app.useGlobalGuards(new Key()); await app.listen(3000); }
`},
	"next": {"package.json": `{"name":"m","dependencies":{"next":"14.0.0"}}`, "app/api/c/route.ts": "export async function POST(req: Request) { return new Response('c'); }\n", "middleware.ts": "export function middleware(req: any) { }\nexport const config = { matcher: '/api/:path*' };\n"},
	"actix-ext": with(cargo(`actix-web = "4"`, "actix-web@4.13.0"), "src/lib.rs", `use actix_web::{dev::Payload, web, App, Error, FromRequest, HttpRequest, HttpResponse};
use std::future::{ready, Ready};
struct Key;
impl FromRequest for Key { type Error = Error; type Future = Ready<Result<Self, Error>>; fn from_request(_: &HttpRequest, _: &mut Payload) -> Self::Future { ready(Ok(Key)) } }
async fn a(_k: Key) -> HttpResponse { HttpResponse::Ok().finish() }
async fn c() -> HttpResponse { HttpResponse::Ok().finish() }
pub fn app() { let _ = App::new().route("/a", web::get().to(a)).route("/admin/c", web::post().to(c)); }
`),
	"koa": {"package.json": `{"name":"m","dependencies":{"@koa/router":"12.0.1"}}`, "m.ts": `import Router from "@koa/router";
async function key(ctx: any, next: any) { await next(); }
async function a(ctx: any) {}
export function app(): void {
  const api = new Router();
  api.use(key);
  api.get("/a", a);
  const r = new Router();
  r.get("/b", key, a);
  r.post("/admin/c", a);
  r.use("/v1", api.routes());
}
`},
	"fastify": {"package.json": `{"name":"m","dependencies":{"fastify":"4.26.0"}}`, "m.ts": `import Fastify from "fastify";
async function key(req: any, reply: any) {}
async function a() { return "a"; }
export function app(): void {
  const f = Fastify();
  f.addHook("onRequest", key);
  f.get("/a", a);
  const g = Fastify();
  g.post("/admin/c", a);
}
`},
}

var checkProgramsJava = map[string]map[string]string{"spring": map[string]string{"m/A.java": `package m;
import org.springframework.web.bind.annotation.*;
import org.springframework.security.access.prepost.PreAuthorize;
@RestController
public class A {
  @PreAuthorize("hasRole('X')") @GetMapping("/a") public String a() { return "a"; }
  @PostMapping("/admin/c") public String c() { return "c"; }
}
`}}

var checkProgramsRuby = map[string]map[string]string{
	"rails": {"Gemfile": "gem 'rails'\n", "config/routes.rb": "Rails.application.routes.draw do\n  get '/a', to: 'a#a'\n  post '/admin/c', to: 'c#c'\nend\n",
		"app/controllers/application_controller.rb": "class ApplicationController < ActionController::Base\nend\n",
		"app/controllers/a_controller.rb":           "class AController < ApplicationController\n  before_action :key\n  def a; end\n  private\n  def key; end\nend\n",
		"app/controllers/c_controller.rb":           "class CController < ApplicationController\n  def c; end\nend\n"},
	"grape":   {"Gemfile": "gem 'grape'\n", "api.rb": "require 'grape'\nclass Api < Grape::API\n  namespace :v1 do\n    before { key }\n    get('/a') { 1 }\n  end\n  post('/admin/c') { 1 }\n  helpers do\n    def key; end\n  end\nend\n"},
	"sinatra": {"Gemfile": "gem 'sinatra'\n", "app.rb": "require 'sinatra/base'\nclass App < Sinatra::Base\n  before('/v1/*') { key }\n  get('/v1/a') { 1 }\n  post('/admin/c') { 1 }\n  def key; end\nend\n"},
}

// npmTypes are the declarations of the two packages the rules read, as the packages have them.
var npmTypes = map[string]string{
	"npm/@koa/router/@v/12.0.1/VERIFIED":     "sha512-a29h\n",
	"npm/@koa/router/@v/12.0.1/package.json": `{"name":"@koa/router","version":"12.0.1","main":"index.js","types":"index.d.ts"}`,
	"npm/@koa/router/@v/12.0.1/index.js":     "",
	"npm/@koa/router/@v/12.0.1/index.d.ts": `declare class Router {
  constructor(opts?: { prefix?: string });
  get(path: string, ...middleware: Router.Middleware[]): Router;
  post(path: string, ...middleware: Router.Middleware[]): Router;
  use(...middleware: Router.Middleware[]): Router;
  use(path: string, ...middleware: Router.Middleware[]): Router;
  routes(): Router.Middleware;
}
declare namespace Router { type Middleware = (ctx: any, next: () => Promise<any>) => any; }
export = Router;
`,
	"npm/fastify/@v/4.26.0/VERIFIED":     "sha512-ZmFzdA==\n",
	"npm/fastify/@v/4.26.0/package.json": `{"name":"fastify","version":"4.26.0","main":"index.js","types":"index.d.ts"}`,
	"npm/fastify/@v/4.26.0/index.js":     "",
	"npm/fastify/@v/4.26.0/index.d.ts": `export interface FastifyInstance {
  get(path: string, handler: (req: any, reply: any) => any): FastifyInstance;
  post(path: string, handler: (req: any, reply: any) => any): FastifyInstance;
  addHook(name: string, hook: (req: any, reply: any) => any): FastifyInstance;
}
export default function fastify(opts?: any): FastifyInstance;
`,
}

// chains are the routes of h as "METHOD path [checks in front] complete", or "open: " and what is open.
func chains(t *testing.T, h *heldfixture.Held) (rows []string, complete bool) {
	t.Helper()
	require.Empty(t, h.Failed)
	var v struct {
		Routes struct {
			Complete bool
			Rows     []struct {
				Method, Path       string
				Middleware         []struct{ Name string }
				MiddlewareComplete bool
				MiddlewareOpen     []string
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ routes { complete rows(first: 50) { method path middleware { name } middlewareComplete middlewareOpen } } }`, &v)
	for _, r := range v.Routes.Rows {
		if strings.HasPrefix(r.Path, "<server") {
			continue
		}
		var names []string
		for _, m := range r.Middleware {
			names = append(names, m.Name[strings.LastIndexAny(m.Name, "./")+1:])
		}
		state := "complete"
		if !r.MiddlewareComplete {
			state = "open: " + strings.Join(r.MiddlewareOpen, "; ")
		}
		require.Equal(t, r.MiddlewareComplete, len(r.MiddlewareOpen) == 0)
		rows = append(rows, r.Method+" "+r.Path+" ["+strings.Join(names, " ")+"] "+state)
	}
	slices.Sort(rows)
	return rows, v.Routes.Complete
}

// checksWant are the routes of each program: the checks certainly in front of it, whether these are all, and for some of the
// others a part of the reason given. A name without rows is a framework whose routes are not listed: the list is never complete.
var checksWant = map[string]struct {
	rows []string
	open map[string]string // METHOD path → part of the reason
}{
	"axum07":    {rows: []string{"Get /a [key] open", "Get /v2/b [key] open", "Post /admin/c [] open"}, open: map[string]string{"Post /admin/c": "open_caller_set"}}, // App is handed out
	"axum08":    {rows: []string{"Get /a [key] open", "Get /v2/b [key] open", "Post /admin/c [] open"}},
	"axum-main": {rows: []string{"Get /a [] open", "Get /c [] complete"}, open: map[string]string{"Get /a": "src/main.rs:7: parameter 1 is made from the request by code of its own type"}},
	"actix":     {rows: []string{"Get  [key] complete", "Post  [] complete"}},
	"actix-ext": {rows: []string{"Get  [] open", "Post  [] complete"}, open: map[string]string{"Get ": "parameter 1 is made from the request"}},
	"rocket":    {}, "warp": {}, "utoipa": {},
	"next":            {rows: []string{"Post /api/c [middleware] complete"}},
	"chi":             {rows: []string{"Get /a [key] open", "Get /v2/b [key] open", "Post /admin/c [] open"}},
	"chi-if":          {rows: []string{"Get /if [] open"}, open: map[string]string{"Get /if": "m.go:15: in front only when it is registered before the route"}},
	"chi-if-callee":   {rows: []string{"Get /if [] open"}, open: map[string]string{"Get /if": "m.go:14: in front only when it is registered before the route"}},
	"chi-twice":       {rows: []string{"Get /x/public/a [] open"}, open: map[string]string{"Get /x/public/a": "m.go:19: in front where the route's router is mounted there; it is also reached another way"}},
	"chi-served":      {rows: []string{"Get /a [] open"}},
	"gin":             {rows: []string{"Get /after [key] open", "Get /b [key] open", "Get /v1/a [key] open", "Post /admin/c [] open"}},
	"echo":            {rows: []string{"Get /b [key] open", "Get /v1/a [key] open", "Post /admin/c [] open"}},
	"gorilla":         {rows: []string{"Any /admin/c [] open", "Any /v1/a [key] open"}},
	"fiber":           {rows: []string{"Get /v1/a [key] open", "Post /admin/c [] open"}},
	"nethttp":         {rows: []string{"Get /a [key] open", "Get /admin/c [] open"}},
	"nethttp-served":  {rows: []string{"Get /a [] open"}},
	"express":         {rows: []string{"Get /b [key] complete", "Get /v1/a [key] complete", "Post /admin/c [] complete"}},
	"express-path":    {rows: []string{"Get /api/a [key] complete", "Post /admin/c [] complete"}},
	"express-wrap":    {rows: []string{"Get /if [] open", "Get /plain [] complete", "Get /wrapped [need] complete"}, open: map[string]string{"Get /if": "m.ts:9: in front only when"}},
	"koa":             {rows: []string{"Get /a [] open", "Get /b [key] open", "Post /admin/c [] open"}},
	"fastify":         {rows: []string{"Get /a [key] complete", "Post /admin/c [] complete"}},
	"hono":            {rows: []string{"Get /api/a [] open", "Get /api/b [] open", "Get /api/d [] open", "Get /api/e [] open", "Post /admin/c [] open"}},
	"nest":            {rows: []string{"Get /x/a [canActivate canActivate] complete", "Post /x/c [canActivate] complete"}},
	"nest-global":     {rows: []string{"Post /x/c [canActivate] complete"}},
	"fastapi":         {rows: []string{"Get /b [key] complete", "Get /d [key] complete", "Get /v1/a [key] complete", "Post /admin/c [] complete"}},
	"fastapi-include": {rows: []string{"Get /v1/a [key log] complete"}},
	"flask":           {rows: []string{"Get /a [key] open", "Get /b [login] open", "Post /admin/c [] open"}},
	"django": {rows: []string{"Any /a [__call__] open", "Any /admin/c [__call__] open", "Any /b [__call__] open"}, open: map[string]string{"Any /admin/c": "state_at_call NoPointsTo",
		"Any /a": "p/urls.py:18: django.contrib.auth.decorators.login_required, a library's: it can refuse the request", "Any /b": "p/urls.py:9: django.contrib.auth.decorators.login_required, a library's: it can refuse the request"}},
	"spring":  {rows: []string{"Get /a [] open", "Post /admin/c [] open"}, open: map[string]string{"Get /a": "PreAuthorize", "Post /admin/c": "no chain of rules is configured"}},
	"rails":   {rows: []string{"Get /a [key] complete", "Post /admin/c [] complete"}},
	"grape":   {rows: []string{"Get /v1/a [before] complete", "Post /admin/c [] complete"}},
	"sinatra": {rows: []string{"Get /v1/a [] open", "Post /admin/c [] open"}},
}

// Of every framework: a check that stands in front of a route is named with it where the program says so, one that may not run is not
// claimed and is named as open with its place, and no route is told as having "none, complete" while something may stand there.
func TestRouteChecks(t *testing.T) {
	check := func(name string, hold func() *heldfixture.Held) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want, ok := checksWant[name]
			require.True(t, ok)
			rows, complete := chains(t, hold())
			if len(want.rows) == 0 {
				require.False(t, complete, "a framework whose routes are not listed")
			}
			for i, r := range rows {
				at := strings.Index(r, "] open: ")
				if at < 0 {
					continue
				}
				head := r[:strings.Index(r, " [")]
				require.Contains(t, r[at:], want.open[head], head)
				rows[i] = r[:at] + "] open"
			}
			require.Equal(t, want.rows, rows)
		})
	}
	for name, files := range checkPrograms {
		check(name, func() *heldfixture.Held {
			if name != "koa" && name != "fastify" {
				return heldfixture.Hold(t, files)
			}
			files := maps.Clone(files)
			files["package-lock.json"] = `{"name":"m","lockfileVersion":3,"packages":{"":{"name":"m"},` +
				`"node_modules/@koa/router":{"version":"12.0.1","resolved":"https://registry.npmjs.org/@koa/router/-/router-12.0.1.tgz","integrity":"sha512-a29h"},` +
				`"node_modules/fastify":{"version":"4.26.0","resolved":"https://registry.npmjs.org/fastify/-/fastify-4.26.0.tgz","integrity":"sha512-ZmFzdA=="}}}`
			return heldfixture.HoldLibraries(t, files, npmTypes)
		})
	}
	for name, files := range checkProgramsJava {
		check(name, func() *heldfixture.Held { return heldfixture.HoldJava(t, files) })
	}
	for name, files := range checkProgramsRuby {
		check(name, func() *heldfixture.Held { return heldfixture.HoldRuby(t, files) })
	}
}
