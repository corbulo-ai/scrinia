package python

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Library identity. A name bound to a module outside the repository, or to a member of one, is a library
// reference, named under its module's package so catalogue rules apply where link resolves it: a module function
// os.system is (py:os, system), a builtin len is (py:builtins, len), a method append of a list is (py:builtins,
// list, append). The py: prefix keeps a Python module apart from a Go import path of the same spelling in the one
// shared catalogue (Go has an os package too).

// pyPkg is the catalogue package of Python module mod.
func pyPkg(mod string) string { return "py:" + mod }

// builtinsPkg is the package of Python's builtins module.
var builtinsPkg = pyPkg("builtins")

// libraryType is the type of a library class by its dotted path (module, then class).
func libraryType(dotted string) *ctree.TypeRef {
	i := strings.LastIndex(dotted, ".")
	if i < 0 {
		return ctree.LibraryNamed(builtinsPkg, dotted)
	}
	return ctree.LibraryNamed(pyPkg(dotted[:i]), dotted[i+1:])
}

// librarySym is the library function or variable a dotted path names: its module's package and its name.
func librarySym(kind ctree.SymKind, dotted string) ctree.Sym {
	i := strings.LastIndex(dotted, ".")
	if i < 0 {
		return ctree.Sym{Kind: kind, Pkg: builtinsPkg, Name: dotted}
	}
	return ctree.Sym{Kind: kind, Pkg: pyPkg(dotted[:i]), Name: dotted[i+1:]}
}

// builtinFuncs are the names Python's builtins module binds as functions and classes (3.10), less the exceptions
// (except.go): a call of one that neither the module nor the function binds is the builtin's.
var builtinFuncs = map[string]bool{"abs": true, "aiter": true, "all": true, "anext": true, "any": true, "ascii": true,
	"bin": true, "bool": true, "breakpoint": true, "bytearray": true, "bytes": true, "callable": true, "chr": true,
	"classmethod": true, "compile": true, "complex": true, "delattr": true, "dict": true, "dir": true, "divmod": true,
	"enumerate": true, "eval": true, "exec": true, "filter": true, "float": true, "format": true, "frozenset": true,
	"getattr": true, "globals": true, "hasattr": true, "hash": true, "help": true, "hex": true, "id": true, "input": true,
	"int": true, "isinstance": true, "issubclass": true, "iter": true, "len": true, "list": true, "locals": true,
	"map": true, "max": true, "memoryview": true, "min": true, "next": true, "object": true, "oct": true, "open": true,
	"ord": true, "pow": true, "print": true, "property": true, "range": true, "repr": true, "reversed": true,
	"round": true, "set": true, "setattr": true, "slice": true, "sorted": true, "staticmethod": true, "str": true,
	"sum": true, "super": true, "tuple": true, "type": true, "vars": true, "zip": true, "__import__": true, "__build_class__": true,
	// exit and quit: the site module adds them to builtins when the interpreter starts (it does unless run with -S)
	"exit": true, "quit": true}

// builtinValues are the names Python's builtins module binds (3.10) that are neither functions, classes nor
// exceptions.
var builtinValues = map[string]bool{"Ellipsis": true, "NotImplemented": true, "__debug__": true}

// isBuiltinName reports a name the builtins module binds: a builtin function or class, an exception, or a value.
func isBuiltinName(name string) bool {
	return builtinFuncs[name] || builtinExceptions[name] || builtinValues[name]
}

// libraryClasses are the library classes the translation knows by their dotted path: a call of one makes an
// instance of it, so its methods are named on its class. Python states no class at a call site, so this is the stub
// vocabulary for the builtin containers and the classes the catalogue's packages key on (their rules name them by
// this path whether or not the run reads their library's source); any other library name the run does not resolve
// into library source (library_resolve.go) is called as a function whose result is not typed.
var libraryClasses = map[string]bool{"list": true, "dict": true, "set": true, "frozenset": true, "tuple": true,
	"str": true, "bytes": true, "bytearray": true, "flask.Flask": true, "flask.Blueprint": true, "fastapi.FastAPI": true,
	"fastapi.APIRouter": true, "threading.Lock": true, "threading.RLock": true, "threading.Thread": true,
	"asyncio.TaskGroup": true, "asyncio.AbstractEventLoop": true, "asyncio.BaseEventLoop": true, "queue.Queue": true,
	"queue.LifoQueue": true, "queue.PriorityQueue": true, "queue.SimpleQueue": true, "concurrent.futures.Executor": true,
	"concurrent.futures.ThreadPoolExecutor": true, "concurrent.futures.ProcessPoolExecutor": true, "celery.Celery": true, "rq.Queue": true,
	"huey.Huey": true, "huey.RedisHuey": true, "huey.RedisExpireHuey": true, "huey.PriorityRedisHuey": true,
	"huey.PriorityRedisExpireHuey": true, "huey.SqliteHuey": true, "huey.MemoryHuey": true, "huey.FileHuey": true,
	"apscheduler.schedulers.background.BackgroundScheduler": true, "apscheduler.schedulers.blocking.BlockingScheduler": true,
	"apscheduler.schedulers.asyncio.AsyncIOScheduler": true, "apscheduler.schedulers.gevent.GeventScheduler": true,
	"apscheduler.schedulers.tornado.TornadoScheduler": true, "apscheduler.schedulers.twisted.TwistedScheduler": true,
	"apscheduler.schedulers.qt.QtScheduler": true, "subprocess.Popen": true, "logging.Logger": true, "logging.LoggerAdapter": true,
	"structlog.typing.FilteringBoundLogger": true, "elasticsearch.Elasticsearch": true, "elasticsearch.AsyncElasticsearch": true,
	"opensearchpy.OpenSearch": true, "opensearchpy.AsyncOpenSearch": true,
	"pathlib.Path": true, "pathlib.PosixPath": true, "pathlib.PurePath": true, "io.IOBase": true, "zipfile.ZipFile": true, "tarfile.TarFile": true,
	"socket.socket": true, "http.client.HTTPConnection": true, "http.client.HTTPSConnection": true, "smtplib.SMTP": true, "smtplib.SMTP_SSL": true,
	"requests.Session": true, "django.http.HttpRequest": true, "django.http.QueryDict": true,
	"jinja2.Environment": true, "jinja2.environment.Environment": true, "jinja2.sandbox.SandboxedEnvironment": true,
	"jinja2.sandbox.ImmutableSandboxedEnvironment": true, "django.template.Engine": true, "django.template.engine.Engine": true}

// libraryResults are the library functions the translation knows return an instance of a class of libraryClasses
// (Python 3.12 Library Reference, asyncio Event Loop: get_running_loop, get_event_loop and new_event_loop return an
// event loop, an AbstractEventLoop; logging, getLogger: a Logger; structlog 24 _config.py, get_logger: what the configured
// wrapper class makes, a FilteringBoundLogger by default), so a method called on what they return is named on that class.
var libraryResults = map[string]string{"asyncio.get_running_loop": "asyncio.AbstractEventLoop",
	"asyncio.get_event_loop": "asyncio.AbstractEventLoop", "asyncio.new_event_loop": "asyncio.AbstractEventLoop",
	"logging.getLogger": "logging.Logger", "structlog.get_logger": "structlog.typing.FilteringBoundLogger",
	"structlog.stdlib.get_logger": "structlog.typing.FilteringBoundLogger",
	// 3.12, io: what open gives has the methods of IOBase and of the class below it that the mode makes it
	"open": "io.IOBase", "io.open": "io.IOBase", "os.fdopen": "io.IOBase", "os.popen": "io.IOBase", "codecs.open": "io.IOBase", "gzip.open": "io.IOBase",
	"bz2.open": "io.IOBase", "lzma.open": "io.IOBase", "tempfile.NamedTemporaryFile": "io.IOBase", "tempfile.TemporaryFile": "io.IOBase",
	"tempfile.SpooledTemporaryFile": "io.IOBase", "tarfile.open": "tarfile.TarFile", "pathlib.Path.cwd": "pathlib.Path", "pathlib.Path.home": "pathlib.Path",
	"socket.create_connection": "socket.socket", "requests.session": "requests.Session"}

// libraryMethodResults are the declared results of library classes' methods whose source the run does not read, by
// the class's dotted path (libraryClasses) and the method: a builtin container form (containerType), or "self" for
// the instance itself. Python 3.10 Library Reference, Mapping Types: keys, values and items return views of the
// dictionary's keys, values and (key, value) pairs; Text Sequence Type: split returns a list of the words (iterating
// or indexing what they return takes its elements: a view iterates as a list does); 3.12 asyncio Task Groups:
// async with TaskGroup() as tg binds the group (__aenter__ returns it, an async method: its coroutine's result);
// concurrent.futures, Executor.shutdown: with ThreadPoolExecutor() as e binds the executor;
// subprocess, Popen Objects: with Popen(...) as p binds the process; logging, Logger.getChild gives a logger;
// structlog 24 typing.py: a bound logger's bind, unbind, try_unbind and new give one of its class.
var libraryMethodResults = map[string]string{"dict.keys": "list", "dict.values": "list", "dict.items": "list",
	"str.split": "list", "asyncio.TaskGroup.__aenter__": "self", "concurrent.futures.Executor.__enter__": "self",
	"concurrent.futures.ThreadPoolExecutor.__enter__": "self", "concurrent.futures.ProcessPoolExecutor.__enter__": "self",
	"subprocess.Popen.__enter__": "self", "logging.Logger.getChild": "self", "structlog.typing.FilteringBoundLogger.bind": "self",
	"structlog.typing.FilteringBoundLogger.unbind": "self", "structlog.typing.FilteringBoundLogger.try_unbind": "self",
	"structlog.typing.FilteringBoundLogger.new": "self", "io.IOBase.__enter__": "self", "io.IOBase.readlines": "list",
	"zipfile.ZipFile.__enter__": "self", "zipfile.ZipFile.open": "io.IOBase", "zipfile.ZipFile.namelist": "list", "tarfile.TarFile.__enter__": "self",
	"tarfile.TarFile.extractfile": "io.IOBase", "tarfile.TarFile.getnames": "list", "socket.socket.__enter__": "self", "requests.Session.__enter__": "self",
	"pathlib.Path.open": "io.IOBase", "pathlib.PosixPath.open": "io.IOBase"}

// pathMethods are the methods of a pathlib path that give a path of its class (3.12, pathlib).
var pathMethods = map[string]bool{"joinpath": true, "with_suffix": true, "with_name": true, "with_stem": true, "relative_to": true, "resolve": true,
	"absolute": true, "expanduser": true, "readlink": true, "rename": true, "replace": true}

// readsRequests reports whether the module imports Django or its REST framework: what its functions call request is then the request being
// answered, which Django hands every view (Django 5, Writing views: "Each view function takes an HttpRequest object as its first parameter,
// which is typically named request"). Annotations are rare there.
func (m *module) readsRequests() bool {
	for _, b := range m.names {
		if b.kind == kLibrary && (strings.HasPrefix(b.qn, "django.") || strings.HasPrefix(b.qn, "rest_framework.")) {
			return true
		}
	}
	return false
}

// requestParts are the members of a request that are read by name (Django 5, HttpRequest: GET, POST and FILES are QueryDicts, COOKIES and META
// dictionaries; REST framework 3, Request: query_params is GET, data the parsed body).
var requestParts = map[string]bool{"GET": true, "POST": true, "FILES": true, "query_params": true, "data": true, "COOKIES": true, "META": true, "headers": true}

// isPath reports whether t is a pathlib path, or a pointer to one.
func isPath(t *ctree.TypeRef) bool {
	pkg, cls := libraryClassOf(t)
	return pkg == pyPkg("pathlib") && (cls == "Path" || cls == "PosixPath" || cls == "PurePath")
}

// libraryMethodResult is the type of what method name of library class cls of package pkg returns (an async
// method's: what its coroutine gives), where libraryMethodResults states it; not established otherwise.
func libraryMethodResult(pkg, cls, name string) *ctree.TypeRef {
	dotted := cls
	if pkg != builtinsPkg {
		dotted = strings.TrimPrefix(pkg, "py:") + "." + cls
	}
	switch r := libraryMethodResults[dotted+"."+name]; {
	case r == "self", pathMethods[name] && isPath(ctree.LibraryNamed(pkg, cls)):
		return ctree.PointerTo(ctree.LibraryNamed(pkg, cls))
	case libraryClasses[r] && strings.Contains(r, "."):
		return ctree.PointerTo(libraryType(r))
	default:
		if t := containerType(r); t != nil {
			return t
		}
	}
	return unknownType()
}

// libraryInstanceOf is the library class a call of library callable dotted makes an instance of: a class of
// libraryClasses itself, or a function of libraryResults; false when the translation knows none.
func libraryInstanceOf(dotted string) (string, bool) {
	if libraryClasses[dotted] {
		return dotted, true
	}
	c, ok := libraryResults[dotted]
	return c, ok
}

// builtinTypeOf is the type of a literal or display node: a list is a slice and a dict a map (so iteration takes
// their elements and keys; their methods are builtins list's and dict's, libraryClassOf), a string a string, a set
// or tuple an instance of builtins set or tuple; nil for any other node.
func builtinTypeOf(n *Node) *ctree.TypeRef {
	switch n.C {
	case "List", "ListComp":
		return ctree.SliceOf(unknownType())
	case "Dict", "DictComp":
		return ctree.MapOf(unknownType(), unknownType())
	case "Set", "SetComp":
		return ctree.PointerTo(ctree.LibraryNamed(builtinsPkg, "set"))
	case "Tuple":
		return ctree.PointerTo(ctree.LibraryNamed(builtinsPkg, "tuple"))
	case "JoinedStr":
		return ctree.Basic(model.BasicString, 0)
	case "TemplateStr":
		return templateType()
	case "Constant":
		if n.K == "str" {
			return ctree.Basic(model.BasicString, 0)
		}
	}
	return nil
}

// displayType is the type of the collection a comprehension n's call returns, as the call states it: an instance of
// builtins list, dict or set (what list(), dict() and set() make); nil for any other node. A display's own op keeps
// builtinTypeOf's type (a list a slice, a dict a map): the element flow through its ElemWrite cells rests on it (a
// list display typed as the named class reads no element back, measured on the e2e python-closures fixture).
func displayType(n *Node) *ctree.TypeRef {
	switch n.C {
	case "ListComp":
		return ctree.PointerTo(ctree.LibraryNamed(builtinsPkg, "list"))
	case "DictComp":
		return ctree.PointerTo(ctree.LibraryNamed(builtinsPkg, "dict"))
	case "SetComp":
		return ctree.PointerTo(ctree.LibraryNamed(builtinsPkg, "set"))
	}
	return nil
}

// libraryClassOf is the library class a declared type names (a list[T] annotation is builtins list, str is builtins
// str), ("", "") when it names none.
func libraryClassOf(t *ctree.TypeRef) (pkg, cls string) {
	for t != nil && t.Kind == ctree.TypePointer {
		t = t.Elem
	}
	switch {
	case t == nil:
	case t.Kind == ctree.TypeNamed && t.Pkg != "":
		return t.Pkg, t.Named
	case t.Kind == ctree.TypeSlice:
		return builtinsPkg, "list"
	case t.Kind == ctree.TypeMap:
		return builtinsPkg, "dict"
	case t.Kind == ctree.TypeBasic && t.Basic == model.BasicString:
		return builtinsPkg, "str"
	}
	return "", ""
}

// libraryCall is a call of library callable b (a module function or class, or a builtin by name): its result is an
// instance of the class when the translation knows it as one (libraryInstanceOf, and the builtin exception classes:
// raise ValueError("x") raises an instance of builtins ValueError).
func (x *fn) libraryCall(n *Node, dotted string, pos, kws []*ctree.Expr) *ctree.Expr {
	t := unknownType()
	if c, ok := libraryInstanceOf(dotted); ok {
		t = ctree.PointerTo(libraryType(c))
	} else if builtinExceptions[dotted] {
		t = ctree.PointerTo(libraryType(dotted))
	}
	sym := librarySym(ctree.SymFunction, dotted)
	x.modulePathArgs(sym, pos, kws)
	return &ctree.Expr{Kind: ctree.ExprCall, Site: site(n), Type: t, Sym: sym, Args: pos, Keywords: kws}
}
