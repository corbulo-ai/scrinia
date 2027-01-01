package gql_test

import (
	"context"
	"path"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// frontPrograms are, per framework, a program that puts checks, and what is none, in front of its routes in each of the ways the
// framework has.
var frontPrograms = map[string]struct {
	files, libraries map[string]string
}{
	"django": {files: map[string]string{
		"manage.py": `import os
os.environ.setdefault('DJANGO_SETTINGS_MODULE', 'p.settings')
`,
		"p/__init__.py": ``,
		"p/settings.py": `ROOT_URLCONF = 'p.urls'
DEBUG = False
MIDDLEWARE = ['django.middleware.common.CommonMiddleware', 'p.mw.Key']
MIDDLEWARE += ['p.mw.Log']
if DEBUG:
    MIDDLEWARE.append('p.mw.Dev')
    MIDDLEWARE += ['p.mw.Dev2']
REST_FRAMEWORK = {'DEFAULT_PERMISSION_CLASSES': ['p.perm.Mine']}
`,
		"p/mw.py": `class Key:
    def __init__(self, get_response):
        self.get_response = get_response

    def __call__(self, request):
        if not request.user:
            return None
        return self.get_response(request)
def Log(get_response):
    def mw(request):
        r = get_response(request)
        return r
    return mw
class Dev(Key):
    pass
class Dev2(Key):
    pass
`,
		"p/perm.py": `from rest_framework.permissions import BasePermission
class Mine(BasePermission):
    def has_permission(self, request, view):
        return request.user.ok
`,
		"p/views.py": `from django.contrib.auth.mixins import LoginRequiredMixin
from django.views import View
from rest_framework.views import APIView
from rest_framework.decorators import api_view, permission_classes
from p.perm import Mine
class A(LoginRequiredMixin, View):
    def get(self, request):
        return None
class B(APIView):
    permission_classes = [Mine]
    def get(self, request):
        return None
class C(APIView):
    def post(self, request):
        return None
@api_view(['GET'])
@permission_classes([Mine])
def d(request):
    return None
from django.utils.decorators import method_decorator
from django.contrib.auth.decorators import login_required
class Base:
    def dispatch(self, request):
        if not request.user:
            raise ValueError()
        return super().dispatch(request)
@method_decorator(login_required, name='dispatch')
class E(View):
    def get(self, request):
        return None
class F(Base, View):
    def get(self, request):
        return None
def log(f):
    def inner(request):
        print('x')
        return f(request)
    return inner
@log
@login_required
def g(request):
    return None
`,
		"p/urls.py": `from django.urls import path
from p import views
from p.views import E, F
urlpatterns = [path('a', views.A.as_view()), path('b', views.B.as_view()), path('c', views.C.as_view()), path('d', views.d), path('e', E.as_view()), path('f', F.as_view()), path('g', views.g)]
`,
	}},
	"django-held": {files: map[string]string{
		"src/manage.py":             ``,
		"src/paperless/__init__.py": ``,
		"src/documents/__init__.py": ``,
		"src/paperless/settings.py": `ROOT_URLCONF = "paperless.urls"
MIDDLEWARE = ["django.middleware.common.CommonMiddleware"]
`,
		"src/paperless/urls.py": `from django.urls import path, re_path, include
from documents.views import Plain, Search, Generic, Mixed, Odd, Group
urlpatterns = [
    path("odd/", Odd.as_view()),
    path("group/", Group.as_view()),
    path("plain/", Plain.as_view()),
    re_path("^api/", include([
        path("search/", Search.as_view(), name="s"),
        path("generic/", Generic.as_view()),
        path("mixed/", Mixed.as_view()),
    ])),
]
`,
		"src/documents/views.py": `from typing import Any
from drf_spectacular.utils import extend_schema, extend_schema_view
from rest_framework.generics import GenericAPIView
from rest_framework.permissions import IsAuthenticated
class Mix(GenericAPIView[Any]):
    def get_serializer(self): return None
class Plain(GenericAPIView):
    permission_classes = (IsAuthenticated,)
    def get(self, request): return None
@extend_schema_view(get=extend_schema(description="x"))
class Search(Mix):
    permission_classes = (IsAuthenticated,)
    def get(self, request): return None
@extend_schema_view(get=extend_schema(description="x"))
class Generic(GenericAPIView[Any]):
    permission_classes = (IsAuthenticated,)
    def get(self, request): return None
class Mixed(Mix):
    def get(self, request): return None
def made(): return GenericAPIView
class Odd(made()):
    permission_classes = (IsAuthenticated,)
    def get(self, request): return None
from braces.views import GroupRequiredMixin
class Group(GroupRequiredMixin, GenericAPIView):
    def get(self, request): return None
`,
		"pyproject.toml": `[project]
name = "m"
version = "0.1.0"
dependencies = ["djangorestframework"]
`,
		"uv.lock": `version = 1
requires-python = ">=3.10"

[[package]]
name = "m"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "djangorestframework" }]

[[package]]
name = "djangorestframework"
version = "3.17.0"
source = { registry = "https://pypi.org/simple" }
`,
	}, libraries: map[string]string{
		"pypi/djangorestframework/@v/3.17.0/VERIFIED": `sha256:a86dd39d14bb45f85a3d18525215a9ef0cfd1f192ac793220e72598c90335f0c
`,
		"pypi/djangorestframework/@v/3.17.0/rest_framework/__init__.py": ``,
		"pypi/djangorestframework/@v/3.17.0/rest_framework/views.py": `class APIView:
    permission_classes = []

    @classmethod
    def as_view(cls, **initkwargs):
        return cls

    def initial(self, request, *args, **kwargs):
        pass
`,
		"pypi/djangorestframework/@v/3.17.0/rest_framework/generics.py": `from rest_framework import views


class GenericAPIView(views.APIView):
    queryset = None

    def __class_getitem__(cls, *args, **kwargs):
        return cls
`,
		"pypi/djangorestframework/@v/3.17.0/rest_framework/permissions.py": `class BasePermission:
    def has_permission(self, request, view):
        return True


class IsAuthenticated(BasePermission):
    def has_permission(self, request, view):
        return bool(request.user)
`,
	}},
	"nestjs": {files: map[string]string{
		"package.json":  `{"name":"m","dependencies":{"@nestjs/common":"7.0.5","@nestjs/core":"7.0.5"}}`,
		"tsconfig.json": `{"compilerOptions":{"strict":true,"target":"es2022","module":"commonjs","experimentalDecorators":true,"emitDecoratorMetadata":true}}`,
		"m.ts": `import { Controller, Get, Injectable, CanActivate, ExecutionContext, ForbiddenException, Module, Post, UseGuards } from "@nestjs/common";
import { APP_GUARD, NestFactory } from "@nestjs/core";
@Injectable() class Key implements CanActivate { canActivate(c: ExecutionContext) { if (!c.getHandler()) throw new ForbiddenException(); return true; } }
@Injectable() class All implements CanActivate { canActivate(c: ExecutionContext) { return true; } }
@Injectable() class Glob implements CanActivate { canActivate(c: ExecutionContext) { return c.getHandler() !== undefined; } }
@Controller("x") export class X { @UseGuards(Key) @Get("a") a() { return 1; } @Post("c") c() { return 1; } }
@UseGuards(Key) @Controller("y") export class Y { @Get("b") b() { return 1; } }
@Module({ controllers: [X, Y], providers: [{ provide: APP_GUARD, useClass: All }] }) export class M {}
export async function main() { const app = await NestFactory.create(M); app.useGlobalGuards(new Glob()); await app.listen(3000); }
`,
	}},
	"nestjs-standard": {files: map[string]string{
		"package.json": `{"name":"m","dependencies":{"@nestjs/common":"7.0.5","@nestjs/core":"7.0.5"}}`,
		"m.ts": `import { Controller, Get, Injectable, CanActivate, Module, Post, UseGuards } from "@nestjs/common";
import { APP_GUARD, NestFactory } from "@nestjs/core";
@Injectable() class Key implements CanActivate { async canActivate() {
 if (Math.random() > 1) { return false; }
 return true; } }
@Injectable() class All implements CanActivate { async canActivate() { return true; } }
@Injectable() class Service {
  async user(h: string): Promise<string> { if (!h) { throw new Error("no"); } return h; }
  async quiet(h: string): Promise<string> { try { return await this.user(h); } catch { return ""; } }
}
@Injectable() class Through implements CanActivate {
  constructor(private service: Service) {}
  async canActivate(): Promise<boolean> {
    await this.service.user("");
    return true;
  }
}
@Injectable() class Caught implements CanActivate {
  constructor(private service: Service) {}
  async canActivate(): Promise<boolean> {
    await this.service.quiet("");
    return true;
  }
}
@UseGuards(Through, Caught) @Controller("z") export class Z { @Get("d") d() { return 1; } }
@Controller("x") export class X { @UseGuards(Key) @Get("a") a() { return 1; } @Post("c") c() { return 1; } }
@Module({ controllers: [X, Z], providers: [{ provide: APP_GUARD, useClass: All }] }) export class M {}
export async function main() { const app = await NestFactory.create(M); await app.listen(3000); }
`,
	}},
	"nestjs-applications": {files: map[string]string{
		"package.json":  `{"name":"m","dependencies":{"@nestjs/common":"7.0.5","@nestjs/core":"7.0.5"}}`,
		"tsconfig.json": `{"compilerOptions":{"strict":true,"target":"es2022","module":"commonjs","experimentalDecorators":true,"emitDecoratorMetadata":true}}`,
		"guards.ts": `import { CanActivate, ExecutionContext, ForbiddenException, Injectable } from "@nestjs/common";
@Injectable() export class Key implements CanActivate { canActivate(c: ExecutionContext) { if (!c.getHandler()) throw new ForbiddenException(); return true; } }
@Injectable() export class Maint implements CanActivate { canActivate(c: ExecutionContext) { return c.getHandler() !== undefined; } }
`,
		"ctl.ts": `import { Controller, Get } from "@nestjs/common";
@Controller("x") export class X { @Get("a") a() { return 1; } }
@Controller("y") export class Y { @Get("b") b() { return 1; } }
export const controllers = [X];
`,
		"m.ts": `import { Module } from "@nestjs/common";
import { APP_GUARD, NestFactory } from "@nestjs/core";
import { Key, Maint } from "./guards";
import { controllers, Y } from "./ctl";
const common = [{ provide: "a", useValue: 1 }];
const api = [...common, { provide: APP_GUARD, useClass: Key }];
@Module({ controllers: [...controllers], providers: [...common, ...api] }) export class Api {}
@Module({ controllers: [Y], providers: [...common, { provide: APP_GUARD, useClass: Maint }] }) export class Maintenance {}
export async function one() { const app = await NestFactory.create(Api); app.useGlobalGuards(new Key()); await app.listen(3000); }
export async function two() { const app = await NestFactory.create(Maintenance); await app.listen(3000); }
`,
	}},
	"fastapi": {files: map[string]string{
		"m.py": `from __future__ import annotations
from typing import Annotated
from fastapi import APIRouter, Depends, FastAPI, HTTPException
def key(token: str):
    if not token:
        raise HTTPException(401)
def db():
    yield 1
def sub(t: Annotated[str, Depends(key)]):
    return t
User = Annotated[str, Depends(sub)]
Db = Annotated[str, Depends(db)]
app = FastAPI()
api = APIRouter(dependencies=[Depends(key)])
@app.get("/a")
def a(k: Annotated[str, Depends(key)]):
    return 1
@app.get("/b")
def b(k: User, d: Db):
    return 1
@app.post("/admin/c")
def c(d: Db, q: str):
    return 1
@api.get("/r")
def r():
    return 1
app.include_router(api, prefix="/v1")
`,
	}},
	"fastapi-classes": {files: map[string]string{
		"m.py": `from typing import Annotated
from fastapi import Depends, FastAPI, HTTPException
class Page:
    def __init__(self, n: int = 0):
        if n > 100:
            raise HTTPException(400)
        self.n = n
class Plain:
    def __init__(self, n: int = 0):
        self.n = n
class Callable:
    def __call__(self, n: int = 0):
        raise HTTPException(401)
check = Callable()
app = FastAPI()
@app.get("/a")
def a(p: Annotated[Page, Depends()]):
    return p.n
@app.get("/b")
def b(p: Page = Depends(Page)):
    return p.n
@app.get("/c")
def c(p: Plain = Depends(Plain)):
    return p.n
@app.get("/d", dependencies=[Depends(check)])
def d():
    return 1
@app.get("/e")
def e(p: Page = Depends()):
    return p.n
`,
	}},
	"fastapi-refusals": {files: map[string]string{
		"m.py": `import logging
import jwt
from fastapi import Depends, FastAPI, Header, HTTPException
def library(token: str = Header()):
    return jwt.decode(token, "k", algorithms=["HS256"])
def read(token):
    return jwt.decode(token, "k", algorithms=["HS256"])
def helper(token: str = Header()):
    return read(token)
def refuses(token: str = Header()):
    try:
        return read(token)
    except jwt.PyJWTError:
        raise HTTPException(401)
def swallows(token: str = Header()):
    try:
        return read(token)
    except Exception:
        return None
def narrow(token: str = Header()):
    try:
        return read(token)
    except KeyError:
        return None
def logs(token: str = Header()):
    logging.info("seen %s", token.strip().lower())
app = FastAPI()
@app.get("/library", dependencies=[Depends(library)])
def a(): return 1
@app.get("/helper", dependencies=[Depends(helper)])
def b(): return 1
@app.get("/refuses", dependencies=[Depends(refuses)])
def c(): return 1
@app.get("/swallows", dependencies=[Depends(swallows)])
def d(): return 1
@app.get("/narrow", dependencies=[Depends(narrow)])
def f(): return 1
@app.get("/logs", dependencies=[Depends(logs)])
def e(): return 1
`,
	}},
	"starlette": {files: map[string]string{
		"m.py": `from starlette.applications import Starlette
from starlette.middleware import Middleware
from starlette.middleware.base import BaseHTTPMiddleware
from starlette.authentication import requires
from starlette.routing import Mount, Route
from starlette.responses import Response
class Key(BaseHTTPMiddleware):
    async def dispatch(self, request, call_next):
        if "x" not in request.headers:
            return Response(status_code=401)
        return await call_next(request)
class Raw:
    def __init__(self, app):
        self.app = app
    async def __call__(self, scope, receive, send):
        await self.app(scope, receive, send)
async def a(request):
    return Response("a")
@requires("authenticated")
async def b(request):
    return Response("b")
async def c(request):
    return Response("c")
app = Starlette(routes=[Route("/a", a), Route("/b", endpoint=b), Mount("/x", routes=[Route("/c", c, methods=["POST"])])], middleware=[Middleware(Key), Middleware(Raw)])
open_app = Starlette(routes=[Route("/admin/c", c, methods=["POST"])])
`,
	}},
	"starlette-ways": {files: map[string]string{
		"m.py": `from starlette.applications import Starlette
from starlette.middleware import Middleware
from starlette.routing import Mount, Route
from starlette.responses import Response
class Key:
    def __init__(self, app):
        self.app = app
    async def __call__(self, scope, receive, send):
        if not scope.get("user"):
            await Response(status_code=401)(scope, receive, send)
            return
        await self.app(scope, receive, send)
class Serve:
    def __init__(self, manager):
        self.manager = manager
    async def __call__(self, scope, receive, send):
        await self.manager.run(scope, receive, send)
async def a(request):
    return Response("a")
def maybe(auth):
    routes = []
    middleware = []
    if auth:
        middleware = [Middleware(Key)]
    routes.append(Route("/maybe", a))
    return Starlette(routes=routes, middleware=middleware)
def always():
    routes = [Route("/always", a)]
    middleware = [Middleware(Key)]
    return Starlette(routes=routes, middleware=middleware)
def chain():
    return [Middleware(Key)]
def made():
    return Starlette(routes=[Route("/made", a)], middleware=chain())
def wrapped(manager):
    return Starlette(routes=[Route("/wrapped", endpoint=Key(a)), Route("/object", endpoint=Serve(manager))])
def parts():
    return [Route("/part", a)]
def whole():
    return Starlette(routes=parts())
def none():
    return Starlette(routes=[Route("/none", a)])
`,
	}},
	"starlette-held": {files: map[string]string{
		"m.py": `from starlette.applications import Starlette
from starlette.middleware import Middleware
from starlette.routing import Mount, Route
from starlette.responses import Response
class Key:
    def __init__(self, app):
        self.app = app
    async def __call__(self, scope, receive, send):
        if not scope.get("user"):
            await Response(status_code=401)(scope, receive, send)
            return
        await self.app(scope, receive, send)
class Serve:
    def __init__(self, manager):
        self.manager = manager
    async def __call__(self, scope, receive, send):
        await self.manager.run(scope, receive, send)
async def a(request):
    return Response("a")
def maybe(auth):
    routes = []
    middleware = []
    if auth:
        middleware = [Middleware(Key)]
    routes.append(Route("/maybe", a))
    return Starlette(routes=routes, middleware=middleware)
def always():
    routes = [Route("/always", a)]
    middleware = [Middleware(Key)]
    return Starlette(routes=routes, middleware=middleware)
def chain():
    return [Middleware(Key)]
def made():
    return Starlette(routes=[Route("/made", a)], middleware=chain())
def wrapped(manager):
    return Starlette(routes=[Route("/wrapped", endpoint=Key(a)), Route("/object", endpoint=Serve(manager))])
def parts():
    return [Route("/part", a)]
def whole():
    return Starlette(routes=parts())
def none():
    return Starlette(routes=[Route("/none", a)])
app = Starlette(routes=[Route("/top", a)])
`,
		"pyproject.toml": `[project]
name = "m"
version = "0.1.0"
dependencies = ["starlette"]
`,
		"uv.lock": `version = 1
requires-python = ">=3.10"

[[package]]
name = "m"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "starlette" }]

[[package]]
name = "starlette"
version = "1.6.0"
source = { registry = "https://pypi.org/simple" }
`,
	}, libraries: map[string]string{
		"pypi/starlette/@v/1.6.0/VERIFIED": `sha256:a86dd39d14bb45f85a3d18525215a9ef0cfd1f192ac793220e72598c90335f0c
`,
		"pypi/starlette/@v/1.6.0/starlette/__init__.py": ``,
		"pypi/starlette/@v/1.6.0/starlette/applications.py": `class Starlette:
    def __init__(self, debug=False, routes=None, middleware=None, lifespan=None):
        self.routes = list(routes or [])
        self.user_middleware = list(middleware or [])
`,
		"pypi/starlette/@v/1.6.0/starlette/middleware/__init__.py": `class Middleware:
    def __init__(self, cls, *args, **kwargs):
        self.cls = cls
`,
		"pypi/starlette/@v/1.6.0/starlette/routing.py": `class Route:
    def __init__(self, path, endpoint, *, methods=None, name=None):
        self.path = path
        self.endpoint = endpoint


class Mount:
    def __init__(self, path, app=None, routes=None, name=None):
        self.path = path
`,
		"pypi/starlette/@v/1.6.0/starlette/responses.py": `class Response:
    def __init__(self, content=None, status_code=200):
        self.status_code = status_code
`,
	}},
	"fastify": {files: map[string]string{
		"package.json":      `{"name":"m","dependencies":{"fastify":"4.26.0","fastify-plugin":"4.0.0"}}`,
		"package-lock.json": `{"name":"m","lockfileVersion":3,"packages":{"":{"name":"m"},"node_modules/fastify":{"version":"4.26.0","resolved":"https://registry.npmjs.org/fastify/-/fastify-4.26.0.tgz","integrity":"sha512-ZmFzdA=="},"node_modules/fastify-plugin":{"version":"4.0.0","resolved":"https://registry.npmjs.org/fastify-plugin/-/fastify-plugin-4.0.0.tgz","integrity":"sha512-ZnA="}}}`,
		"tsconfig.json":     `{"compilerOptions":{"strict":true,"target":"es2022","module":"commonjs","esModuleInterop":true}}`,
		"m.ts": `import Fastify, { FastifyInstance } from "fastify";
import { api } from "./api";
async function key(req: any, reply: any) { if (!req.headers.x) return reply.code(401).send(); }
async function log(req: any, reply: any) { console.log(req.url); }
async function a() { return "a"; }
async function main() {
  const f = Fastify();
  f.addHook("onRequest", log);
  f.addHook("onResponse", key);
  f.register(api, { prefix: "/v1" });
  f.get("/b", { preHandler: key }, a);
  f.get("/bs", { preHandler: [log, key] }, a);
  f.route({ method: "GET", url: "/r", onRequest: key, handler: a });
  f.post("/admin/c", a);
  await f.listen({ port: 3000 });
}
main();
`,
		"api.ts": `import { FastifyInstance } from "fastify";
async function need(req: any, reply: any) { if (!req.headers.y) throw new Error("no"); }
export async function api(f: FastifyInstance, opts: any) {
  f.get("/a", async () => "a");
  f.addHook("preHandler", need);
}
`,
	}, libraries: map[string]string{
		"npm/fastify/@v/4.26.0/VERIFIED": `sha512-ZmFzdA==
`,
		"npm/fastify/@v/4.26.0/package.json": `{"name":"fastify","version":"4.26.0","main":"index.js","types":"index.d.ts"}`,
		"npm/fastify/@v/4.26.0/index.js":     ``,
		"npm/fastify/@v/4.26.0/index.d.ts": `export type Handler = (req: any, reply: any) => any;
export interface FastifyInstance {
  get(path: string, handler: Handler): FastifyInstance;
  get(path: string, opts: any, handler: Handler): FastifyInstance;
  post(path: string, handler: Handler): FastifyInstance;
  post(path: string, opts: any, handler: Handler): FastifyInstance;
  route(opts: any): FastifyInstance;
  addHook(name: string, hook: (req: any, reply: any) => any): FastifyInstance;
  register(plugin: (f: FastifyInstance, opts: any) => any, opts?: any): FastifyInstance;
  listen(opts: any): Promise<string>;
}
export default function fastify(opts?: any): FastifyInstance;
`,
		"npm/fastify-plugin/@v/4.0.0/VERIFIED": `sha512-ZnA=
`,
		"npm/fastify-plugin/@v/4.0.0/package.json": `{"name":"fastify-plugin","version":"4.0.0","main":"index.js","types":"index.d.ts"}`,
		"npm/fastify-plugin/@v/4.0.0/index.js":     ``,
		"npm/fastify-plugin/@v/4.0.0/index.d.ts": `export default function fp<T>(fn: T, opts?: any): T;
`,
	}},
	"fastify-plugin": {files: map[string]string{
		"package.json":      `{"name":"m","dependencies":{"fastify":"4.26.0","fastify-plugin":"4.0.0"}}`,
		"package-lock.json": `{"name":"m","lockfileVersion":3,"packages":{"":{"name":"m"},"node_modules/fastify":{"version":"4.26.0","resolved":"https://registry.npmjs.org/fastify/-/fastify-4.26.0.tgz","integrity":"sha512-ZmFzdA=="},"node_modules/fastify-plugin":{"version":"4.0.0","resolved":"https://registry.npmjs.org/fastify-plugin/-/fastify-plugin-4.0.0.tgz","integrity":"sha512-ZnA="}}}`,
		"tsconfig.json":     `{"compilerOptions":{"strict":true,"target":"es2022","module":"commonjs","esModuleInterop":true}}`,
		"m.ts": `import Fastify, { FastifyInstance } from "fastify";
import { api } from "./api";
import fp from "fastify-plugin";
async function key(req: any, reply: any) { if (!req.headers.x) return reply.code(401).send(); }
async function log(req: any, reply: any) { console.log(req.url); }
async function a() { return "a"; }
async function main() {
  const f = Fastify();
  f.addHook("onRequest", log);
  f.addHook("onResponse", key);
  f.register(fp(api));
  f.get("/b", { preHandler: key }, a);
  f.get("/bs", { preHandler: [log, key] }, a);
  f.route({ method: "GET", url: "/r", onRequest: key, handler: a });
  f.post("/admin/c", a);
  await f.listen({ port: 3000 });
}
main();
`,
		"api.ts": `import { FastifyInstance } from "fastify";
async function need(req: any, reply: any) { if (!req.headers.y) throw new Error("no"); }
export async function api(f: FastifyInstance, opts: any) {
  f.get("/a", async () => "a");
  f.addHook("preHandler", need);
}
`,
	}, libraries: map[string]string{
		"npm/fastify/@v/4.26.0/VERIFIED": `sha512-ZmFzdA==
`,
		"npm/fastify/@v/4.26.0/package.json": `{"name":"fastify","version":"4.26.0","main":"index.js","types":"index.d.ts"}`,
		"npm/fastify/@v/4.26.0/index.js":     ``,
		"npm/fastify/@v/4.26.0/index.d.ts": `export type Handler = (req: any, reply: any) => any;
export interface FastifyInstance {
  get(path: string, handler: Handler): FastifyInstance;
  get(path: string, opts: any, handler: Handler): FastifyInstance;
  post(path: string, handler: Handler): FastifyInstance;
  post(path: string, opts: any, handler: Handler): FastifyInstance;
  route(opts: any): FastifyInstance;
  addHook(name: string, hook: (req: any, reply: any) => any): FastifyInstance;
  register(plugin: (f: FastifyInstance, opts: any) => any, opts?: any): FastifyInstance;
  listen(opts: any): Promise<string>;
}
export default function fastify(opts?: any): FastifyInstance;
`,
		"npm/fastify-plugin/@v/4.0.0/VERIFIED": `sha512-ZnA=
`,
		"npm/fastify-plugin/@v/4.0.0/package.json": `{"name":"fastify-plugin","version":"4.0.0","main":"index.js","types":"index.d.ts"}`,
		"npm/fastify-plugin/@v/4.0.0/index.js":     ``,
		"npm/fastify-plugin/@v/4.0.0/index.d.ts": `export default function fp<T>(fn: T, opts?: any): T;
`,
	}},
	"fastify-global-type": {files: map[string]string{
		"package.json":  `{"name":"m","dependencies":{"fastify":"4.26.0","fastify-plugin":"4.0.0"}}`,
		"tsconfig.json": `{"compilerOptions":{"strict":true,"target":"es2022","module":"commonjs","esModuleInterop":true},"include":["src/**/*"]}`,
		"src/types/f.d.ts": `import { FastifyInstance, RawServerDefault, RawRequestDefaultExpression, RawReplyDefaultExpression, FastifyBaseLogger, FastifyTypeProviderDefault } from "fastify";
declare global {
  type Prov = FastifyInstance<RawServerDefault, RawRequestDefaultExpression<RawServerDefault>, RawReplyDefaultExpression<RawServerDefault>, Readonly<FastifyBaseLogger>, FastifyTypeProviderDefault>;
}
`,
		"src/auth.ts": `import { FastifyReply, FastifyRequest, HookHandlerDoneFunction } from "fastify";
export const verify = (modes: string[]) => (req: FastifyRequest, _res: FastifyReply, done: HookHandlerDoneFunction) => {
  if (!req.headers.auth) throw new Error("no");
  done();
};
export const superAdmin = (req: FastifyRequest, _res: FastifyReply, done: HookHandlerDoneFunction) => {
  if (req.headers.admin) return done();
  throw new Error("no");
};
export const named = async (req: FastifyRequest) => { await req.jwtVerify(); };
export const quiet = async (req: FastifyRequest) => { console.log(req.headers.host); };
`,
		"src/r.ts": `import { named, quiet, superAdmin, verify } from "./auth";
export const registerA = async (server: Prov) => {
  server.route({
    method: "POST",
    url: "/",
    onRequest: verify(["jwt"]),
    handler: async (req) => { return 1; }
  });
  server.get("/b", async () => 2);
  server.route({
    method: "GET",
    url: "/admin",
    onRequest: (req, res, done) => {
      verify(["jwt"])(req, res, () => {
        superAdmin(req, res, done);
      });
    },
    handler: async (req) => { return 1; }
  });
  server.route({ method: "GET", url: "/named", preHandler: named, handler: async () => 1 });
  server.route({ method: "GET", url: "/quiet", preHandler: [quiet], onResponse: verify(["jwt"]), handler: async () => 1 });
};
export const registerAll = async (server: Prov) => {
  await server.register(registerA, { prefix: "/all" });
};
`,
		"src/main.ts": `import Fastify from "fastify";
import { registerAll } from "./r";
const app = Fastify();
app.register(registerAll, { prefix: "/v1" });
app.listen({ port: 1 });
`,
		"package-lock.json": `{"name":"m","lockfileVersion":3,"packages":{"":{"name":"m"},"node_modules/fastify":{"version":"4.26.0","resolved":"https://registry.npmjs.org/fastify/-/fastify-4.26.0.tgz","integrity":"sha512-ZmFzdA=="},"node_modules/fastify-plugin":{"version":"4.0.0","resolved":"https://registry.npmjs.org/fastify-plugin/-/fastify-plugin-4.0.0.tgz","integrity":"sha512-ZnA="}}}`,
		"src/types/jwt.d.ts": `import "fastify";
declare module "fastify" {
  interface FastifyRequest { jwtVerify(): Promise<void> }
}
`,
	}, libraries: map[string]string{
		"npm/fastify/@v/4.26.0/VERIFIED": `sha512-ZmFzdA==
`,
		"npm/fastify/@v/4.26.0/package.json": `{"name":"fastify","version":"4.26.0","main":"index.js","types":"index.d.ts"}`,
		"npm/fastify/@v/4.26.0/index.js":     ``,
		"npm/fastify/@v/4.26.0/index.d.ts": `import * as http from "node:http";
export type RawServerBase = http.Server;
export type RawServerDefault = http.Server;
export type RawRequestDefaultExpression<S extends RawServerBase> = http.IncomingMessage;
export type RawReplyDefaultExpression<S extends RawServerBase> = http.ServerResponse;
export interface FastifyBaseLogger { info(s: string): void }
export interface FastifyTypeProviderDefault {}
export interface FastifyRequest { headers: any }
export interface FastifyReply { send(x: any): any }
export type HookHandlerDoneFunction = (e?: Error) => void;
export type Handler = (req: any, reply: any) => any;
export interface FastifyInstance<A extends RawServerBase = RawServerDefault, B = RawRequestDefaultExpression<A>, C = RawReplyDefaultExpression<A>, L extends FastifyBaseLogger = FastifyBaseLogger, T = FastifyTypeProviderDefault> {
  get(path: string, handler: Handler): FastifyInstance;
  get(path: string, opts: any, handler: Handler): FastifyInstance;
  post(path: string, handler: Handler): FastifyInstance;
  post(path: string, opts: any, handler: Handler): FastifyInstance;
  route(opts: any): FastifyInstance;
  addHook(name: string, hook: (req: any, reply: any) => any): FastifyInstance;
  register(plugin: (f: FastifyInstance, opts: any) => any, opts?: any): FastifyInstance;
  listen(opts: any): Promise<string>;
}
export default function fastify(opts?: any): FastifyInstance;
`,
		"npm/fastify-plugin/@v/4.0.0/VERIFIED": `sha512-ZnA=
`,
		"npm/fastify-plugin/@v/4.0.0/package.json": `{"name":"fastify-plugin","version":"4.0.0","main":"index.js","types":"index.d.ts"}`,
		"npm/fastify-plugin/@v/4.0.0/index.js":     ``,
		"npm/fastify-plugin/@v/4.0.0/index.d.ts": `export default function fp<T>(fn: T, opts?: any): T;
`,
	}},
	"fastify-namespace": {files: map[string]string{
		"package.json":  `{"name":"m","dependencies":{"fastify":"4.26.0","fastify-plugin":"4.0.0"}}`,
		"tsconfig.json": `{"compilerOptions":{"strict":true,"target":"es2022","module":"commonjs","esModuleInterop":true},"include":["src/**/*"]}`,
		"src/types/f.d.ts": `import { FastifyInstance, RawServerDefault, RawRequestDefaultExpression, RawReplyDefaultExpression, FastifyBaseLogger, FastifyTypeProviderDefault } from "fastify";
declare global {
  type Prov = FastifyInstance<RawServerDefault, RawRequestDefaultExpression<RawServerDefault>, RawReplyDefaultExpression<RawServerDefault>, Readonly<FastifyBaseLogger>, FastifyTypeProviderDefault>;
}
`,
		"src/auth.ts": `import { FastifyReply, FastifyRequest, HookHandlerDoneFunction } from "fastify";
export const verify = (modes: string[]) => (req: FastifyRequest, _res: FastifyReply, done: HookHandlerDoneFunction) => {
  if (!req.headers.auth) throw new Error("no");
  done();
};
export const superAdmin = (req: FastifyRequest, _res: FastifyReply, done: HookHandlerDoneFunction) => {
  if (req.headers.admin) return done();
  throw new Error("no");
};
export const named = async (req: FastifyRequest) => { await req.jwtVerify(); };
export const quiet = async (req: FastifyRequest) => { console.log(req.headers.host); };
`,
		"src/r.ts": `import { named, quiet, superAdmin, verify } from "./auth";
export const registerA = async (server: Prov) => {
  server.route({
    method: "POST",
    url: "/",
    onRequest: verify(["jwt"]),
    handler: async (req) => { return 1; }
  });
  server.get("/b", async () => 2);
  server.route({
    method: "GET",
    url: "/admin",
    onRequest: (req, res, done) => {
      verify(["jwt"])(req, res, () => {
        superAdmin(req, res, done);
      });
    },
    handler: async (req) => { return 1; }
  });
  server.route({ method: "GET", url: "/named", preHandler: named, handler: async () => 1 });
  server.route({ method: "GET", url: "/quiet", preHandler: [quiet], onResponse: verify(["jwt"]), handler: async () => 1 });
};
export const registerAll = async (server: Prov) => {
  await server.register(registerA, { prefix: "/all" });
};
`,
		"src/main.ts": `import Fastify from "fastify";
import { registerAll } from "./r";
const app = Fastify();
app.register(async (v1) => {
  await v1.register(registerAll, { prefix: "/in" });
}, { prefix: "/v1" });
app.listen({ port: 1 });
`,
		"package-lock.json": `{"name":"m","lockfileVersion":3,"packages":{"":{"name":"m"},"node_modules/fastify":{"version":"4.26.0","resolved":"https://registry.npmjs.org/fastify/-/fastify-4.26.0.tgz","integrity":"sha512-ZmFzdA=="},"node_modules/fastify-plugin":{"version":"4.0.0","resolved":"https://registry.npmjs.org/fastify-plugin/-/fastify-plugin-4.0.0.tgz","integrity":"sha512-ZnA="}}}`,
		"src/types/jwt.d.ts": `import "fastify";
declare module "fastify" {
  interface FastifyRequest { jwtVerify(): Promise<void> }
}
`,
	}, libraries: map[string]string{
		"npm/fastify/@v/4.26.0/VERIFIED": `sha512-ZmFzdA==
`,
		"npm/fastify/@v/4.26.0/package.json": `{"name":"fastify","version":"4.26.0","main":"index.js","types":"index.d.ts"}`,
		"npm/fastify/@v/4.26.0/index.js":     ``,
		"npm/fastify/@v/4.26.0/index.d.ts": `import { FastifyBaseLogger, FastifyInstance, FastifyReply, FastifyRequest, FastifyTypeProviderDefault, HookHandlerDoneFunction, RawReplyDefaultExpression, RawRequestDefaultExpression, RawServerDefault } from "./types";
declare namespace fastify {
  export type { FastifyBaseLogger, FastifyInstance, FastifyReply, FastifyRequest as Req, FastifyRequest, FastifyTypeProviderDefault, HookHandlerDoneFunction, RawReplyDefaultExpression, RawRequestDefaultExpression, RawServerDefault };
}
declare function fastify(opts?: any): FastifyInstance;
export = fastify;
`,
		"npm/fastify-plugin/@v/4.0.0/VERIFIED": `sha512-ZnA=
`,
		"npm/fastify-plugin/@v/4.0.0/package.json": `{"name":"fastify-plugin","version":"4.0.0","main":"index.js","types":"index.d.ts"}`,
		"npm/fastify-plugin/@v/4.0.0/index.js":     ``,
		"npm/fastify-plugin/@v/4.0.0/index.d.ts": `export default function fp<T>(fn: T, opts?: any): T;
`,
		"npm/fastify/@v/4.26.0/types.d.ts": `import * as http from "node:http";
export type RawServerBase = http.Server;
export type RawServerDefault = http.Server;
export type RawRequestDefaultExpression<S extends RawServerBase> = http.IncomingMessage;
export type RawReplyDefaultExpression<S extends RawServerBase> = http.ServerResponse;
export interface FastifyBaseLogger { info(s: string): void }
export interface FastifyTypeProviderDefault {}
export interface FastifyRequest { headers: any }
export interface FastifyReply { send(x: any): any }
export type HookHandlerDoneFunction = (e?: Error) => void;
export type Handler = (req: any, reply: any) => any;
export interface FastifyInstance<A extends RawServerBase = RawServerDefault, B = RawRequestDefaultExpression<A>, C = RawReplyDefaultExpression<A>, L extends FastifyBaseLogger = FastifyBaseLogger, T = FastifyTypeProviderDefault> {
  get(path: string, handler: Handler): FastifyInstance;
  get(path: string, opts: any, handler: Handler): FastifyInstance;
  post(path: string, handler: Handler): FastifyInstance;
  post(path: string, opts: any, handler: Handler): FastifyInstance;
  route(opts: any): FastifyInstance;
  addHook(name: string, hook: (req: any, reply: any) => any): FastifyInstance;
  register: FastifyRegister<FastifyInstance>;
  listen(opts: any): Promise<string>;
}
export type FastifyPluginCallback<O = {}, S extends RawServerBase = RawServerDefault> = (instance: FastifyInstance<S>, opts: O, done: (e?: Error) => void) => void;
export type FastifyPluginAsync<O = {}, S extends RawServerBase = RawServerDefault> = (instance: FastifyInstance<S>, opts: O) => Promise<void>;
export interface FastifyRegister<T = void, R extends RawServerBase = RawServerDefault> {
  <O, S extends RawServerBase = R>(plugin: FastifyPluginCallback<O, S>, opts: O): T;
  <O, S extends RawServerBase = R>(plugin: FastifyPluginAsync<O, S>, opts: O): T;
}
`,
	}},
	"express": {files: map[string]string{
		"package.json": `{"name":"m","dependencies":{"express":"^4.18.0"}}`,
		"m.ts": `import express from "express";
function hc(req: any, res: any) { res.send("c"); }
async function logs(req: any, res: any, next: any) { await fetch("x"); console.log("x"); next(); }
async function throws(req: any, res: any, next: any) { if (!req.a) throw new Error("x"); next(); }
function answers(req: any, res: any, next: any) { if (!req.a) { res.status(401).end(); return; } next(); }
function errs(req: any, res: any, next: any) { if (!req.a) return next(new Error("x")); next(); }
function later(req: any, res: any, next: any) { setTimeout(() => { next(); }, 1); }
function laterNo(req: any, res: any, next: any) { check(req, (e: any) => { if (e) { res.status(401).end(); return; } next(); }); }
declare function check(r: any, cb: (e: any) => void): void;
function helper(req: any, res: any, next: any) { return answers(req, res, next); }
function outside(req: any, res: any, next: any) { return (globalThis as any).pass(req, res, next); }
function tries(req: any, res: any, next: any) { try { check(req, () => {}); next(); } catch (e) { res.status(401).end(); } }
function callsThrow(req: any, res: any, next: any) { must(req); next(); }
function must(r: any) { if (!r.a) throw new Error("no"); }
function factory(role: string) { return (req: any, res: any, next: any) => { if (req.role !== role) { res.end(); } else { next(); } }; }
function around(h: any) { return (req: any, res: any) => { console.log(1); h(req, res); }; }
const e = express();
e.get("/logs", logs, hc); e.get("/throws", throws, hc); e.get("/answers", answers, hc); e.get("/errs", errs, hc);
e.get("/later", later, hc); e.get("/laterNo", laterNo, hc); e.get("/helper", helper, hc); e.get("/outside", outside, hc); e.get("/tries", tries, hc);
e.get("/callsThrow", callsThrow, hc); e.get("/factory", factory("a"), hc); e.get("/around", around(hc)); e.use(express.json()); e.get("/json", hc);
e.listen(3000);
`,
	}},
	"go": {files: map[string]string{
		"go.mod": `module example.com/m

go 1.22

require (
	github.com/go-chi/chi/v5 v5.2.5
	github.com/gin-gonic/gin v1.10.0
)
`,
		"m.go": `package m

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func h(w http.ResponseWriter, r *http.Request) {}
func key(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x") == "" {
			http.Error(w, "no", 401)
			return
		}
		next.ServeHTTP(w, r)
	})
}
func logs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		println(r.URL.Path)
		next.ServeHTTP(w, r)
	})
}
func pass(next http.Handler) http.Handler { return next }

type auth struct{ role string }

func (a *auth) Need(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.role == "" {
			w.WriteHeader(401)
			return
		}
		next(w, r)
	}
}

func App(a *auth) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.With(key).Get("/key", h)
	r.With(logs, pass).Get("/logs", h)
	r.Get("/need", a.Need(h))
	return r
}

func gkey(c *gin.Context) {
	if c.GetHeader("x") == "" {
		c.AbortWithStatus(401)
		return
	}
	c.Next()
}
func glog(c *gin.Context) { println("x") }
func gh(c *gin.Context)   {}

func Gin() *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery(), glog)
	r.GET("/g", gkey, gh)
	r.GET("/open", gh)
	return r
}
`,
	}},
	"axum": {files: map[string]string{
		"Cargo.toml": `[package]
name = "m"
version = "0.1.0"
edition = "2021"
[dependencies]
axum = "0.7"
tower = "0.5"
`,
		"src/lib.rs": `use axum::{routing::get, Router, extract::Request, middleware::{self, Next}, response::{IntoResponse, Response}, http::StatusCode};
use tower::ServiceBuilder;
async fn key(r: Request, n: Next) -> Response { if r.headers().get("k").is_none() { return StatusCode::UNAUTHORIZED.into_response(); } n.run(r).await }
async fn log(r: Request, n: Next) -> Response { let a = n.run(r).await; a }
async fn outer(r: Request, n: Next) -> Response { n.run(r).await }
async fn h() -> &'static str { "h" }
async fn teapot() -> &'static str { "t" }
pub fn built() -> Router {
    Router::new().route("/built", get(h)).layer(ServiceBuilder::new().layer(middleware::from_fn(log)).layer(middleware::from_fn(key)))
}
pub fn chosen(path: &str) -> Router {
    let routes = Router::new().route("/chosen", get(h));
    let routes = if path.is_empty() { routes } else { Router::new().nest(path, routes) };
    routes.fallback(teapot).layer(middleware::from_fn(outer))
}
pub fn fell() -> Router {
    Router::new().route("/fell", get(h)).fallback(teapot).with_state(()).layer(middleware::from_fn(outer))
}
struct Held(Vec<u8>);
impl Drop for Held { fn drop(&mut self) {} }
async fn shape(r: Request, n: Next) -> Response {
    let held = Held(vec![1]);
    let response = n.run(r).await;
    if response.status().is_success() { return response; }
    let _ = held.0.len();
    let detail = axum::body::to_bytes(response.into_body(), 100)
        .await
        .map(|b| String::from_utf8_lossy(&b).trim().to_string())
        .unwrap_or_default();
    detail.into_response()
}
pub fn shaped() -> Router {
    Router::new().route("/shaped", get(h)).layer(middleware::from_fn(shape))
}
`,
		"Cargo.lock": `version = 3

[[package]]
name = "m"
version = "0.1.0"
dependencies = [
 "axum",
 "tower",
]

[[package]]
name = "axum"
version = "0.7.9"
source = "registry+https://github.com/rust-lang/crates.io-index"

[[package]]
name = "tower"
version = "0.5.2"
source = "registry+https://github.com/rust-lang/crates.io-index"
`,
	}},
}

// frontRows are the routes of h as "METHOD path: what is in front", each with "!" where it can refuse, "?" where that is not known,
// and the lines where it does.
func frontRows(t *testing.T, h *heldfixture.Held) []string {
	t.Helper()
	require.Empty(t, h.Failed)
	var v struct {
		Routes struct {
			Rows []struct {
				Method, Path string
				Front        []struct {
					Function *struct{ Name string }
					Library  string
					Place    string
					Refuses  *bool
					Where    []string
				}
				MiddlewareComplete bool
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ routes { rows(first: 100) { method path front { function { name } library place refuses where } middlewareComplete } } }`, &v)
	var out []string
	for _, r := range v.Routes.Rows {
		if strings.HasPrefix(r.Path, "<server") {
			continue
		}
		s := r.Method + " " + r.Path + ":"
		for _, f := range r.Front {
			name := "library " + f.Library
			if f.Function != nil {
				parts := strings.Split(path.Base(f.Function.Name), ".")
				name = strings.Join(parts[max(0, len(parts)-2):], ".")
			}
			require.NotEmpty(t, f.Place)
			s += " " + name
			switch {
			case f.Refuses == nil:
				s += "?"
			case *f.Refuses:
				s += "!"
			}
			for _, w := range f.Where {
				s += " " + path.Base(w)
			}
		}
		if r.MiddlewareComplete {
			s += " | complete"
		}
		out = append(out, s)
	}
	return out
}

// Each route names what certainly runs in front of it, and of each whether it can refuse and where: a function that logs is no check.
func TestRouteFront(t *testing.T) {
	for name, p := range frontPrograms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var h *heldfixture.Held
			if p.libraries != nil {
				h = heldfixture.HoldLibraries(t, p.files, p.libraries)
			} else {
				h = heldfixture.Hold(t, p.files)
			}
			require.ElementsMatch(t, frontWant[name], frontRows(t, h))
		})
	}
}

// frontWant are the rows read off the programs. django: dispatch and permission_classes of a view's class, its mixins and decorators,
// also where views.py has them and urls.py names the view. nestjs-applications: each application has the guard its own modules provide.
// starlette-ways: what is in front on some ways alone, or comes from a call, is not claimed, and no list but one is complete.
// django-held, starlette-held, fastify-namespace: the library's source is there, and names the same things otherwise. fastify: a hook of
// onResponse is none in front, one registered after the route is; fastify-plugin: the plugin's own hook is not followed.
var frontWant = map[string][]string{
	"axum": {
		"Get /built: lib.log lib.key! lib.rs:3",
		"Get /fell: lib.outer",
		"Get /shaped: lib.shape",
		"Get <dynamic>/chosen: lib.outer",
	},
	"django": {
		"Any /a: library django.middleware.common.CommonMiddleware Key.__call__! mw.py:7 mw.Log library django.contrib.auth.mixins.LoginRequiredMixin!",
		"Any /b: library django.middleware.common.CommonMiddleware Key.__call__! mw.py:7 mw.Log Mine.has_permission! perm.py:4",
		"Any /c: library django.middleware.common.CommonMiddleware Key.__call__! mw.py:7 mw.Log Mine.has_permission! perm.py:4",
		"Any /d: library django.middleware.common.CommonMiddleware Key.__call__! mw.py:7 mw.Log library rest_framework.decorators.api_view Mine.has_permission! perm.py:4",
		"Any /f: library django.middleware.common.CommonMiddleware Key.__call__! mw.py:7 mw.Log Base.dispatch! views.py:25",
		"Any /g: library django.middleware.common.CommonMiddleware Key.__call__! mw.py:7 mw.Log views.log library django.contrib.auth.decorators.login_required!",
		"Get /e: library django.middleware.common.CommonMiddleware Key.__call__! mw.py:7 mw.Log library django.contrib.auth.decorators.login_required!",
	},
	"django-held": { // the source of the library is there; /odd, /group: what the class extends is not read, which a note says
		"Any /^api/generic/: library django.middleware.common.CommonMiddleware library rest_framework.permissions.IsAuthenticated!",
		"Any /^api/mixed/: library django.middleware.common.CommonMiddleware",
		"Any /^api/search/: library django.middleware.common.CommonMiddleware library rest_framework.permissions.IsAuthenticated!",
		"Any /group/: library django.middleware.common.CommonMiddleware",
		"Any /odd/: library django.middleware.common.CommonMiddleware",
		"Any /plain/: library django.middleware.common.CommonMiddleware library rest_framework.permissions.IsAuthenticated!",
	},
	"express": {
		"Get /answers: ts.answers! m.ts:5",
		"Get /around: ts.around",
		"Get /callsThrow: ts.callsThrow! m.ts:13",
		"Get /errs: ts.errs! m.ts:6",
		"Get /factory: factory.func1! m.ts:15",
		"Get /helper: ts.helper! m.ts:10",
		"Get /json:",
		"Get /later: ts.later",
		"Get /laterNo: ts.laterNo! m.ts:8",
		"Get /logs: ts.logs",
		"Get /outside: ts.outside? m.ts:11",
		"Get /throws: ts.throws! m.ts:4",
		"Get /tries: ts.tries! m.ts:12",
	},
	"fastapi": {
		"Get /a: m.key! m.py:6 | complete",
		"Get /b: m.key! m.py:6 m.sub m.db | complete",
		"Get /v1/r: m.key! m.py:6 | complete",
		"Post /admin/c: m.db | complete",
	},
	"fastapi-classes": {
		"Get /a: library ?",
		"Get /b: Page.__init__! m.py:6 | complete",
		"Get /c: Plain.__init__",
		"Get /d: Callable.__call__! m.py:13",
		"Get /e: library ?",
	},
	"fastapi-refusals": {
		"Get /helper: m.helper? m.py:9 | complete",
		"Get /library: m.library? m.py:5 | complete",
		"Get /logs: m.logs | complete",
		"Get /narrow: m.narrow? m.py:22 | complete",
		"Get /refuses: m.refuses! m.py:14 | complete",
		"Get /swallows: m.swallows | complete",
	},
	"fastify": {
		"Get /b: ts.log ts.key! m.ts:3 | complete",
		"Get /bs: ts.log ts.log ts.key! m.ts:3 | complete",
		"Get /r: ts.log ts.key! m.ts:3 | complete",
		"Get /v1/a: ts.log ts.need! api.ts:2",
		"Post /admin/c: ts.log | complete",
	},
	"fastify-global-type": {
		"Get /v1/all/admin: registerA.onRequest! r.ts:14",
		"Get /v1/all/b:",
		"Get /v1/all/named: ts.named? auth.ts:10",
		"Get /v1/all/quiet: ts.quiet",
		"Post /v1/all/: verify.func2! auth.ts:3",
	},
	"fastify-namespace": {
		"Get /v1/in/all/admin: registerA.onRequest! r.ts:14",
		"Get /v1/in/all/b:",
		"Get /v1/in/all/named: ts.named? auth.ts:10",
		"Get /v1/in/all/quiet: ts.quiet",
		"Post /v1/in/all/: verify.func2! auth.ts:3",
	},
	"fastify-plugin": {
		"Get /a:",
		"Get /b: ts.log ts.key! m.ts:4",
		"Get /bs: ts.log ts.log ts.key! m.ts:4",
		"Get /r: ts.log ts.key! m.ts:4",
		"Post /admin/c: ts.log",
	},
	"go": {
		"Get /g: library github.com/gin-gonic/gin.Recovery m.glog m.gkey! m.go:52",
		"Get /key: library github.com/go-chi/chi/v5/middleware.Logger m.key! m.go:15",
		"Get /logs: library github.com/go-chi/chi/v5/middleware.Logger m.logs m.pass",
		"Get /need: library github.com/go-chi/chi/v5/middleware.Logger auth.Need! m.go:34",
		"Get /open: library github.com/gin-gonic/gin.Recovery m.glog",
	},
	"nestjs": {
		"Get /x/a: All.canActivate Glob.canActivate! m.ts:5 Key.canActivate! m.ts:3 | complete",
		"Get /y/b: All.canActivate Glob.canActivate! m.ts:5 Key.canActivate! m.ts:3 | complete",
		"Post /x/c: All.canActivate Glob.canActivate! m.ts:5 | complete",
	},
	"nestjs-applications": {
		"Get /x/a: Key.canActivate! guards.ts:2",
		"Get /y/b: Maint.canActivate! guards.ts:3 | complete",
	},
	"nestjs-standard": {
		"Get /x/a: All.canActivate Key.canActivate! m.ts:4 | complete",
		"Get /z/d: All.canActivate Through.canActivate! m.ts:14 Caught.canActivate | complete",
		"Post /x/c: All.canActivate | complete",
	},
	"starlette": {
		"Get /a: Key.dispatch! m.py:10 Raw.__call__",
		"Get /b: Key.dispatch! m.py:10 Raw.__call__ library starlette.authentication.requires!",
		"Post /admin/c: | complete",
		"Post /x/c: Key.dispatch! m.py:10 Raw.__call__ | complete",
	},
	"starlette-held": {
		"Get /always: Key.__call__! m.py:10",
		"Get /made:",
		"Get /maybe:",
		"Get /none:",
		"Get /object:",
		"Get /part:",
		"Get /top:",
		"Get /wrapped: Key.__call__! m.py:10",
	},
	"starlette-ways": {
		"Get /always: Key.__call__! m.py:10",
		"Get /made:",
		"Get /maybe:",
		"Get /none:",
		"Get /object:",
		"Get /part:",
		"Get /wrapped: Key.__call__! m.py:10",
	},
}
