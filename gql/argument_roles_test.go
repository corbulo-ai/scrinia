package gql_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// rolesAt are, by the text of its line, what each argument of the calls with one of effects is to it, as "0 Path, 1 Data"; the effect first.
func rolesAt(t *testing.T, language string, files map[string]string, effects string) map[string]string {
	t.Helper()
	return rolesIn(t, languageReader(t, language, files), files, effects)
}

// rolesIn is rolesAt of files that rd reads.
func rolesIn(t *testing.T, rd query.Reader, files map[string]string, effects string) map[string]string {
	t.Helper()
	var got struct {
		Ops struct {
			Rows []struct {
				Place     string
				Effect    []string
				Arguments []struct {
					Position int
					Role     []string
				}
			}
		}
	}
	askGQL(t.Context(), t, rd, newSession(t), `{ ops(effect: [`+effects+`], op: [Call]) { rows(first: 200) { place effect arguments { position role } } } }`, &got)
	out := map[string]string{}
	for _, r := range got.Ops.Rows {
		said := []string{strings.Join(r.Effect, "+")}
		for _, a := range r.Arguments {
			if len(a.Role) > 0 {
				said = append(said, string(rune('0'+a.Position))+" "+strings.Join(a.Role, "|"))
			}
		}
		file, _, _ := strings.Cut(r.Place, ":")
		out[strings.TrimSpace(lineOf(t, map[string]string{file: files[file]}, r.Place))] = strings.Join(said, ", ")
	}
	return out
}

// TestArgumentRole_shell: a program that is started and a text that a shell reads are told apart, at the argument that is it.
func TestArgumentRole_shell(t *testing.T) {
	t.Parallel()
	require.Equal(t, map[string]string{
		`exec("ls " + a);`:                    "ProcExec+Schedule, 0 CommandLine",
		`execSync("ls " + a);`:                "ProcExec, 0 CommandLine",
		`execFile("ls", [a]);`:                "ProcExec+Schedule, 0 Command, 1 CommandArg",
		`spawn("ls", [a]);`:                   "ProcExec, 0 Command, 1 CommandArg",
		`writeFileSync("/tmp/" + a, "text");`: "File, 0 Path",
	}, rolesAt(t, "typescript", map[string]string{"package.json": "{}", "tsconfig.json": storeLayers["typescript"]["tsconfig.json"], "m.ts": `import { exec, execSync, execFile, spawn } from "node:child_process";
import { writeFileSync } from "node:fs";
export function f(a: string) {
  exec("ls " + a);
  execSync("ls " + a);
  execFile("ls", [a]);
  spawn("ls", [a]);
  writeFileSync("/tmp/" + a, "text");
}
`}, "ProcExec, File"))
}

// TestArgumentRole_python: what Python's standard library does with files, programs and the network is the effect of the call, and the
// argument that is the path, the program or the text a shell reads says so.
func TestArgumentRole_python(t *testing.T) {
	t.Parallel()
	const src = `import asyncio
import glob
import os
import shutil
import socket
import subprocess
import tarfile
import tempfile
import urllib.request
import zipfile
from pathlib import Path

import requests


def files(folder, name, text):
    with open(os.path.join(folder, name)) as f:  #= File, 0 Path
        f.read()  #= File
    out = open(name, mode="wb")  #= File, 0 Path
    out.write(text)  #= File, 0 Data
    os.remove(name)  #= File, 0 Path
    os.rename(name, folder)  #= File, 0 Path, 1 Path
    os.path.exists(name)  #= File, 0 Path
    shutil.copyfile(name, dst=folder)  #= File, 0 Path, 1 Path
    shutil.rmtree(folder)  #= File, 0 Path
    glob.glob(folder + "/*")  #= File, 0 Path|Pattern
    tempfile.mkdtemp(dir=folder)  #= File, 0 Path
    zipfile.ZipFile(name).extractall(folder)  #= File, 0 Path
    with tarfile.open(name) as t:  #= File, 0 Path
        t.extractall(folder)  #= File, 0 Path


def paths(folder, name, text):
    p = Path(folder) / name
    p.write_text(text)  #= File, 0 Data
    (p.parent / "x").unlink()  #= File
    with p.open("w") as f:  #= File
        f.write(text)  #= File, 0 Data


def annotated(p: Path):
    return p.read_text()  #= File


def programs(name, how):
    os.system("ls " + name)  #= ProcExec, 0 CommandLine
    subprocess.run(["ls", name])  #= ProcExec, 0 Command|CommandArg
    subprocess.run("ls " + name, shell=True)  #= ProcExec, 0 CommandLine
    subprocess.Popen(name, shell=how)  #= ProcExec, 0 CommandLine|Command|CommandArg
    subprocess.check_output("ls " + name, shell=False)  #= ProcExec, 0 Command|CommandArg
    subprocess.getoutput(name)  #= ProcExec, 0 CommandLine
    os.execvp("ls", ["ls", name])  #= ProcExec, 0 Command, 1 CommandArg


async def later(name):
    await asyncio.create_subprocess_shell("ls " + name)  #= ProcExec, 0 CommandLine


def network(address, text):
    urllib.request.urlopen(address, text)  #= Network, 0 URL, 1 Data
    s = socket.socket()
    s.connect(address)  #= Network, 0 Host
    requests.Session().post(address, data=text)  #= Network, 0 URL, 1 Data
    requests.get(address)  #= Network, 0 URL


def none(folder, name):
    os.path.join(folder, name)
    Path(folder).with_suffix(".x")
`
	files, want := map[string]string{"m.py": src}, map[string]string{}
	for _, line := range strings.Split(src, "\n") {
		if _, says, ok := strings.Cut(line, "#= "); ok {
			want[strings.TrimSpace(line)] = says
		}
	}
	require.Equal(t, want, rolesAt(t, "python", files, "File, ProcExec, Network"))
}

// TestArgumentRole_ruby: the same of Ruby's core and standard library. Argument 0 of a call is its block, given or not.
func TestArgumentRole_ruby(t *testing.T) {
	t.Parallel()
	const src = `require "fileutils"
require "net/http"
require "open3"
require "pathname"
require "tempfile"
require "zip"

module Rails
  module Extension
  end
end

class Service
  def files(folder, name, text)
    File.open(File.join(folder, name)) do |f| #= File, 1 Path
      f.read #= File
    end
    out = File.open(name, "w") #= File, 1 Path
    out.write(text) #= File, 1 Data
    File.write(name, text) #= File, 1 Path, 2 Data
    File.exist?(name) #= File, 1 Path
    File.rename(name, folder) #= File, 1 Path, 2 Path
    FileUtils.rm_rf(folder) #= File, 1 Path
    FileUtils.cp(name, folder) #= File, 1 Path, 2 Path
    Dir.glob(folder + "/*") #= File, 1 Path|Pattern
    IO.read(name) #= File+ProcExec, 1 Path|CommandLine
    open(name) #= File+ProcExec, 1 Path|CommandLine
    Zip::File.open(name) do |zip| #= File, 1 Path
      zip.extract("a", folder) #= File, 2 Path
    end
  end

  def paths(folder, name, text)
    p = Pathname.new(folder) + name
    p.write(text) #= File, 1 Data
    p.parent.join("x").delete #= File
    Rails.root.join(name).read #= File
  end

  def programs(name)
    system("ls " + name) #= ProcExec, 1 CommandLine
    system("ls", name) #= ProcExec, 1 Command, 2 CommandArg
    %x(ls #{name}) #= ProcExec, 1 CommandLine
    exec("ls", name) #= ProcExec, 1 Command, 2 CommandArg
    Process.spawn("ls " + name) #= ProcExec, 1 CommandLine
    Open3.capture3("ls", name) #= ProcExec, 1 Command, 2 CommandArg
    IO.popen(["ls", name]) #= ProcExec, 1 Command|CommandArg
    IO.popen("ls " + name) #= ProcExec, 1 CommandLine|Command|CommandArg
  end

  def network(address, text)
    Net::HTTP.get(address) #= Network, 1 URL
    Net::HTTP.post(address, text) #= Network, 1 URL, 2 Data
    http = Net::HTTP.new("host", 80)
    http.post(address, text) #= Network, 1 URL, 2 Data
    URI.open(address) #= Network, 1 URL
  end

  def none(folder, name, text)
    doc = File.open(name) { |f| Parser.new(f) } #= File, 1 Path
    doc.write(text)
    File.join(folder, File.basename(name))
    File.expand_path(name)
  end
end
`
	files, want := map[string]string{"m.rb": src}, map[string]string{}
	for _, line := range strings.Split(src, "\n") {
		if _, says, ok := strings.Cut(line, "#= "); ok {
			want[strings.TrimSpace(line)] = says
		}
	}
	require.Equal(t, want, rolesAt(t, "ruby", files, "File, ProcExec, Network"))
}

// TestInput_reachesFilesAndCommands: of a web application in Python and in Ruby, what a request sends is followed to the path that is opened
// and to the text a shell reads, through the calls that put them together; a call without a rule is a gap, never no effect.
func TestInput_reachesFilesAndCommands(t *testing.T) {
	t.Parallel()
	for language, c := range map[string]struct {
		files    map[string]string
		argument string
	}{
		"python": {map[string]string{"requirements.txt": "flask==3.0\n", "app.py": `import os
import poplib
import subprocess

from flask import Flask, request

app = Flask(__name__)


@app.route("/a")
def show():
    name = request.args.get("name")
    with open(os.path.join("/srv", name)) as f:  # in
        f.close()
    subprocess.run("ls " + name, shell=True)  # in
    with open("/etc/fixed"):  # none
        pass


def mail():
    poplib.POP3("host")
`}, "0"},
		"ruby": {map[string]string{"Gemfile": "gem \"rails\"\n", "config/routes.rb": "Rails.application.routes.draw do\n  get \"/a\", to: \"files#show\"\nend\n",
			"app/controllers/files_controller.rb": `require "net/imap"

class FilesController < ActionController::Base
  def show
    name = params[:name]
    File.read(File.join("/srv", name)) # in
    system("ls #{name}") # in
    File.read("/etc/fixed") # none
  end
end

def mail
  Net::IMAP.new("host")
end
`}, "1"},
	} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			var got struct {
				Ops struct {
					Cohorts []struct {
						Key  string
						Rows []struct{ Place string }
					}
				}
				Mail struct {
					Function struct{ Ops storeAnswer }
				}
			}
			askGQL(t.Context(), t, languageReader(t, language, c.files), newSession(t), `{ ops(effect: [File, ProcExec], op: [Call]) {
				cohorts(along: Origins, argument: `+c.argument+`, target: {input: true, threat: [remote]}) { key rows(first: 20) { place } } }
				mail: function(name: "mail") { function { ops(effect: [Network]) { complete rows { place } gaps { reason place read } } } } }`, &got)
			for _, k := range got.Ops.Cohorts {
				for _, r := range k.Rows {
					line := lineOf(t, c.files, r.Place)
					switch k.Key {
					case "reached":
						require.Contains(t, line, "# in")
					case "none":
						require.Contains(t, line, "# none")
					}
				}
			}
			var reached int
			for _, k := range got.Ops.Cohorts {
				if k.Key == "reached" {
					reached = len(k.Rows)
				}
			}
			require.Equal(t, 2, reached, "%+v", got.Ops.Cohorts)
			require.False(t, got.Mail.Function.Ops.Complete)
			require.Empty(t, got.Mail.Function.Ops.Rows)
		})
	}
}

// TestArgumentRole_code: a text that is made into code and run is told apart from a program that is started, in each language that
// has a function for it: the argument that is the code says so, and what it is put together of is followed to where it comes from. What a
// loader is given is a Module: the code that it names is run.
func TestArgumentRole_code(t *testing.T) {
	t.Parallel()
	for language, c := range map[string]struct {
		files map[string]string
		file  string
	}{
		"typescript": {map[string]string{"package.json": "{}", "tsconfig.json": storeLayers["typescript"]["tsconfig.json"], "m.ts": `export function calls(a: string, b: string) {
  eval("f(" + a + ")"); //= ProcExec, 0 Code
  new Function("x", "return " + a); //= ProcExec, 0 Code, 1 Code
  Function("return " + a); //= ProcExec, 0 Code
  new Function(...[b], "return " + a); //= ProcExec, 0 Code, 1 Code
  new Function("x", ...[b], "y", "return " + a); //= ProcExec, 0 Code, 1 Code, 2 Code, 3 Code
  eval("1 + 1"); //= ProcExec, 0 Code
  parse(a);
}
export async function loads(a: string) {
  await import(a); //= ProcExec, 0 Module
  await import("./" + a + ".js"); //= ProcExec, 0 Module
  await import("./b.js");
}
function parse(a: string) { return a; }
`, "b.ts": "export const b = 1;\n"}, "m.ts"},
		"python": {map[string]string{"requirements.txt": "jinja2==3.1.6\n", "m.py": `import importlib
import importlib.util
import runpy

from jinja2 import Environment, Template
from jinja2.sandbox import SandboxedEnvironment


def calls(a, b):
    eval("f(" + a + ")")  #= ProcExec, 0 Code
    exec("x = " + a, {})  #= ProcExec, 0 Code
    code = compile("x = " + a, "a name", "exec")  #= ProcExec, 0 Code
    eval("1 + 1")  #= ProcExec, 0 Code
    parse(a)


def loads(a):
    importlib.import_module(a)  #= ProcExec, 0 Module
    importlib.import_module("json")
    runpy.run_path(a + ".py")  #= ProcExec, 0 Module
    spec = importlib.util.spec_from_file_location("a name", a)  #= ProcExec, 1 Module


def templates(a):
    Template("<b>" + a + "</b>")  #= ProcExec, 0 Template
    Template("<b>{{ x }}</b>")
    Environment().from_string(a)  #= ProcExec, 0 Template
    env = SandboxedEnvironment(autoescape=True)
    env.from_string(source=a)  #= ProcExec, 0 Template
    env.from_string("fixed")


def parse(a):
    return a
`}, "m.py"},
		"ruby": {map[string]string{"m.rb": `require "erb"
require "json"

class Service
  def calls(a)
    eval("f(" + a + ")") #= ProcExec, 1 Code
    binding.eval(a) #= ProcExec, 1 Code
    Service.class_eval("def x; #{a}; end") #= ProcExec, 1 Code
    Service.class_eval do
      attr_reader :x
    end
    instance_eval(a) #= ProcExec, 1 Code
    "#{a}Service".safe_constantize #= ProcExec
    "Service".constantize
    Redis.new.eval(a) #= ProcExec, 1 Code
    ERB.new("<b>" + a + "</b>") #= ProcExec, 1 Code
    require a #= ProcExec, 1 Module
    a.constantize #= ProcExec
  end
end
`}, "m.rb"},
		"go": {map[string]string{"go.mod": "module m\n\ngo 1.25\n", "m.go": `package m

import (
	html "html/template"
	"plugin"
	"text/template"
)

func F(a string) {
	template.New("x").Parse("<b>" + a + "</b>") //= ProcExec, 0 Template
	template.New("x").Parse("<b>{{.}}</b>")
	html.New("x").Parse(a) //= ProcExec, 0 Template
	plugin.Open(a) //= ProcExec, 0 Module
}
`}, "m.go"},
	} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, saidAt(c.files[c.file]), rolesAt(t, language, c.files, "ProcExec"))
		})
	}
}

// TestArgumentRole_codeOfTheProgram: a method that the program itself calls eval or constantize is that method, and no text is run.
func TestArgumentRole_codeOfTheProgram(t *testing.T) {
	t.Parallel()
	require.Empty(t, rolesAt(t, "ruby", map[string]string{"m.rb": `class Formula
  def eval(text)
    text.size
  end

  def class_eval(text)
    text.size
  end

  def run(a)
    eval(a)
    self.class_eval(a)
    Formula.new.eval(a)
  end
end
`}, "ProcExec"))
}

// saidAt is what the lines of source say after "= " that their call is, by the line.
func saidAt(source string) map[string]string {
	want := map[string]string{}
	for _, line := range strings.Split(source, "\n") {
		if _, says, ok := strings.Cut(line, "= ProcExec"); ok {
			want[strings.TrimSpace(line)] = "ProcExec" + says
		}
	}
	return want
}

// TestArgumentRole_codeOrigin: the code that is run is followed to the parameter that is in it; a fixed text is a Literal alone.
func TestArgumentRole_codeOrigin(t *testing.T) {
	t.Parallel()
	for language, files := range map[string]map[string]string{
		"typescript": {"package.json": "{}", "tsconfig.json": storeLayers["typescript"]["tsconfig.json"],
			"m.ts": "export function f(a: string) {\n  eval(\"f(\" + a + \")\");\n  eval(\"1\");\n}\n"},
		"python": {"m.py": "def f(a):\n    eval(\"f(\" + a + \")\")\n    eval(\"1\")\n"},
	} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			var got struct {
				Ops struct {
					Rows []struct {
						Place   string
						Origins struct {
							Rows []struct {
								Kind string
								At   struct{ Op string }
							}
						}
					}
				}
			}
			askGQL(t.Context(), t, languageReader(t, language, files), newSession(t), `{ ops(effect: [ProcExec], op: [Call]) { rows(first: 9) { place origins(argument: 0) { rows { kind at { op } } } } } }`, &got)
			require.Len(t, got.Ops.Rows, 2)
			for _, r := range got.Ops.Rows {
				kinds := map[string]bool{}
				for _, o := range r.Origins.Rows {
					kinds[o.Kind] = true
				}
				fixed := strings.HasSuffix(r.Place, ":3")
				require.Equal(t, !fixed, kinds["NoCaller"], "the parameter, which nothing in the program gives a value: %s: %v", r.Place, kinds)
				require.True(t, kinds["Literal"], "%s: %v", r.Place, kinds)
			}
		})
	}
}
