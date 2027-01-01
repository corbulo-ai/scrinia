// Package registry is the one place that knows every language and catalogue package (R1): the pipeline asks it
// for the languages and the catalogue and never names one.
package registry

import (
	stdcontext "context"
	"fmt"
	"github.com/corbulo-ai/scrinia/internal/catalog/spring"
	osexec "os/exec"
	"slices"
	"strings"
	gosync "sync"

	"github.com/corbulo-ai/scrinia/internal/catalog/activerecord"
	"github.com/corbulo-ai/scrinia/internal/catalog/addressbook"
	"github.com/corbulo-ai/scrinia/internal/catalog/anchor"
	"github.com/corbulo-ai/scrinia/internal/catalog/apscheduler"
	"github.com/corbulo-ai/scrinia/internal/catalog/csql"
	"github.com/corbulo-ai/scrinia/internal/catalog/cxxstd"
	"github.com/corbulo-ai/scrinia/internal/catalog/dramatiq"
	"github.com/corbulo-ai/scrinia/internal/catalog/huey"
	"github.com/corbulo-ai/scrinia/internal/catalog/pyasyncio"
	"github.com/corbulo-ai/scrinia/internal/catalog/pybuiltins"
	"github.com/corbulo-ai/scrinia/internal/catalog/pyprocess"
	"github.com/corbulo-ai/scrinia/internal/catalog/pysystem"
	"github.com/corbulo-ai/scrinia/internal/catalog/pytesting"
	"github.com/corbulo-ai/scrinia/internal/catalog/pythreading"
	"github.com/corbulo-ai/scrinia/internal/catalog/pytransform"
	"github.com/corbulo-ai/scrinia/internal/catalog/requests"
	"github.com/corbulo-ai/scrinia/internal/catalog/rq"
	"github.com/corbulo-ai/scrinia/internal/catalog/temporalio"

	"github.com/corbulo-ai/scrinia/internal/catalog/dbapi"
	"github.com/corbulo-ai/scrinia/internal/catalog/django"
	"github.com/corbulo-ai/scrinia/internal/catalog/fastapi"
	"github.com/corbulo-ai/scrinia/internal/catalog/flask"
	"github.com/corbulo-ai/scrinia/internal/catalog/libc"
	"github.com/corbulo-ai/scrinia/internal/catalog/starlette"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/asynq"
	"github.com/corbulo-ai/scrinia/internal/catalog/builtin"
	"github.com/corbulo-ai/scrinia/internal/catalog/celery"
	"github.com/corbulo-ai/scrinia/internal/catalog/chi"
	"github.com/corbulo-ai/scrinia/internal/catalog/ciworkflow"
	"github.com/corbulo-ai/scrinia/internal/catalog/cobra"
	"github.com/corbulo-ai/scrinia/internal/catalog/compose"
	"github.com/corbulo-ai/scrinia/internal/catalog/consensus"
	"github.com/corbulo-ai/scrinia/internal/catalog/container"
	"github.com/corbulo-ai/scrinia/internal/catalog/context"
	"github.com/corbulo-ai/scrinia/internal/catalog/cosmos"
	"github.com/corbulo-ai/scrinia/internal/catalog/cron"
	"github.com/corbulo-ai/scrinia/internal/catalog/docker"
	"github.com/corbulo-ai/scrinia/internal/catalog/docstore"
	"github.com/corbulo-ai/scrinia/internal/catalog/echo"
	"github.com/corbulo-ai/scrinia/internal/catalog/env"
	"github.com/corbulo-ai/scrinia/internal/catalog/envfile"
	"github.com/corbulo-ai/scrinia/internal/catalog/errgroup"
	"github.com/corbulo-ai/scrinia/internal/catalog/exec"
	"github.com/corbulo-ai/scrinia/internal/catalog/fiber"
	"github.com/corbulo-ai/scrinia/internal/catalog/flag"
	fmtrules "github.com/corbulo-ai/scrinia/internal/catalog/fmt"
	"github.com/corbulo-ai/scrinia/internal/catalog/foundry"
	"github.com/corbulo-ai/scrinia/internal/catalog/gin"
	"github.com/corbulo-ai/scrinia/internal/catalog/godotenv"
	"github.com/corbulo-ai/scrinia/internal/catalog/goredis"
	"github.com/corbulo-ai/scrinia/internal/catalog/gorilla"
	"github.com/corbulo-ai/scrinia/internal/catalog/grape"
	"github.com/corbulo-ai/scrinia/internal/catalog/graphqlruby"
	"github.com/corbulo-ai/scrinia/internal/catalog/grpc"
	"github.com/corbulo-ai/scrinia/internal/catalog/hardhatdeploy"
	"github.com/corbulo-ai/scrinia/internal/catalog/http"
	"github.com/corbulo-ai/scrinia/internal/catalog/httprouter"
	"github.com/corbulo-ai/scrinia/internal/catalog/hunted"
	"github.com/corbulo-ai/scrinia/internal/catalog/ignition"
	"github.com/corbulo-ai/scrinia/internal/catalog/javaconc"
	"github.com/corbulo-ai/scrinia/internal/catalog/javalib"
	"github.com/corbulo-ai/scrinia/internal/catalog/javastd"
	"github.com/corbulo-ai/scrinia/internal/catalog/javastore"
	"github.com/corbulo-ai/scrinia/internal/catalog/javasystem"
	"github.com/corbulo-ai/scrinia/internal/catalog/jaxrs"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/axios"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/bullmq"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/config"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/dompurify"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/ecma"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/express"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/fastify"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/jest"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/kafkajs"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/koarouter"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/nestjs"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/nextjs"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/node"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/nodecron"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/orm"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/playwright"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/programs"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/query"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/react"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/router"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/sqldriver"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/temporal"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/testinglib"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/vitest"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/web"
	"github.com/corbulo-ai/scrinia/internal/catalog/js/zustand"
	"github.com/corbulo-ai/scrinia/internal/catalog/kafkago"
	"github.com/corbulo-ai/scrinia/internal/catalog/kubernetes"
	"github.com/corbulo-ai/scrinia/internal/catalog/kvstore"
	"github.com/corbulo-ai/scrinia/internal/catalog/lambda"
	"github.com/corbulo-ai/scrinia/internal/catalog/logs"
	"github.com/corbulo-ai/scrinia/internal/catalog/machinery"
	makecat "github.com/corbulo-ai/scrinia/internal/catalog/make"
	"github.com/corbulo-ai/scrinia/internal/catalog/nats"
	"github.com/corbulo-ai/scrinia/internal/catalog/netrpc"
	"github.com/corbulo-ai/scrinia/internal/catalog/neturl"
	"github.com/corbulo-ai/scrinia/internal/catalog/os"
	"github.com/corbulo-ai/scrinia/internal/catalog/ozupgrades"
	"github.com/corbulo-ai/scrinia/internal/catalog/pflag"
	"github.com/corbulo-ai/scrinia/internal/catalog/pgx"
	"github.com/corbulo-ai/scrinia/internal/catalog/ported"
	"github.com/corbulo-ai/scrinia/internal/catalog/pqxx"
	procfilerules "github.com/corbulo-ai/scrinia/internal/catalog/procfile"
	"github.com/corbulo-ai/scrinia/internal/catalog/pubsub"
	"github.com/corbulo-ai/scrinia/internal/catalog/querytext"
	"github.com/corbulo-ai/scrinia/internal/catalog/rails"
	"github.com/corbulo-ai/scrinia/internal/catalog/railsjobs"
	"github.com/corbulo-ai/scrinia/internal/catalog/reflect"
	"github.com/corbulo-ai/scrinia/internal/catalog/roles"
	"github.com/corbulo-ai/scrinia/internal/catalog/rubycore"
	"github.com/corbulo-ai/scrinia/internal/catalog/rubysystem"
	"github.com/corbulo-ai/scrinia/internal/catalog/runtimecode"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/actix"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/asyncrt"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/axum"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/diesel"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/logging"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/pgclient"
	rustprograms "github.com/corbulo-ai/scrinia/internal/catalog/rust/programs"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/reqwest"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/rtesting"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/rusqlite"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/sqlx"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/stdfs"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/stdpanic"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/stdstring"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/stdsync"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/stdtime"
	"github.com/corbulo-ai/scrinia/internal/catalog/rust/tokio"
	"github.com/corbulo-ai/scrinia/internal/catalog/sdk"
	"github.com/corbulo-ai/scrinia/internal/catalog/semaphore"
	"github.com/corbulo-ai/scrinia/internal/catalog/shell"
	"github.com/corbulo-ai/scrinia/internal/catalog/sinatra"
	solbuiltin "github.com/corbulo-ai/scrinia/internal/catalog/solidity/builtin"
	solopenzeppelin "github.com/corbulo-ai/scrinia/internal/catalog/solidity/openzeppelin"
	solproxy "github.com/corbulo-ai/scrinia/internal/catalog/solidity/proxy"
	"github.com/corbulo-ai/scrinia/internal/catalog/solidity/soltesting"
	"github.com/corbulo-ai/scrinia/internal/catalog/sql"
	"github.com/corbulo-ai/scrinia/internal/catalog/sync"
	"github.com/corbulo-ai/scrinia/internal/catalog/systemd"
	"github.com/corbulo-ai/scrinia/internal/catalog/tags"
	"github.com/corbulo-ai/scrinia/internal/catalog/testify"
	"github.com/corbulo-ai/scrinia/internal/catalog/testing"
	"github.com/corbulo-ai/scrinia/internal/catalog/time"
	"github.com/corbulo-ai/scrinia/internal/catalog/urfavecli"
	"github.com/corbulo-ai/scrinia/internal/catalog/viper"
	"github.com/corbulo-ai/scrinia/internal/catalog/waits"
	"github.com/corbulo-ai/scrinia/internal/derive/across"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/c"
	"github.com/corbulo-ai/scrinia/internal/lang/cfamily"
	"github.com/corbulo-ai/scrinia/internal/lang/cfamily/clangemit"
	"github.com/corbulo-ai/scrinia/internal/lang/cpp"
	"github.com/corbulo-ai/scrinia/internal/lang/dockerfile"
	"github.com/corbulo-ai/scrinia/internal/lang/dotenv"
	"github.com/corbulo-ai/scrinia/internal/lang/golang"
	gostd "github.com/corbulo-ai/scrinia/internal/lang/golang/stdlib"
	langjava "github.com/corbulo-ai/scrinia/internal/lang/java"
	"github.com/corbulo-ai/scrinia/internal/lang/java/javaemit"
	"github.com/corbulo-ai/scrinia/internal/lang/jsonfile"
	"github.com/corbulo-ai/scrinia/internal/lang/makefile"
	"github.com/corbulo-ai/scrinia/internal/lang/prismafile"
	"github.com/corbulo-ai/scrinia/internal/lang/procfile"
	langpython "github.com/corbulo-ai/scrinia/internal/lang/python"
	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
	langruby "github.com/corbulo-ai/scrinia/internal/lang/ruby"
	"github.com/corbulo-ai/scrinia/internal/lang/ruby/rbemit"
	"github.com/corbulo-ai/scrinia/internal/lang/rust"
	"github.com/corbulo-ai/scrinia/internal/lang/shellscript"
	"github.com/corbulo-ai/scrinia/internal/lang/solidity"
	"github.com/corbulo-ai/scrinia/internal/lang/sqlfile"
	"github.com/corbulo-ai/scrinia/internal/lang/tomlfile"
	"github.com/corbulo-ai/scrinia/internal/lang/typescript"
	"github.com/corbulo-ai/scrinia/internal/lang/unitfile"
	"github.com/corbulo-ai/scrinia/internal/lang/yaml"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// Languages returns every language, in a fixed order (the first that claims a file and finds it its own has it). The languages are
// built once per process: each is a pure function of this binary's embedded artifacts (grammars, std and stub
// indexes, source version) and holds no per-run state — one run already shares it across all its units — so every
// run of the process reads the same values. Built per run, they were most of the cost of each e2e runner.
func Languages() ([]lang.Language, error) {
	ls, err := languages()
	if err != nil {
		return nil, err
	}
	return append([]lang.Language(nil), ls...), nil
}

var languages = gosync.OnceValues(buildLanguages)

// goLanguage is the one Go language of the process: the language list and the catalogue's Standard tier read the
// same instance (building it hashes the language's sources, which a second build would repeat).
var goLanguage = gosync.OnceValues(golang.New)

func buildLanguages() ([]lang.Language, error) {
	g, err := goLanguage()
	if err != nil {
		return nil, fmt.Errorf("go language: %w", err)
	}
	puts, err := typescriptPuts()
	if err != nil {
		return nil, fmt.Errorf("typescript language: %w", err)
	}
	ts, err := typescript.New(puts...)
	if err != nil {
		return nil, fmt.Errorf("typescript language: %w", err)
	}
	rs, err := rust.New()
	if err != nil {
		return nil, fmt.Errorf("rust language: %w", err)
	}
	sol, err := solidity.New()
	if err != nil {
		return nil, fmt.Errorf("solidity language: %w", err)
	}
	return []lang.Language{g, ts, rs, sol}, nil
}

// Formats returns every data-file format, in a fixed order, asked after every language (the first that claims a
// file and finds it its own has it). They are built once per process, for the reason Languages gives.
func Formats() ([]lang.Format, error) {
	fs, err := formats()
	if err != nil {
		return nil, err
	}
	return append([]lang.Format(nil), fs...), nil
}

var formats = gosync.OnceValues(buildFormats)

func buildFormats() ([]lang.Format, error) {
	d, err := dotenv.New()
	if err != nil {
		return nil, fmt.Errorf("dotenv format: %w", err)
	}
	q, err := sqlfile.New()
	if err != nil {
		return nil, fmt.Errorf("sql format: %w", err)
	}
	y, err := yaml.New()
	if err != nil {
		return nil, fmt.Errorf("yaml format: %w", err)
	}
	b, err := dockerfile.New()
	if err != nil {
		return nil, fmt.Errorf("dockerfile format: %w", err)
	}
	u, err := unitfile.New()
	if err != nil {
		return nil, fmt.Errorf("unit file format: %w", err)
	}
	m, err := makefile.New()
	if err != nil {
		return nil, fmt.Errorf("makefile format: %w", err)
	}
	p, err := procfile.New()
	if err != nil {
		return nil, fmt.Errorf("procfile format: %w", err)
	}
	j, err := jsonfile.New()
	if err != nil {
		return nil, fmt.Errorf("json format: %w", err)
	}
	s, err := shellscript.New(CommandOptions())
	if err != nil {
		return nil, fmt.Errorf("shell script format: %w", err)
	}
	a, err := tomlfile.New()
	if err != nil {
		return nil, fmt.Errorf("toml format: %w", err)
	}
	ps, err := prismafile.New()
	if err != nil {
		return nil, fmt.Errorf("prisma schema format: %w", err)
	}
	return []lang.Format{d, q, ps, y, b, m, p, u, j, a, s}, nil // a script is last: of the names without an ending it takes those no other format does
}

// CommandOptions are the options a command gives a secret by: what a script's command is stored without, what the link stage copies none of, and what no answer shows.
func CommandOptions() withheld.Options { return shell.Options }

// ReadAt is what the library of the callee key names was read at: the library, "std" for Go's own, and the versions of it. "" for a callee
// the catalogue has no versioned rule of, unless Go's library declares it: that is read whole at one version.
func ReadAt() (func(key string) (library string, versions []string), error) {
	cat, err := Catalogue()
	if err != nil {
		return nil, err
	}
	std, err := gostd.Load()
	if err != nil {
		return nil, fmt.Errorf("loading Go's library: %w", err)
	}
	ruled := cat.ReadAt()
	return func(key string) (string, []string) {
		if r, ok := ruled[key]; ok {
			return r.Module, r.Versions
		}
		dir := strings.LastIndex(key, "/") + 1
		name, _, _ := strings.Cut(key[dir:], ".")
		if std.IsStd(key[:dir] + name) {
			return catalog.StandardModule, []string{std.Header.Go}
		}
		return "", nil
	}, nil
}

// ManagerFiles are the names of the files package managers read settings from, those of the manifests that state some beside their requirements, and
// the settings an older index does not hold.
func ManagerFiles() (files, manifests []string, later []shell.LaterSetting) {
	return shell.ManagerFiles, shell.SettingManifests, shell.LaterSettings
}

// ClaimsSince is, by the name of each language that states it, the first model version an index holds what the language's
// assertions claim in (lang.ClaimsSince): what a reader of an older index asks (held.HolderConfig). No language is built
// for it: one whose front end runs a program of its own would need that program.
func ClaimsSince() map[string]int {
	out := map[string]int{}
	for _, l := range []interface {
		lang.ClaimsSince
		Name() string
	}{(*golang.Language)(nil), (*typescript.Language)(nil), (*langpython.Language)(nil), (*solidity.Language)(nil)} {
		out[l.Name()] = l.ClaimsSince()
	}
	return out
}

// Library reads the catalogue's library rules as derive across reads them, validated once. The library of the process's
// own catalogue (Catalogue) is made once per process: nothing writes a library after it is made. Any other catalogue's is
// made at the call.
func Library(cat *catalog.Catalog) (*across.Library, error) {
	own, err := catalogue()
	if err != nil {
		return nil, err
	}
	if cat == own {
		return library()
	}
	return across.NewLibrary(cat)
}

var library = gosync.OnceValues(func() (*across.Library, error) {
	cat, err := catalogue()
	if err != nil {
		return nil, err
	}
	return across.NewLibrary(cat)
})

// PyPIName is a Python distribution name as PEP 503 compares them (the Python language's one implementation), for a
// command that matches distribution names (libfetch's OSV check).
func PyPIName(name string) string { return langpython.NormalizedName(name) }

// StandardID is the framework id of the standard-library package: it has no rules, only the Standard tier's paths.
const StandardID model.FrameworkID = 101

// Catalogue assembles every catalogue package and the Standard tier: the Go language's standard-library packages,
// and TypeScript's (the environment's globals and Node's built-in modules, packages ecma, web and node).
func Catalogue() (*catalog.Catalog, error) { return catalogue() }

// catalogue is assembled once per process, for the reason Languages gives (re-parsing the hunted rule files per run).
// The Catalog is read-only after catalog.New; across.NewLibrary reads it into its own Library.
var catalogue = gosync.OnceValues(func() (*catalog.Catalog, error) {
	pkgs, err := Packages()
	if err != nil {
		return nil, err
	}
	return catalog.New(pkgs...)
})

// Packages lists every catalogue package as loaded, before assembly: the Go packages, the TypeScript packages, the
// Rust packages, the data-file packages, then
// the hunted rules (below both by precedence; the order of the list decides nothing).
func Packages() ([]*catalog.Package, error) {
	ps, err := packages()
	if err != nil {
		return nil, err
	}
	return append([]*catalog.Package(nil), ps...), nil
}

var packages = gosync.OnceValues(func() ([]*catalog.Package, error) {
	gp, err := goPackages()
	if err != nil {
		return nil, err
	}
	h, err := hunted.Load(map[string]model.LanguageID{"go": golang.ID, "rust": rust.ID, "solidity": solidity.ID})
	if err != nil {
		return nil, err
	}
	return append(append(append(append(append(append(append(append(append(inLanguage(golang.ID, gp), inLanguage(typescript.ID, typeScriptPackages())...),
		inLanguage(solidity.ID, solidityPackages())...), inLanguage(rust.ID, rustPackages())...),
		inLanguage(cfamily.ID, cFamilyPackages())...), inLanguage(langpython.ID, pythonPackages())...),
		inLanguage(langjava.ID, javaPackages())...), inLanguage(langruby.ID, rubyPackages())...), inLanguage(dotenv.ID, dataPackages())...), catalog.NeverNil(h)), nil
})

// inLanguage are copies of packages ps stating the language whose code calls their callees (catalog.Package.Language):
// the package values are shared, and never written.
func inLanguage(id model.LanguageID, ps []*catalog.Package) []*catalog.Package {
	out := make([]*catalog.Package, len(ps))
	for i, p := range ps {
		cp := *p
		cp.Language = id
		out[i] = &cp
	}
	return out
}

// solidityPackages are the Solidity language's catalogue packages: its builtin declarations, its delegating calls
// OpenZeppelin's guard modifiers, and the test libraries' assertions.
func solidityPackages() []*catalog.Package {
	return []*catalog.Package{solbuiltin.Package, solproxy.Package, solopenzeppelin.Package, soltesting.Package}
}

// rustPackages are the Rust catalogue packages: framework recognisers, the concurrency set (R23), the test
// vocabulary, the direction of std's File effects, std's string conversions and its panic set, and reqwest's client.
func rustPackages() []*catalog.Package {
	return []*catalog.Package{actix.Package, axum.Package, stdsync.Package, stdtime.Package, tokio.Package, asyncrt.Package, logging.Package, rtesting.Package,
		stdfs.Package, stdstring.Package, stdpanic.Package, reqwest.Package, rusqlite.Package, sqlx.Package, pgclient.Package, diesel.Package, rustprograms.Package, runtimecode.Rust}
}

// cFamilyPackages are C/C++'s catalogue packages (on the front-end kit): the C library (POSIX threads among it),
// C++'s standard containers, atomics, mutexes and threads, and the database clients (the SQLite C API and libpq,
// libpqxx).
func cFamilyPackages() []*catalog.Package {
	return []*catalog.Package{libc.Package, cxxstd.Package, csql.Package, pqxx.Package}
}

// pythonPackages are Python's catalogue packages (on the front-end kit): its builtins, threading, queue and asyncio
// modules and test frameworks, its process hooks (atexit, signal), Flask, FastAPI, Django's URL configuration, the
// task queues and schedulers (Celery, RQ, Dramatiq, Huey, APScheduler, Temporal's Python SDK), the Requests HTTP
// client, the text transforms of paths, URLs and encodings (pytransform), and what the standard library does with files, programs and the
// network (pysystem).
func pythonPackages() []*catalog.Package {
	return []*catalog.Package{pybuiltins.Package, pythreading.Package, pyasyncio.Package, pytesting.Package, flask.Package, fastapi.Package, starlette.Package, django.Package,
		celery.Package, pyprocess.Package, rq.Package, dramatiq.Package, huey.Package, apscheduler.Package, temporalio.Package,
		requests.Package, dbapi.Package, pytransform.Package, pysystem.Package, logs.Python, docstore.Python, runtimecode.Python}
}

// javaPackages are Java's catalogue packages (on the front-end kit): threads, executors, CompletableFuture, monitors
// and locks; the collections', Optional's and String's values and the environment read; what the JDK does with files and programs (javasystem).
func javaPackages() []*catalog.Package {
	return []*catalog.Package{javaconc.Package, javastd.Package, javalib.Package, logs.Java, javasystem.Package, spring.Package, jaxrs.Package, javastore.Package}
}

// rubyPackages are Ruby's catalogue packages (on the front-end kit): its core classes (threads, mutexes, queues,
// the values of arrays, hashes and strings, the environment read), what its library does with files, programs and the network, Sinatra's modular routes, and the libraries whose
// calls lang/ruby reads itself (web.go).
func rubyPackages() []*catalog.Package {
	return []*catalog.Package{rubycore.Package, sinatra.Package, logs.Ruby, docstore.Ruby, querytext.Ruby, grape.Package, rails.Package,
		graphqlruby.Package, railsjobs.Package, activerecord.Package, rubysystem.Package}
}

// dataPackages are the document-kind and platform packages of the data-file formats (no language).
func dataPackages() []*catalog.Package {
	return []*catalog.Package{envfile.Package, compose.Package, kubernetes.Package, ciworkflow.Package, docker.Package, makecat.Package, procfilerules.Package, systemd.Package,
		foundry.Package, ozupgrades.Package, ignition.Package, hardhatdeploy.Package, addressbook.Package, anchor.Package, shell.Package}
}

// goPackages are the Go language's catalogue packages and its Standard tier.
func goPackages() ([]*catalog.Package, error) {
	p, err := ported.Load()
	if err != nil {
		return nil, err
	}
	if p, err = ported.NeverNil(p); err != nil {
		return nil, err
	}
	g, err := goLanguage()
	if err != nil {
		return nil, fmt.Errorf("go language: %w", err)
	}
	std := &catalog.Package{ID: StandardID, Name: "std", Standard: true, Paths: g.StandardPackages()}
	hand := []*catalog.Package{http.Package, os.Package, exec.Package, flag.Package, sql.Package, testing.Package, chi.Package,
		env.Package, godotenv.Package, pgx.Package, testify.Package, sdk.Package, sync.Package, errgroup.Package, time.Package,
		semaphore.Package, waits.Package, gorilla.Package, gin.Package, echo.Package, fiber.Package, httprouter.Package, tags.Package, container.Package,
		context.Package, roles.Package, builtin.Package, cobra.Package, pflag.Package, viper.Package, urfavecli.Package, consensus.Package, cosmos.Package, kvstore.Package, cron.Package, grpc.Package, netrpc.Package, reflect.Package, neturl.Package, fmtrules.Package,
		goredis.Package, nats.Package, asynq.Package, machinery.Package, pubsub.Package, lambda.Package, kafkago.Package, logs.Go, docstore.Go, runtimecode.Go, querytext.Go}
	return append([]*catalog.Package{std, p}, neverNil(hand)...), nil
}

// neverNil are packages ps with the facts their result contracts state (catalog.NeverNil). It is applied to the
// packages whose contracts were read against the library source for it: a contract no one compared is no guarantee.
func neverNil(ps []*catalog.Package) []*catalog.Package {
	out := make([]*catalog.Package, len(ps))
	for i, p := range ps {
		out[i] = catalog.NeverNil(p)
	}
	return out
}

// typeScriptPackages are the TypeScript/JavaScript catalogue packages, the Standard tier's three among them.
func typeScriptPackages() []*catalog.Package {
	return []*catalog.Package{ecma.Package, web.Package, node.New(typescript.StandardModules()), react.Package, router.Package,
		query.Package, zustand.Package, vitest.Package, jest.Package, testinglib.Package, playwright.Package, express.Package,
		nestjs.Package, nextjs.Package, orm.Package, config.Package, axios.Package, dompurify.Package, nodecron.Package, bullmq.Package,
		fastify.Package, koarouter.Package, kafkajs.Package, temporal.Package, sqldriver.Package, logs.TypeScript, docstore.TypeScript, programs.Package, runtimecode.TypeScript}
}

// ClangLanguages is C/C++ on the front-end kit (one language, C and C++ its dialects), compiled by the given clang drivers with the code index's
// clang emitter, kept in pluginDir for that clang (once per clang and emitter source). The emitter is identified
// here and built by the first C or C++ file a run compiles, so a run that compiles none never builds it. Each path
// is required: C and C++ run only where a clang toolchain is configured.
func ClangLanguages(ctx stdcontext.Context, cc, cxx, llvmConfig, pluginDir string) ([]lang.Language, error) {
	tc := clangemit.Toolchain{CC: cc, CXX: cxx, LLVMConfig: llvmConfig}
	p, err := clangemit.Identify(ctx, tc, pluginDir)
	if err != nil {
		return nil, err
	}
	l, err := cfamily.New(tc, p, c.Dialect{}, cpp.Dialect{})
	if err != nil {
		return nil, fmt.Errorf("c/c++ language: %w", err)
	}
	return []lang.Language{l}, nil
}

// ClangCommand is a clang driver with args, to compile with the system's headers.
func ClangCommand(ctx stdcontext.Context, driver string, args ...string) (*osexec.Cmd, error) {
	return clangemit.Command(ctx, driver, args...)
}

// CheckClang proves the clang toolchain C and C++ are indexed with: each program runs and is the emitter's clang
// release (clangemit.Identify), and the emitter builds, into pluginDir, where ClangLanguages over the same clang and
// directory finds it built.
func CheckClang(ctx stdcontext.Context, cc, cxx, llvmConfig, pluginDir string) error {
	p, err := clangemit.Identify(ctx, clangemit.Toolchain{CC: cc, CXX: cxx, LLVMConfig: llvmConfig}, pluginDir)
	if err != nil {
		return err
	}
	_, err = p.Path(ctx)
	return err
}

// JavaLanguages is Java on the front-end kit, read by the code index's Java emitter run on the JDK of program java
// (required, absolute: Java runs only where a JDK is configured), compiled once into emitDir for that JDK and emitter
// source. javac only analyses the checkout's sources: no annotation processor, plugin or build tool runs.
func JavaLanguages(ctx stdcontext.Context, java, emitDir string) ([]lang.Language, error) {
	em, err := javaemit.Identify(ctx, java, emitDir)
	if err != nil {
		return nil, err
	}
	l, err := langjava.New(em, registers())
	if err != nil {
		return nil, fmt.Errorf("java language: %w", err)
	}
	return []lang.Language{l}, nil
}

// CheckJava proves the JDK Java is indexed with: java and its javac run and are the emitter's release
// (javaemit.Identify), and the emitter compiles, into emitDir, where JavaLanguages over the same JDK and directory
// finds it compiled.
func CheckJava(ctx stdcontext.Context, java, emitDir string) error {
	em, err := javaemit.Identify(ctx, java, emitDir)
	if err != nil {
		return err
	}
	_, err = em.Dir(ctx)
	return err
}

// RubyLanguages is Ruby on the front-end kit, read by the code index's Prism emitter run on the Ruby interpreter at
// path ruby (required, absolute: Ruby runs only where its interpreter is configured). The emitter only parses the
// checkout's files: no file of the repository is required, loaded or run.
func RubyLanguages(ctx stdcontext.Context, ruby string) ([]lang.Language, error) {
	rb, err := rbemit.New(ctx, ruby)
	if err != nil {
		return nil, err
	}
	l, err := langruby.New(rb)
	if err != nil {
		return nil, fmt.Errorf("ruby language: %w", err)
	}
	return []lang.Language{l}, nil
}

// CheckRuby proves the interpreter Ruby is indexed with: it runs and is a release the emitter is written for
// (rbemit.New), and the Ruby front end reads its node and core lists (RubyLanguages).
func CheckRuby(ctx stdcontext.Context, ruby string) error {
	_, err := RubyLanguages(ctx, ruby)
	return err
}

// PythonReleases are the Python releases (major.minor) the Python front end is written for, oldest first
// (pyemit.Versions).
func PythonReleases() []string { return slices.Clone(pyemit.Versions) }

// RubyReleases are the Ruby releases (major.minor) the Ruby front end is written for (rbemit.Versions).
func RubyReleases() []string { return slices.Clone(rbemit.Versions) }

// PythonLanguages is Python on the front-end kit, read by the code index's Python emitter run in interpreter python
// (required: Python runs only where an interpreter is configured).
func PythonLanguages(ctx stdcontext.Context, python string) ([]lang.Language, error) {
	py, err := pyemit.New(ctx, python)
	if err != nil {
		return nil, err
	}
	l, err := langpython.New(py, pythonModulePaths())
	if err != nil {
		return nil, fmt.Errorf("python language: %w", err)
	}
	return []lang.Language{l}, nil
}

// typescriptPuts are the fields that the rules of npm packages say a call writes by their name (catalog Entry.Puts), which the
// TypeScript front end reads as writes.
func typescriptPuts() ([]typescript.Put, error) {
	ps, err := Packages()
	if err != nil {
		return nil, err
	}
	var out []typescript.Put
	for _, p := range ps {
		for _, e := range p.Entries {
			if module, ok := strings.CutPrefix(e.Callee.Pkg, "npm:"); ok {
				for _, x := range e.Puts {
					out = append(out, typescript.Put{Module: module, Recv: e.Callee.Recv, Call: e.Callee.Name, Of: x.Of, Name: int(x.Name), Value: int(x.Value)})
				}
			}
		}
	}
	return out, nil
}

// pythonModulePaths are the arguments the Python catalogue packages' rules name as modules (catalog
// Entry.ModulePaths), which the Python front end makes module objects where it resolves the module.
func pythonModulePaths() []langpython.ModulePath {
	var out []langpython.ModulePath
	for _, p := range pythonPackages() {
		for _, e := range p.Entries {
			for _, x := range e.ModulePaths {
				out = append(out, langpython.ModulePath{Pkg: e.Callee.Pkg, Recv: e.Callee.Recv, Name: e.Callee.Name, Arg: x.Index,
					Keyword: x.Keyword})
			}
		}
	}
	return out
}

// PythonLibraryManifests are the Python language's library ecosystem and the rule of the files its library plan reads
// beside its source (its Manifests, by name above its files). The language is built with its interpreter
// (PythonLanguages); its manifests' names and its ecosystem are its own and read no interpreter.
// view is what its plan reads of one of those files (langpython.PlanView).
func PythonLibraryManifests() (ecosystem string, manifest func(p string) bool, view func(p string, raw []byte) []byte) {
	py := &langpython.Language{}
	return py.LibraryEcosystem(), func(p string) bool { return slices.Contains(py.Manifests([]string{p}), p) }, langpython.PlanView
}

// registers is what the Java front end reads of a program's classes for the rules of libraries.
func registers() langjava.Registers {
	r, rest := spring.Registers(), jaxrs.Registers()
	r.Annotations, r.Callbacks = append(r.Annotations, rest.Annotations...), append(r.Callbacks, rest.Callbacks...)
	r.Locator, r.Entity, r.Injected = rest.Locator, rest.Entity, rest.Injected
	r.Repositories = javastore.Repositories()
	return r
}
