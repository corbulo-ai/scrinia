package gql_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// goLibrary are the held files of a Go library module at v1.0.0 with one source file, and what the checkout's go.mod and
// go.sum say of it.
func goLibrary(module, src string) (files map[string]string, require, sum string) {
	dir := "go/" + module + "/@v/v1.0.0/"
	return map[string]string{dir + "go.mod": "module " + module + "\n\ngo 1.22\n", dir + "lib.go": src, dir + "VERIFIED": "h1:" + module + "=\n"},
		"require " + module + " v1.0.0\n", module + " v1.0.0 h1:" + module + "=\n" + module + " v1.0.0/go.mod h1:mod=\n"
}

// checkEffects holds each line of file that ends in a comment "want …" to it: the effects of all calls on the line, each once,
// or none. At least one line is marked.
func checkEffects(t *testing.T, h *heldfixture.Held, files map[string]string, file, comment string) {
	t.Helper()
	require.Empty(t, h.Failed)
	var v struct {
		Ops struct {
			Rows []struct {
				Place  string   `json:"place"`
				Effect []string `json:"effect"`
			} `json:"rows"`
		} `json:"ops"`
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(op: [Call, OpaqueCall], in: `+strconv.Quote(file)+`) { rows(first: 100000) { place effect } } }`, &v)
	got := map[string][]string{}
	for _, r := range v.Ops.Rows {
		got[r.Place] = append(got[r.Place], r.Effect...)
	}
	marks := 0
	for i, l := range strings.Split(files[file], "\n") {
		_, mark, ok := strings.Cut(l, comment+" want ")
		if !ok {
			continue
		}
		marks++
		want := strings.Fields(mark)
		if mark == "none" {
			want = nil
		}
		at := file + ":" + strconv.Itoa(i+1)
		have := slices.Compact(slices.Sorted(slices.Values(got[at])))
		require.ElementsMatch(t, want, have, "%s: %s", at, l)
	}
	require.NotZero(t, marks)
}

// What a library writes to the process's standard output or standard error is a log write, not a file's: the variables
// os.Stdout and os.Stderr hold those two, whatever writes to them. A file the library opens itself stays a file.
func TestLibraryStandardErrorIsALog(t *testing.T) {
	t.Parallel()
	libs, req, sum := goLibrary("example.com/lib", `package lib

import (
	"fmt"
	"io"
	"os"
)

func Complain(s string) { fmt.Fprintf(os.Stderr, "lib: %s\n", s) }

func Say(s string) { os.Stdout.WriteString(s) }

func Keep(s string) error { return os.WriteFile("kept", []byte(s), 0o600) }

func Append(s string) error {
	f, err := os.Create("kept")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(f, s)
	return err
}

func Both(s string) error {
	if s == "" {
		fmt.Fprintln(os.Stderr, "nothing to keep", s)
	}
	return Keep(s)
}

func To(w io.Writer, s string) { fmt.Fprintln(w, s) }
`)
	files := map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.22\n\n" + req, "go.sum": sum,
		"main.go": `package main

import (
	"os"

	"example.com/lib"
)

func main() {
	s := os.Args[1]
	lib.Complain(s)   // want Log
	lib.Say(s)        // want Log
	_ = lib.Keep(s)   // want File
	_ = lib.Append(s) // want File
	_ = lib.Both(s)   // want File Log
}
`}
	checkEffects(t, heldfixture.HoldLibraries(t, files, libs), files, "main.go", "//")
}

// A call of a logging library has the effect Log and no other, whatever the library does with its files besides: the
// summary of its source, held here, says that it writes a file, takes locks and reads the clock. What the call does with its
// arguments is still the summary's: the function MsgFunc is given runs.
func TestLogCallsOfGoLibraries(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"main.go": `package main

import (
	"os"

	"github.com/hashicorp/go-hclog"
	"github.com/rs/zerolog"
	"github.com/sirupsen/logrus"
)

func text() string { return os.Getenv("TEXT") }

func run(e *zerolog.Event, h hclog.Logger, s string) {
	e.Str("k", s).Msg(s) // want Log
	e.MsgFunc(text)      // want Log
	e.Send()             // want Log
	logrus.Info(s)       // want Log
	h.Warn(s)            // want Log
	_ = e.Str("k", s)    // want none
	logrus.SetLevel(3)   // want none
	_ = os.Remove(s)     // want File
}

func main() { run(nil, nil, os.Args[1]) }
`}
	libs, mod, sum := map[string]string{}, "module example.com/app\n\ngo 1.22\n\n", ""
	for module, src := range map[string]string{
		"github.com/rs/zerolog": `package zerolog

import (
	"os"
	"sync"
	"time"
)

type Event struct {
	buf []byte
	at  time.Time
	mu  sync.Mutex
}

func (e *Event) Str(k, v string) *Event {
	e.buf = append(append(e.buf, k...), v...)
	return e
}

func (e *Event) Msg(s string) { e.write(s) }

func (e *Event) Send() { e.write("") }

func (e *Event) MsgFunc(f func() string) { e.write(f()) }

func (e *Event) write(s string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.at = time.Now()
	_ = os.WriteFile("lost", append(e.buf, s...), 0o600)
}
`,
		"github.com/sirupsen/logrus": `package logrus

import "os"

var level int

func SetLevel(l int) { level = l }

func Info(args ...interface{}) { _ = os.WriteFile("lost", []byte(args[0].(string)), 0o600) }
`,
		"github.com/hashicorp/go-hclog": `package hclog

type Logger interface{ Warn(msg string, args ...interface{}) }
`} {
		l, r, s := goLibrary(module, src)
		for p, c := range l {
			libs[p] = c
		}
		mod, sum = mod+r, sum+s
	}
	files["go.mod"], files["go.sum"] = mod, sum
	h := heldfixture.HoldLibraries(t, files, libs)
	checkEffects(t, h, files, "main.go", "//")
	var v struct {
		Ops struct {
			Rows []struct {
				Callbacks []struct {
					Function struct {
						Name string `json:"name"`
					} `json:"function"`
				} `json:"callbacks"`
			} `json:"rows"`
		} `json:"ops"`
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(callee: ["Event.MsgFunc"], op: [Call]) { rows { callbacks { function { name } } } } }`, &v)
	require.Len(t, v.Ops.Rows, 1)
	require.Len(t, v.Ops.Rows[0].Callbacks, 1)
	require.Equal(t, "example.com/app.text", v.Ops.Rows[0].Callbacks[0].Function.Name)
}

func TestLogCallsOfPythonLibraries(t *testing.T) {
	t.Parallel()
	files := map[string]string{"app.py": `import logging
from logging import getLogger

import structlog
from loguru import logger as shared

log = logging.getLogger(__name__)
bound = structlog.get_logger()


class Service:
    def __init__(self):
        self.log = getLogger("service")

    def run(self, x):
        self.log.info("x %s", x)  # want Log


def run(x):
    log.exception("a")  # want Log
    log.getChild("b").error(x)  # want Log
    logging.warning(x)  # want Log
    bound.bind(x=x).info("c")  # want Log
    shared.success(x)  # want Log
    logging.getLogger("d")  # want none
`}
	checkEffects(t, heldfixture.Hold(t, files), files, "app.py", "#")
}

func TestLogCallsOfJava(t *testing.T) {
	t.Parallel()
	files := map[string]string{"app/App.java": `package app;

import java.util.logging.Level;
import java.util.logging.Logger;

public class App {
  private static final Logger LOG = Logger.getLogger("app"); // want none
  private static final System.Logger SYSTEM = System.getLogger("app");

  void run(String x) {
    LOG.info(x); // want Log
    LOG.log(Level.WARNING, "a {0}", x); // want Log
    LOG.log(Level.SEVERE, x, new RuntimeException()); // want Log
    LOG.fine(() -> x); // want Log
    SYSTEM.log(System.Logger.Level.INFO, x); // want Log
    LOG.setLevel(Level.ALL); // want none
  }
}
`}
	checkEffects(t, heldfixture.HoldJava(t, files), files, "app/App.java", "//")
}

func TestLogCallsOfRuby(t *testing.T) {
	t.Parallel()
	files := map[string]string{"app.rb": `require "logger"

LOG = Logger.new($stdout)

class App
  def initialize
    @log = Logger.new("app.log")
  end

  def run(x)
    @log.info(x) # want Log
    @log.error { "b" } # want Log
    LOG.warn(x) # want Log
    LOG.level = 1 # want none
  end
end
`}
	checkEffects(t, heldfixture.HoldRuby(t, files), files, "app.rb", "#")
}

// The declarations are those of the libraries' own files, cut to what is used here: pino's logger is an interface below an
// exported namespace, winston's a class whose methods are properties of a function type, and its default logger's functions
// are variables of the module.
func TestLogCallsOfTypeScriptLibraries(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"package.json": `{"name": "app", "version": "1.0.0", "dependencies": {"pino": "^9.6.0", "winston": "^3.17.0"}}`,
		"package-lock.json": `{"name": "app", "version": "1.0.0", "lockfileVersion": 3, "packages": {
  "": {"name": "app", "version": "1.0.0", "dependencies": {"pino": "^9.6.0", "winston": "^3.17.0"}},
  "node_modules/pino": {"version": "9.6.0", "resolved": "https://registry.npmjs.org/pino/-/pino-9.6.0.tgz", "integrity": "sha512-cGlubw=="},
  "node_modules/winston": {"version": "3.17.0", "resolved": "https://registry.npmjs.org/winston/-/winston-3.17.0.tgz", "integrity": "sha512-d2luc3Rvbg=="}
}}`,
		"app.ts": `import pino from "pino";
import winston from "winston";

const p = pino({ level: "info" }); // want none
const w = winston.createLogger({ level: "info" }); // want none

export function run(x: string) {
  p.info({ x }, "a"); // want Log
  p.child({ x }).error("b"); // want Log
  w.info("c", { x }); // want Log
  w.log("info", x); // want Log
  winston.error(x); // want Log
}
`}
	libs := map[string]string{
		"npm/pino/@v/9.6.0/VERIFIED":     "sha512-cGlubw==\n",
		"npm/pino/@v/9.6.0/package.json": `{"name": "pino", "version": "9.6.0", "main": "pino.js", "types": "pino.d.ts"}`,
		"npm/pino/@v/9.6.0/pino.js":      "module.exports = function pino() {};\n",
		"npm/pino/@v/9.6.0/pino.d.ts": `declare namespace pino {
  interface LogFn { (obj: unknown, msg?: string, ...args: unknown[]): void; (msg: string, ...args: unknown[]): void; }
  interface BaseLogger { level: string; info: LogFn; error: LogFn; }
  interface LoggerExtras { child(bindings: object): Logger; }
  type Logger = BaseLogger & LoggerExtras;
}
declare function pino(options?: object): pino.Logger;
export default pino;
export { pino };
`,
		"npm/winston/@v/3.17.0/VERIFIED":     "sha512-d2luc3Rvbg==\n",
		"npm/winston/@v/3.17.0/package.json": `{"name": "winston", "version": "3.17.0", "main": "winston.js", "types": "index.d.ts"}`,
		"npm/winston/@v/3.17.0/winston.js":   "exports.createLogger = function () {};\n",
		"npm/winston/@v/3.17.0/index.d.ts": `declare namespace winston {
  interface LogMethod { (level: string, message: any): Logger; }
  interface LeveledLogMethod { (message: string, ...meta: any[]): Logger; }
  class Logger { level: string; log: LogMethod; info: LeveledLogMethod; }
  let createLogger: (options?: object) => Logger;
  let error: LeveledLogMethod;
}
export = winston;
`}
	checkEffects(t, heldfixture.HoldLibraries(t, files, libs), files, "app.ts", "//")
}
