package gql_test

import (
	"cmp"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// storeLayers are programs that delete rows through a layer over the store that the graph does not read: the project's own interface
// with no implementation there, or an object mapper no rule describes. direct sends the statement itself, plain only computes.
var storeLayers = map[string]map[string]string{
	"go": {
		"go.mod": "module example.com/m\n\ngo 1.22\n\nrequire example.org/orm v1.0.0\n",
		"m.go": `package m

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"example.org/orm"
)

type Adapter interface{ DeleteMany(model string, id int) error }

type Server struct {
	adapter Adapter
	db      *sql.DB
	orm     *orm.DB
}

func (s *Server) layer(id int) error { return s.adapter.DeleteMany("account", id) }

func (s *Server) caller(id int) error { return s.layer(id) }

func (s *Server) mapper(id int) { s.orm.Delete("account", id) }

func (s *Server) direct(ctx context.Context, id int) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM account WHERE id = $1", id)
	return err
}

func (s *Server) exec(ctx context.Context, text string, id int) error {
	_, err := s.db.ExecContext(ctx, text, id)
	return err
}

func (s *Server) wrapped(ctx context.Context, id int) error { return s.exec(ctx, "DELETE FROM account WHERE id = $1", id) }

func (s *Server) begun(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "BEGIN IMMEDIATE")
	return err
}

func (s *Server) value(id int) {
	remove := func(id int) { s.db.Exec("DELETE FROM account WHERE id = $1", id) }
	remove(id)
}

func (s *Server) handed(ids []int) {
	slices.SortFunc(ids, func(a, b int) int { s.db.Exec("DELETE FROM account WHERE id = $1", a); return a - b })
}

func (s *Server) kept(ids []int) { each(ids, func(id int) { s.db.Exec("DELETE FROM account WHERE id = $1", id) }) }

func each(ids []int, do func(int)) {
	for _, id := range ids {
		do(id)
	}
}

func plain(name string, err error) string { return fmt.Sprint(strings.ToUpper(name), err.Error()) }
`,
	},
	"typescript": {
		"package.json":  `{"name":"m","version":"1.0.0","dependencies":{"some-orm":"1.0.0"}}`,
		"tsconfig.json": `{"compilerOptions":{"strict":true,"target":"es2022","module":"commonjs"}}`,
		"m.ts": `import { Orm } from "some-orm";

export interface Adapter { deleteMany(data: { model: string; id: number }): Promise<number> }

export interface Context { adapter: Adapter; orm: Orm }

export async function layer(ctx: Context, id: number) { await ctx.adapter.deleteMany({ model: "account", id }); }

export async function caller(ctx: Context, id: number) { await layer(ctx, id); }

export async function mapper(ctx: Context, id: number) { await ctx.orm.deleteFrom("account").where("id", id).execute(); }

export function plain(names: string[]) { return names.map((n) => n.toUpperCase()).join(",") + Date.now(); }
`,
	},
	"python": {
		"requirements.txt": "django==5.0\n",
		"models.py": `from django.db import models


class Account(models.Model):
    name = models.TextField()
`,
		"m.py": `from models import Account


def layer(adapter, id):
    adapter.delete_many("account", id)


def caller(adapter, id):
    layer(adapter, id)


def mapper(id):
    Account.objects.filter(id=id).delete()


def direct(connection, id):
    pass


def plain(names):
    return ",".join(sorted(names))
`,
	},
	"ruby": {
		"Gemfile": "source \"https://rubygems.org\"\ngem \"activerecord\"\ngem \"redis\"\ngem \"sequel\"\n",
		"m.rb": `require "active_record"
require "sequel"

class Account < Sequel::Model
end

class User < ActiveRecord::Base
end

class Watched < ActiveRecord::Base
  include Paper::Trail
end

class Service
  def initialize(adapter)
    @adapter = adapter
  end

  def layer(id)
    @adapter.delete_many("account", id)
  end

  def caller(id)
    layer(id)
  end

  def mapper(id)
    Account.where(id: id).destroy
  end

  def record(id)
    User.where(id: id).destroy_all
  end

  def watched(id)
    Watched.where(id: id).destroy_all
  end

  def rows(id)
    User.where(id: id).delete_all
  end

  def gem(id)
    Redis.new.set("account", id)
  end

  def kept(id)
    PStore.new("account").transaction { id }
  end

  def plain(_names)
    puts SecureRandom.hex(3)
    ["b", "a"].join(",")
  end
end
`,
	},
	"java": {
		"src/main/java/m/Service.java": `package m;

import org.springframework.data.repository.CrudRepository;

interface Adapter { void deleteMany(String model, long id); }

interface Accounts extends CrudRepository<Object, Long> {}

class Service {
    private final Adapter adapter;
    private final Accounts accounts;

    Service(Adapter adapter, Accounts accounts) { this.adapter = adapter; this.accounts = accounts; }

    void layer(long id) { adapter.deleteMany("account", id); }

    void caller(long id) { layer(id); }

    void mapper(long id) { accounts.deleteById(id); }

    String plain(String name) { return name.trim().toUpperCase(); }
}
`,
	},
	"rust": {
		"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\nsomeorm = \"1.0\"\n",
		"src/lib.rs": `pub trait Adapter { fn delete_many(&self, model: &str, id: i64); }

pub struct Service { adapter: Box<dyn Adapter>, orm: someorm::Db }

impl Service {
    pub fn layer(&self, id: i64) { self.adapter.delete_many("account", id); }

    pub fn caller(&self, id: i64) { self.layer(id); }

    pub fn mapper(&self, id: i64) { self.orm.delete("account", id); }
}

pub fn plain(name: &str) -> usize { name.trim().len() }
`,
	},
	"c++": {
		"m.cpp": `#include <string>

struct Adapter { virtual void deleteMany(const std::string &model, long id) = 0; };

extern "C" int orm_delete(const char *model, long id);

struct Service {
  Adapter *adapter;
  void layer(long id) { adapter->deleteMany("account", id); }
  void caller(long id) { layer(id); }
  void mapper(long id) { orm_delete("account", id); }
};

unsigned long plain(const std::string &name) { return name.size(); }
`,
	},
}

type storeAnswer struct {
	Complete bool
	Rows     []struct{ Name, Place string }
	Gaps     []struct{ Reason, Place, Read string }
}

// storeOf is what doc's field on the function of each of names says: with the modes of a change, with none, and of its operations.
func storeOf(t *testing.T, language string, files map[string]string, names ...string) map[string][]storeAnswer {
	t.Helper()
	rd := languageReader(t, language, files)
	out := map[string][]storeAnswer{}
	for _, name := range names {
		var got struct {
			Function struct {
				Function *struct{ Changed, All, Operations storeAnswer }
			}
		}
		askGQL(t.Context(), t, rd, newSession(t), `{ function(name: "`+name+`") { function {
			changed: collections(mode: [Insert, Update, Delete]) { complete rows { name } gaps { reason place read } }
			all: collections { complete rows { name } gaps { reason place read } }
			operations: storeOperations { complete rows { place } gaps { reason place read } } } } }`, &got)
		require.NotNil(t, got.Function.Function, "%s: %s", language, name)
		f := got.Function.Function
		out[name] = []storeAnswer{f.Changed, f.All, f.Operations}
	}
	return out
}

// TestCollections_throughALayer: what a function stores through a layer that is not read is a gap at the call of the layer, in every
// language, never "none, complete". A function that only computes has none, complete.
func TestCollections_throughALayer(t *testing.T) {
	t.Parallel()
	for language, files := range storeLayers {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			layers := []string{"layer", "caller", "mapper"}
			if language == "ruby" { // a gem, and a store of the standard library
				layers = append(layers, "gem", "kept")
			}
			got := storeOf(t, language, files, append(layers, "plain")...)
			for _, name := range layers {
				for _, a := range got[name] {
					require.False(t, a.Complete, "%s: %+v", name, a)
					require.Empty(t, a.Rows, name)
					var lines []string
					for _, g := range a.Gaps {
						lines = append(lines, lineOf(t, files, g.Place))
					}
					require.Contains(t, strings.Join(lines, "\n"), "ccount", "%s: the call of the layer is named: %+v", name, a.Gaps)
				}
			}
			for _, a := range got["plain"] {
				require.True(t, a.Complete, "%+v", a)
			}
		})
	}
}

// lineOf is the line of files at place.
func lineOf(t *testing.T, files map[string]string, place string) string {
	t.Helper()
	file, line, ok := strings.Cut(place, ":")
	require.True(t, ok, "a gap names its place: %q", place)
	lines := strings.Split(files[file], "\n")
	n := 0
	for _, c := range line {
		n = n*10 + int(c-'0')
	}
	require.LessOrEqual(t, n, len(lines), place)
	return lines[n-1]
}

// TestCollections_statements: a statement that is read is no gap, handed to a function that runs it neither; the function that is handed
// it says that its callers have the tables. A statement that names no table touches none.
func TestCollections_statements(t *testing.T) {
	t.Parallel()
	got := storeOf(t, "go", storeLayers["go"], "Server.direct", "Server.wrapped", "Server.exec", "Server.begun", "Server.value", "Server.handed", "Server.kept")
	for _, name := range []string{"Server.direct", "Server.wrapped", "Server.value", "Server.handed", "Server.kept"} {
		for _, a := range got[name][:2] {
			require.True(t, a.Complete, "%s: %+v", name, a)
			require.Len(t, a.Rows, 1, name)
			require.Equal(t, "account", a.Rows[0].Name)
		}
	}
	for _, a := range got["Server.begun"] {
		require.True(t, a.Complete, "%+v", a)
		require.Empty(t, a.Rows)
	}
	for _, a := range got["Server.exec"] {
		require.False(t, a.Complete)
		require.Len(t, a.Gaps, 1)
		require.Contains(t, a.Gaps[0].Read, "callers")
	}
}

// TestStoredData_throughALayer: the lists of the whole program's stored data say that a layer is there which is not read, and name it.
// Of a program whose every call is known they are complete.
func TestStoredData_throughALayer(t *testing.T) {
	t.Parallel()
	const doc = `{ collections { complete gaps { place read } } storeFields { complete gaps { place read } } storeCallsUnread { complete gaps { place read } } }`
	type list struct {
		Complete bool
		Gaps     []struct{ Place, Read string }
	}
	for language, files := range storeLayers {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			var got map[string]list
			askGQL(t.Context(), t, languageReader(t, language, files), newSession(t), doc, &got)
			for name, l := range got {
				require.False(t, l.Complete, name)
				last := l.Gaps[len(l.Gaps)-1]
				require.Contains(t, last.Read, "a layer", name)
				require.NotEmpty(t, last.Place, name)
			}
		})
	}
	var got map[string]list
	askGQL(t.Context(), t, languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import (
	"database/sql"
	"strings"
)

func F(db *sql.DB, name string) error {
	_, err := db.Exec("DELETE FROM account WHERE name = $1", strings.ToUpper(name))
	return err
}
`}), newSession(t), doc, &got)
	for name, l := range got {
		require.True(t, l.Complete, "%s: %+v", name, l)
	}
}

// TestReach_throughALayer: a list of what a function's calls do or reach, and a group of functions by it, is not complete past a call into
// code that is not read, and is complete where every call is known.
func TestReach_throughALayer(t *testing.T) {
	t.Parallel()
	type list struct{ Complete bool }
	for language, files := range storeLayers {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			rd := languageReader(t, language, files)
			for _, name := range []string{"layer", "mapper", "plain"} {
				var got struct {
					Function struct {
						Function *struct{ Callees, TransitiveCallees, Effects list }
					}
					Functions struct {
						Cohorts []struct {
							Key   string
							Exact bool
						}
					}
				}
				askGQL(t.Context(), t, rd, newSession(t), `{ function(name: "`+name+`") { function {
					callees { complete } transitiveCallees { complete } effects: ops(effect: [Store]) { complete } } }
					functions(named: "`+name+`", match: EndsWith) { cohorts(along: Calls, target: {effect: [Store]}) { key exact } } }`, &got)
				f := got.Function.Function
				require.NotNil(t, f, name)
				require.Len(t, got.Functions.Cohorts, 1)
				c := got.Functions.Cohorts[0]
				if name == "plain" {
					require.True(t, f.TransitiveCallees.Complete)
					require.Equal(t, "none true", fmt.Sprint(c.Key, " ", c.Exact))
					continue
				}
				require.False(t, f.Callees.Complete, name)
				require.False(t, f.TransitiveCallees.Complete, name)
				require.False(t, f.Effects.Complete, name)
				require.Equal(t, "incomplete false", fmt.Sprint(c.Key, " ", c.Exact), name)
			}
		})
	}
}

// TestCalls_handedToALibrary: what a function has a library run is reached by its calls: "none, complete" of a check that every element
// is given to would be wrong.
func TestCalls_handedToALibrary(t *testing.T) {
	t.Parallel()
	for language, files := range map[string]map[string]string{
		"go": {"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import "slices"

func check(n int) int { return n + 1 }

func handed(ns []int) { slices.SortFunc(ns, func(a, b int) int { return check(a) - b }) }
`},
		"typescript": {"package.json": "{}", "tsconfig.json": storeLayers["typescript"]["tsconfig.json"], "m.ts": `export function check(n: number) { return n > 1; }

export function handed(ns: number[]) { return ns.map((n) => check(n)); }
`},
	} {
		var got struct {
			Function struct {
				Function struct {
					TransitiveCallees struct{ Rows []struct{ Name string } }
				}
			}
			Functions struct{ Cohorts []struct{ Key string } }
		}
		askGQL(t.Context(), t, languageReader(t, language, files), newSession(t), `{ function(name: "handed") { function { transitiveCallees { rows { name } } } }
			functions(named: "handed", match: EndsWith) { cohorts(along: Calls, target: {callee: "check"}) { key } } }`, &got)
		require.Equal(t, "reached", got.Functions.Cohorts[0].Key, language)
		var names []string
		for _, r := range got.Function.Function.TransitiveCallees.Rows {
			names = append(names, r.Name[strings.LastIndex(r.Name, ".")+1:])
		}
		require.Contains(t, names, "check", language)
	}
}

// TestEffects_standardLibrary: a part of a standard library that sends, writes files or starts programs, and has no rule, is a gap of a
// question about that. It is none of a question about stored data.
func TestEffects_standardLibrary(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "python", map[string]string{"m.py": `import json
import poplib
import urllib.parse


def mail(text):
    poplib.POP3("host")


def plain(text):
    return urllib.parse.quote(json.dumps(text))
`})
	for name, sends := range map[string]bool{"mail": true, "plain": false} {
		var got struct {
			Function struct {
				Function struct{ Network, Store storeAnswer }
			}
			Functions struct {
				Cohorts []struct {
					Key   string
					Exact bool
				}
			}
			Stored struct {
				Cohorts []struct {
					Key   string
					Exact bool
				}
			}
		}
		askGQL(t.Context(), t, rd, newSession(t), `{ function(name: "`+name+`") { function { network: ops(effect: [Network]) { complete gaps { reason place read } }
			store: ops(effect: [Store]) { complete gaps { reason place read } } } }
			functions(named: "`+name+`", match: EndsWith) { cohorts(along: Calls, target: {effect: [Network]}) { key exact } }
			stored: functions(named: "`+name+`", match: EndsWith) { cohorts(along: Calls, target: {effect: [Store]}) { key exact } } }`, &got)
		f := got.Function.Function
		require.Equal(t, !sends, f.Network.Complete, "%s: %+v", name, f.Network.Gaps)
		if sends {
			require.Contains(t, f.Network.Gaps[len(f.Network.Gaps)-1].Read, "poplib")
		}
		require.True(t, f.Store.Complete, "%s: %+v", name, f.Store.Gaps)
		require.Equal(t, map[bool]string{true: "incomplete", false: "none"}[sends], got.Functions.Cohorts[0].Key, name)
		require.Equal(t, "none true", fmt.Sprint(got.Stored.Cohorts[0].Key, " ", got.Stored.Cohorts[0].Exact), name)
	}
}

// TestEffects_howACallRuns: that a call runs beside its caller, or that it waits, says nothing of what it reaches: a library's call and one
// of the standard library are gaps then too.
func TestEffects_howACallRuns(t *testing.T) {
	t.Parallel()
	type list struct{ Rows []struct{ Effect []string } }
	var got struct {
		Ops      list
		Function struct {
			Function struct{ Collections, Effects storeAnswer }
		}
		Plain struct {
			Function struct{ Collections storeAnswer }
		}
	}
	const calls = `ops(op: [Call], effect: [Spawn]) { rows { effect } } function(name: "beside") { function { collections { complete gaps { reason place read } } `
	const lock = "example.org/orm v1.0.0 h1:" + partsHash + "\nexample.org/orm v1.0.0/go.mod h1:" + partsHash + "\n"
	askGQL(t.Context(), t, withHeld(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n\nrequire example.org/orm v1.0.0\n", "go.sum": lock, "m.go": `package m

import "example.org/orm"

func beside(db *orm.DB, id int) { go db.Delete("account", id) }

func plain(db *orm.DB, id int) { db.Delete("account", id) }
`}, map[string]string{
		"go/example.org/orm/@v/v1.0.0/VERIFIED": "h1:" + partsHash + "\n",
		"go/example.org/orm/@v/v1.0.0/go.mod":   "module example.org/orm\n\ngo 1.22\n",
		"go/example.org/orm/@v/v1.0.0/orm.go": `package orm

type Driver interface{ Send(text string, args ...any) }

type DB struct{ driver Driver }

func (db *DB) Delete(table string, id int) { db.driver.Send("DELETE FROM "+table, id) }
`}), newSession(t), `{ `+calls+` effects: ops(effect: [Store]) { complete gaps { reason place read } } } }
		plain: function(name: "plain") { function { collections { complete gaps { reason place read } } } } }`, &got)
	require.False(t, got.Plain.Function.Collections.Complete, "the library's source is read, and runs a driver it does not name")
	require.Len(t, got.Ops.Rows, 1, "the call has the effect of how it runs")
	f := got.Function.Function
	require.False(t, f.Collections.Complete)
	require.False(t, f.Effects.Complete)

	askGQL(t.Context(), t, languageReader(t, "python", map[string]string{"m.py": `from concurrent.futures import ProcessPoolExecutor


def work(n):
    return n


def beside(pool: ProcessPoolExecutor):
    pool.submit(work, 1)
`}), newSession(t), `{ `+calls+` effects: ops(effect: [ProcExec]) { complete gaps { reason place read } } } } }`, &got)
	require.Len(t, got.Ops.Rows, 1)
	gaps := got.Function.Function.Effects.Gaps
	require.Contains(t, gaps[len(gaps)-1].Read, "concurrent")
}

// TestCalls_registeredForLater: the line that registers a job or a consumer does not run it: a clock or a message does.
func TestCalls_registeredForLater(t *testing.T) {
	t.Parallel()
	locked := func(name, version string) string {
		return `"node_modules/` + name + `":{"version":"` + version + `","resolved":"https://registry.npmjs.org/` + name + `/-/` + name + `-` + version + `.tgz","integrity":"sha512-` + partsHash + `"}`
	}
	deps := `"dependencies":{"node-cron":"4.2.1","bullmq":"5.58.0"}`
	rd := withHeld(t, map[string]string{"package.json": `{"name":"m","version":"1.0.0",` + deps + `}`,
		"package-lock.json": `{"name":"m","version":"1.0.0","lockfileVersion":3,"packages":{"":{"name":"m","version":"1.0.0",` + deps + `},` +
			locked("node-cron", "4.2.1") + `,` + locked("bullmq", "5.58.0") + `}}`,
		"tsconfig.json": storeLayers["typescript"]["tsconfig.json"], "m.ts": `import * as cron from "node-cron";
import { Worker } from "bullmq";

export function check(n: number) { return n > 1; }

export function job() { cron.schedule("* * * * *", () => { check(1); }); }

export function consumer() { return new Worker("mail", async (job) => { check(2); }); }

export function now(ns: number[]) { return ns.map((n) => check(n)); }
`}, map[string]string{
		"npm/node-cron/@v/4.2.1/VERIFIED":     "sha512-" + partsHash + "\n",
		"npm/node-cron/@v/4.2.1/package.json": `{"name":"node-cron","version":"4.2.1","main":"index.js","types":"index.d.ts"}`,
		"npm/node-cron/@v/4.2.1/index.js":     "",
		"npm/node-cron/@v/4.2.1/index.d.ts":   "export declare function schedule(expression: string, task: () => void): void;\n",
		"npm/bullmq/@v/5.58.0/VERIFIED":       "sha512-" + partsHash + "\n",
		"npm/bullmq/@v/5.58.0/package.json":   `{"name":"bullmq","version":"5.58.0","main":"index.js","types":"index.d.ts"}`,
		"npm/bullmq/@v/5.58.0/index.js":       "",
		"npm/bullmq/@v/5.58.0/index.d.ts":     "export declare class Worker { constructor(name: string, processor: (job: unknown) => Promise<void>); }\n",
	})
	for name, want := range map[string]string{"job": "none", "consumer": "none", "now": "reached"} {
		var got struct {
			Functions struct{ Cohorts []struct{ Key string } }
		}
		askGQL(t.Context(), t, rd, newSession(t), `{ functions(named: "`+name+`", match: EndsWith, in: "m.ts") { cohorts(along: Calls, target: {callee: "check"}) { key } } }`, &got)
		require.Equal(t, want, got.Functions.Cohorts[0].Key, name)
	}
}

// TestCalls_handedAndNoRule: of a function that is given to a library with no rule of what it does with it, nothing says it is not run.
func TestCalls_handedAndNoRule(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n\nrequire example.org/orm v1.0.0\n", "m.go": `package m

import (
	"database/sql"
	"net/http"

	"example.org/orm"
)

func check(n int) int { return n + 1 }

func handed() { orm.Each(func(n int) int { return check(n) }) }

func stored(db *sql.DB) { orm.Each(func(n int) int { db.Exec("DELETE FROM account"); return n }) }

func registers() { http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { check(1) }) }
`})
	var got struct {
		Function struct {
			Function struct{ Collections, TransitiveCallees storeAnswer }
		}
		Functions struct {
			Cohorts []struct {
				Key  string
				Rows []struct{ Name string }
			}
		}
	}
	askGQL(t.Context(), t, rd, newSession(t), `{ function(name: "stored") { function { collections { complete gaps { reason place read } } transitiveCallees { complete } } }
		functions(in: "m.go", notCalls: ["check"]) { cohorts(along: Calls, target: {callee: "check"}) { key rows { name } } } }`, &got)
	require.False(t, got.Function.Function.Collections.Complete)
	require.False(t, got.Function.Function.TransitiveCallees.Complete)
	require.Equal(t, "UsedAsValue", got.Function.Function.Collections.Gaps[len(got.Function.Function.Collections.Gaps)-1].Reason)
	keys := map[string]string{}
	for _, c := range got.Functions.Cohorts {
		for _, r := range c.Rows {
			keys[r.Name[strings.LastIndex(r.Name, "/m.")+3:]] = c.Key
		}
	}
	require.Equal(t, "incomplete", keys["handed"])
	require.Equal(t, "none", keys["registers"])
}

// TestCollections_interfaces: a call through an interface of the project's own is followed into its types. That another type may run there,
// a library's or one of someone who imports the project, is a gap at the call: the graph does not say which library types fit.
func TestCollections_interfaces(t *testing.T) {
	t.Parallel()
	both := storeOf(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import "database/sql"

type Driver interface{ Delete(id int) error }

type Postgres struct{ db *sql.DB }

func (p *Postgres) Delete(id int) error {
	_, err := p.db.Exec("DELETE FROM account WHERE id = $1", id)
	return err
}

type Store struct{ driver Driver }

func (s *Store) Delete(id int) error { return s.driver.Delete(id) }

type querier interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func remove(q querier, id int) error {
	_, err := q.Exec("DELETE FROM account WHERE id = $1", id)
	return err
}

func Remove(db *sql.DB, id int) error { return remove(db, id) }
`}, "Store.Delete", "m.Remove")
	require.Equal(t, "account", both["m.Remove"][0].Rows[0].Name)
	require.True(t, both["m.Remove"][0].Complete, "the statement is read, whoever runs it: %+v", both["m.Remove"][0].Gaps)
	got := both["Store.Delete"][0]
	require.Equal(t, "account", got.Rows[0].Name)
	require.False(t, got.Complete)
	require.Len(t, got.Gaps, 1)
	require.Equal(t, "OpenDispatch m.go:16", got.Gaps[0].Reason+" "+got.Gaps[0].Place)
}

// TestStore_activeRecord: a call of Active Record is a store call with its table. destroy_all loads each row and runs what the model
// has for its end (before_destroy, dependent associations): nothing where the class is read and declares none, so the lists of what lies
// behind the call are complete. Where the model has a gem's module, which may add callbacks, they are not. delete_all only sends its
// statement.
func TestStore_activeRecord(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "ruby", storeLayers["ruby"])
	type list struct {
		Complete bool
		Rows     []struct{ Name, Place string }
	}
	tables := map[string]string{"watched": "watcheds"}
	for name, whole := range map[string]bool{"record": true, "watched": false, "rows": true} {
		var got struct {
			Function struct {
				Function *struct{ Callees, TransitiveCallees, Effects, Changed, Operations list }
			}
			Functions struct {
				Cohorts []struct {
					Key   string
					Exact bool
				}
			}
		}
		askGQL(t.Context(), t, rd, newSession(t), `{ function(name: "Service.`+name+`") { function {
			callees { complete } transitiveCallees { complete } effects: ops(effect: [Store]) { complete rows { place } }
			changed: collections(mode: [Insert, Update, Delete]) { complete rows { name } } operations: storeOperations { complete rows { place } } } }
			functions(named: "Service.`+name+`", match: EndsWith) { cohorts(along: Calls, target: {effect: [Store]}) { key exact } } }`, &got)
		f := got.Function.Function
		require.NotNil(t, f, name)
		require.Len(t, f.Effects.Rows, 1, "%s stores", name)
		require.Len(t, f.Changed.Rows, 1, name)
		require.Equal(t, cmp.Or(tables[name], "users"), f.Changed.Rows[0].Name)
		require.Len(t, f.Operations.Rows, 1, name)
		require.Len(t, got.Functions.Cohorts, 1)
		require.Equal(t, "reached", got.Functions.Cohorts[0].Key, name)
		require.True(t, f.Callees.Complete, "%s: where and what follows it are all it calls itself", name)
		for of, l := range map[string]list{"transitiveCallees": f.TransitiveCallees, "effects": f.Effects, "changed": f.Changed, "operations": f.Operations} {
			// its own operations are the one call, whose statement is known; what the gem's module may do lies behind it
			require.Equal(t, whole || of == "effects", l.Complete, "%s: %s", name, of)
		}
	}
}
