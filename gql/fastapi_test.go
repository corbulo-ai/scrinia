package gql_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// fastapiHelper is an application whose routers are all put on it by one function of its own, with the path and the dependencies each
// call gives; its paths are constants of another module, its handlers have a wrapper between them and their route.
var fastapiHelper = map[string]string{
	"consts.py": `from typing import Final
PREFIX: Final = "/v1"
PLAIN = "/plain"
TYPED: str = "/typed"
`,
	"meta.py": `from collections.abc import Sequence
from fastapi import APIRouter, FastAPI, params
def include(app: FastAPI, router: APIRouter, category, *, prefix: str = "", dependencies: Sequence[params.Depends] | None = None) -> None:
    app.include_router(router, prefix=prefix, dependencies=dependencies)
`,
	"auth.py": `from fastapi import HTTPException
async def key_auth(t: str):
    raise HTTPException(401)
async def gate(t: str):
    raise HTTPException(404)
`,
	"r.py": `from typing import Annotated, Final, TypeAlias
from fastapi import APIRouter, Depends
from auth import key_auth
from consts import PREFIX, PLAIN, TYPED
Caller: TypeAlias = Annotated[str, Depends(key_auth)]
Bare = Annotated[str, Depends(key_auth)]
cache: Final = APIRouter(prefix="/cache")
@cache.get("/ping")
async def ping(): return 1
@cache.get("")
async def root(): return 1
@cache.get("/alias")
async def alias(c: Caller): return 1
@cache.get("/bare")
async def bare(c: Bare): return 1
@cache.get("/inline")
async def inline(c: Annotated[str, Depends(key_auth)]): return 1
v1: Final = APIRouter(prefix=PREFIX)
@v1.get(PLAIN)
async def plain(): return 1
@v1.get(TYPED + "/x")
async def typed(): return 1
@v1.get(f"{TYPED}/y")
async def typed2(): return 1
`,
	"main.py": `from fastapi import FastAPI, Depends
from meta import include
from auth import gate
from r import cache, v1
from wrapped import r
app = FastAPI()
include(app, cache, 1)
include(app, v1, 2, prefix="/chat", dependencies=[Depends(gate)])
include(app, r, 3)
from lazy import below, later, made
include(app, made(), 4)
include(app, below, 5)
later(app, "/later", True)
`,
	"wrapped.py": `from functools import wraps
from typing import Annotated
from fastapi import APIRouter, Depends
from auth import key_auth
def timed(f):
    @wraps(f)
    async def wrapper(*args, **kwargs):
        return await f(*args, **kwargs)
    return wrapper
def around(f, *, log):
    @wraps(f)
    async def wrapper(*args, **kwargs):
        return await f(*args, **kwargs)
    return wrapper
def logged(f):
    return around(f, log=True)
r = APIRouter()
@r.get("/w/nested")
@logged
async def nested(c: str = Depends(key_auth)): return 1
@r.get("/w/param")
@timed
async def param(c: str = Depends(key_auth)): return 1
@r.get("/w/alias")
@timed
async def alias(c: Annotated[str, Depends(key_auth)]): return 1
if True:
    @r.get("/w/inif")
    @timed
    async def inif(c: str = Depends(key_auth)): return 1
`,
	"lazy.py": `from typing import Final
from fastapi import APIRouter, Depends, FastAPI
from auth import key_auth
from meta import include
def made():
    r = APIRouter()
    @r.get("/warm")
    async def warm(): return 1
    return r
if True:
    below: Final = APIRouter(prefix="/below")
    @below.get("/if")
    async def inif(): return 1
def add(app: FastAPI, path, endpoint, dependencies=None):
    app.add_api_route(path=path, endpoint=endpoint, dependencies=dependencies)
def later(app: FastAPI, path, auth: bool):
    dependencies = None
    if auth:
        dependencies = [Depends(key_auth)]
    Helpers.exact(app, path, dependencies)
class Helpers:
    @staticmethod
    def exact(app: FastAPI, path, dependencies):
        add(app=app, path=path, endpoint=warm2, dependencies=dependencies)
async def warm2(): return 1
`,
}

// fastapiForms puts a route in every way FastAPI and Starlette have, on applications and routers, included, included twice and mounted.
var fastapiForms = map[string]string{
	"auth.py": `from fastapi import HTTPException, Request, Security
from fastapi.security import APIKeyHeader
header = APIKeyHeader(name="Authorization", auto_error=False)
async def key_auth(request: Request, api_key: str = Security(header)):
    if not api_key:
        raise HTTPException(401)
    return api_key
async def note(request: Request):
    print(request.url)
`,
	"sub.py": `from fastapi import APIRouter, Depends
from auth import key_auth, note
router = APIRouter(prefix="/sub", tags=["x"], dependencies=[Depends(note)])
@router.get("/one")
@router.get("/uno", include_in_schema=False)
async def one(): return 1
@router.post("/two", dependencies=[Depends(key_auth)])
async def two(): return 2
@router.api_route("/three", methods=["PUT", "PATCH"])
async def three(user=Depends(key_auth)): return 3
open_router = APIRouter()
@open_router.get("/bare")
async def bare(): return 0
@open_router.websocket("/ws")
async def ws(websocket): await websocket.accept()
@open_router.websocket("/ws2")
async def ws2(websocket, user=Depends(key_auth)): await websocket.accept()
`,
	"main.py": `from contextlib import asynccontextmanager
from fastapi import APIRouter, Depends, FastAPI, Request, Security
from starlette.applications import Starlette
from starlette.routing import Route
from starlette.responses import Response
from auth import key_auth, note
from sub import router as sub_router, open_router
class Log:
    def __init__(self, app): self.app = app
    async def __call__(self, scope, receive, send): await self.app(scope, receive, send)
app = FastAPI(title="x", docs_url="/docs", root_path="/root")
app.add_middleware(Log)
@app.middleware("http")
async def timer(request: Request, call_next):
    return await call_next(request)
@app.get("/health")
async def health(): return 1
@app.get("/secured")
async def secured(user=Security(key_auth, scopes=["a"])): return 1
@app.post("/a", tags=["t"], dependencies=[Depends(key_auth)])
@app.post("/v1/a", dependencies=[Depends(key_auth)])
@app.post("/engines/{model:path}/a", dependencies=[Depends(key_auth)])
async def a(request: Request): return 1
app.include_router(sub_router)
app.include_router(sub_router, prefix="/again", dependencies=[Depends(key_auth)])
app.include_router(open_router)
async def added(): return 1
app.add_api_route("/added", added, methods=["POST"], dependencies=[Depends(key_auth)])
app.add_api_route("/added-open", added)
for path in ["/l1", "/l2"]:
    app.add_api_route(path=path, endpoint=added, methods=["GET"])
def passthrough(app: FastAPI, path: str, auth: bool):
    deps = [Depends(key_auth)] if auth else None
    app.add_api_route(path=path, endpoint=added, methods=["GET", "POST"], dependencies=deps)
for e in load():
    passthrough(app, e["path"], e["auth"])
async def inner(request): return Response("x")
app.mount("/mcp", Starlette(routes=[Route("/tools", inner)]))
sub_app = FastAPI()
@sub_app.get("/in")
async def inside(): return 1
app.mount("/suba", sub_app)
`,
}

// Each router has the prefix and the dependencies of the call that puts it on the application, not those of another call; a route with
// nothing in front is told from one of which that is not known.
func TestFastAPIHelper(t *testing.T) {
	const key, gate = "auth.key_auth! auth.py:3", "auth.gate! auth.py:5"
	// a router made in a function or below an if; /later is registered by a call of the program's own, and says that its front is not read
	require.ElementsMatch(t, []string{
		"Get /cache/ping: | complete",
		"Get /cache: | complete",
		"Get /cache/alias: " + key + " | complete",
		"Get /cache/bare: " + key + " | complete",
		"Get /cache/inline: " + key + " | complete",
		"Get /chat/v1/plain: " + gate + " | complete",
		"Get /chat/v1/typed/x: " + gate + " | complete",
		"Get /chat/v1/typed/y: " + gate + " | complete",
		"Get /warm: | complete",
		"Get /below/if: | complete",
		"Get /later:",
		"Get /w/nested: " + key + " wrapped.logged | complete",
		"Get /w/param: " + key + " wrapped.timed | complete",
		"Get /w/alias: " + key + " wrapped.timed | complete",
		"Get /w/inif: " + key + " wrapped.timed | complete",
	}, frontRows(t, heldfixture.Hold(t, fastapiHelper)))
}

// Every form of a route is one, with its methods, under the prefixes of its router and of where that is included or mounted.
func TestFastAPIForms(t *testing.T) {
	h := heldfixture.Hold(t, fastapiForms)
	const all = " Log.__call__ main.timer"
	const key = all + " library fastapi.security.APIKeyHeader auth.key_auth! auth.py:6"
	require.ElementsMatch(t, []string{
		"Get /health:" + all, "Get /secured:" + key,
		"Post /a:" + key, "Post /v1/a:" + key, "Post /engines/{model:path}/a:" + key,
		"Get /again/sub/one:" + all + " auth.note", "Get /again/sub/uno:" + all + " auth.note",
		"Post /again/sub/two:" + all + " auth.note library fastapi.security.APIKeyHeader auth.key_auth! auth.py:6",
		"Put /again/sub/three:" + all + " auth.note library fastapi.security.APIKeyHeader auth.key_auth! auth.py:6",
		"Patch /again/sub/three:" + all + " auth.note library fastapi.security.APIKeyHeader auth.key_auth! auth.py:6",
		"Get /bare:" + all, "Get /ws:" + all, "Get /ws2:" + key,
		"Post /added:" + key, "Get /added-open:" + all,
		"Get <dynamic>:" + all, // of the loop
		"Get <dynamic>:" + all, "Post <dynamic>:" + all,
		"Get /mcp/tools:" + all, "Get /suba/in:" + all,
	}, frontRows(t, h))
	var v struct {
		Routes struct {
			Rows []struct {
				Path, Place string
				Paths       []string
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ routes { rows(first: 100) { path paths place } } }`, &v)
	paths := map[string][]string{}
	for _, r := range v.Routes.Rows {
		paths[r.Path] = r.Paths
	}
	require.Equal(t, []string{"/again/sub/one", "/sub/one"}, paths["/again/sub/one"])
	require.Equal(t, []string{"/health"}, paths["/health"])
}

// A variable that is annotated has the type of its value as one without an annotation does: Final names no type, and Final[T] and
// Annotated[T, …] name T. Of a module, of a function and of an object.
func TestAnnotatedVariables(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"m.py": `from typing import Annotated, Final
from fastapi import APIRouter, Depends, FastAPI
app = FastAPI()
router: Final = APIRouter()
typed: Final[APIRouter] = APIRouter()
plain: APIRouter = APIRouter()
@router.get("/final")
def a(): return 1
@typed.get("/typed")
def b(): return 1
@plain.get("/plain")
def c(): return 1
app.include_router(router)
app.include_router(typed)
app.include_router(plain)

class Store:
    def put(self): return 1
store: Final = Store()
class Holder:
    kept: Final[Store] = Store()
    def __init__(self, s: Annotated[Store, "x"]):
        self.a: Final = Store()
        self.b: Final = s
    def run(self):
        self.a.put()
        self.b.put()
def local(s: Annotated[Store, "x"]):
    l: Final = Store()
    l.put()
    s.put()
    store.put()
`})
	require.ElementsMatch(t, []string{"Get /final: | complete", "Get /typed: | complete", "Get /plain: | complete"}, frontRows(t, h))
	var v struct {
		Functions struct {
			Rows []struct {
				Callers struct{ Rows []struct{ Place string } }
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ functions(named: "Store.put") { rows { callers { rows { place } } } } }`, &v)
	var places []string
	for _, r := range v.Functions.Rows[0].Callers.Rows {
		places = append(places, r.Place)
	}
	require.ElementsMatch(t, []string{"m.py:26", "m.py:27", "m.py:30", "m.py:31", "m.py:32"}, places)
}

// Why it is not certain what stands in front is said once for the whole list, with the number of its routes, the middleware and the
// condition it is under.
func TestRoutesOpen(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"m.py": `import os
from fastapi import FastAPI
class Extra:
    def __init__(self, app): self.app = app
    async def __call__(self, scope, receive, send): await self.app(scope, receive, send)
app = FastAPI()
@app.get("/a")
def a(): return 1
@app.get("/b")
def b(): return 1
if os.environ.get("EXTRA"):
    app.add_middleware(Extra)
other = FastAPI()
@other.get("/c")
def c(): return 1
`})
	type open struct {
		Reason, Place string
		Routes        int
	}
	var v struct {
		Routes struct {
			MiddlewareOpen []open
			Rows           []struct {
				Path               string
				MiddlewareComplete bool
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ routes { middlewareOpen { reason routes place } rows { path middlewareComplete } } }`, &v)
	require.Equal(t, []open{{Reason: "in front only when it is registered: Extra, under the condition at m.py:11", Place: "m.py:12", Routes: 2}}, v.Routes.MiddlewareOpen)
	for _, r := range v.Routes.Rows {
		require.Equal(t, r.Path == "/c", r.MiddlewareComplete, r.Path)
	}
}

// As TestFastAPIHelper, where FastAPI is read from its source: a router is then an object its class makes, and each call of the helper
// still has its own path and dependencies.
func TestFastAPIHelperLibrarySource(t *testing.T) {
	h := heldfixture.HoldLibraries(t, map[string]string{
		"pyproject.toml": `[project]
name = "m"
version = "0.1.0"
dependencies = ["fastapi"]
`,
		"uv.lock": `version = 1
requires-python = ">=3.10"

[[package]]
name = "m"
version = "0.1.0"
source = { virtual = "." }
dependencies = [{ name = "fastapi" }]

[[package]]
name = "fastapi"
version = "0.115.0"
source = { registry = "https://pypi.org/simple" }
`,
		"meta.py": fastapiHelper["meta.py"],
		"auth.py": fastapiHelper["auth.py"],
		"main.py": `from typing import Final
from fastapi import APIRouter, Depends, FastAPI
from auth import gate
from meta import include
app = FastAPI()
plain: Final = APIRouter()
@plain.get("/a")
async def a(): return 1
chat = APIRouter(prefix="/v1")
@chat.get("/b")
async def b(): return 1
include(app, plain, 1)
include(app, chat, 2, prefix="/chat", dependencies=[Depends(gate)])
`}, map[string]string{
		"pypi/fastapi/@v/0.115.0/VERIFIED": "sha256:a86dd39d14bb45f85a3d18525215a9ef0cfd1f192ac793220e72598c90335f0c\n",
		"pypi/fastapi/@v/0.115.0/fastapi/__init__.py": `from .applications import FastAPI as FastAPI
from .exceptions import HTTPException as HTTPException
from .param_functions import Depends as Depends
from .routing import APIRouter as APIRouter
`,
		"pypi/fastapi/@v/0.115.0/fastapi/exceptions.py": `class HTTPException(Exception):
    def __init__(self, status_code, detail=None):
        self.status_code = status_code
`,
		"pypi/fastapi/@v/0.115.0/fastapi/params.py": `class Depends:
    def __init__(self, dependency=None):
        self.dependency = dependency
`,
		"pypi/fastapi/@v/0.115.0/fastapi/param_functions.py": `from . import params
def Depends(dependency=None):
    return params.Depends(dependency)
`,
		"pypi/fastapi/@v/0.115.0/fastapi/routing.py": `class APIRouter:
    def __init__(self, *, prefix="", dependencies=None):
        self.prefix = prefix
        self.routes = []
        self.dependencies = list(dependencies or [])
    def get(self, path, *, dependencies=None):
        def decorator(func):
            self.routes.append((path, func))
            return func
        return decorator
    def include_router(self, router, *, prefix="", dependencies=None):
        for r in router.routes:
            self.routes.append(r)
`,
		"pypi/fastapi/@v/0.115.0/fastapi/applications.py": `from . import routing
class FastAPI:
    def __init__(self, *, dependencies=None):
        self.router = routing.APIRouter(dependencies=dependencies)
    def include_router(self, router, *, prefix="", dependencies=None):
        self.router.include_router(router, prefix=prefix, dependencies=dependencies)
`,
	})
	rows := frontRows(t, h)
	require.Len(t, rows, 2)
	require.Contains(t, strings.Join(rows, "\n"), "Get /a:")
	require.Contains(t, strings.Join(rows, "\n"), "Get /chat/v1/b: auth.gate! auth.py:5")
}
