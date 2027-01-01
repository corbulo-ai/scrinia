// Package runtimecode is the catalogue of the library functions that make a program, a template or an expression of a text, and of the
// loaders that run what a name or a path names: which argument is the text, and which the name. What a language has for it of its own is in
// that language's packages (js/ecma, pysystem, rubysystem, libc).
//
// Each rule states two things: the effect ProcExec, and the argument. A text that is written at the call is the program's own: a template, an
// expression or a module that it names has no such effect (catalog.LabelsWhere, Fixed), and the argument says what it is all the same. What only
// makes something of the text waits for nothing outside the program (EffectWaitNothing); what runs it says nothing of that.
//
// None states a version: each was read at the version its group names, and holds for what the callee's name and its first parameters are.
package runtimecode

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"handlebars", "mustache", "ioredis", "jinja2", "goja", "mlua", "minijinja"}

// The catalogue packages, one for each language.
var (
	Go         = &c.Package{ID: 392, Name: "runtimecode", Entries: inGo()}
	Python     = &c.Package{ID: 382, Name: "runtimecodepy", Entries: inPython()}
	TypeScript = &c.Package{ID: 383, Name: "runtimecodejs", Entries: inTypeScript()}
	Rust       = &c.Package{ID: 384, Name: "runtimecoders", Entries: inRust()}
)

const (
	code     = model.EffectCode
	template = model.EffectTemplateText
	module   = model.EffectModule
)

// makes is the rule of a callee that makes something of the text at.
func makes(callee c.Callee, role model.EffectRole, at c.Endpoint, source string) c.Entry {
	e := runs(callee, role, at, source)
	e.Roles = append(e.Roles, c.OperandRole{Role: model.EffectWaitNothing})
	return e
}

// runs is the rule of a callee that runs the text at, or what it names.
func runs(callee c.Callee, role model.EffectRole, at c.Endpoint, source string) c.Entry {
	e := c.Entry{Labels: []model.LabelKind{model.LabelProcExec}, Roles: []c.OperandRole{{Role: role, At: at}}, Beside: true, Source: source}
	if role != code {
		e.Where = &c.LabelsWhere{At: c.Arg(at.Index), Fixed: true}
	}
	return c.Rule(callee, e)
}

// inGo: plugin.Open loads a shared object and runs its init functions; rego.Query and rego.Module give an OPA evaluation a query and the
// source of a policy; a cel Env makes an expression of a text; a goja Runtime runs JavaScript (goja is often used as a fork of the same API).
func inGo() []c.Entry {
	out := []c.Entry{runs(c.Fn("plugin", "Open"), module, c.Arg(0), "go1.25.7 plugin/plugin.go:83")}
	for _, pkg := range []string{"github.com/open-policy-agent/opa/v1/rego", "github.com/open-policy-agent/opa/rego"} {
		const source = "opa 1.20.1 v1/rego/rego.go:936 Query(q), :1053 Module(filename, input); rego/rego.go:282, 362"
		out = append(out, makes(c.Fn(pkg, "Query"), template, c.Arg(0), source), makes(c.Fn(pkg, "Module"), template, c.Arg(1), source))
	}
	for _, pkg := range []string{"cel.dev/cel-go/cel", "github.com/google/cel-go/cel"} {
		for _, name := range []string{"Compile", "Parse"} {
			out = append(out, makes(c.M(pkg, "Env", name), template, c.Arg(0), "cel-go 0.33.2 cel/env.go:563 Compile(txt), :764 Parse(txt)"))
		}
	}
	for _, pkg := range []string{"github.com/dop251/goja", "github.com/elastic/goja"} {
		const source = "elastic/goja v0.0.0-20190128172624 runtime.go:769 Compile(name, src, strict), :782 MustCompile, :859 RunString(str), :864 RunScript(name, src)"
		out = append(out, makes(c.Fn(pkg, "Compile"), code, c.Arg(1), source), makes(c.Fn(pkg, "MustCompile"), code, c.Arg(1), source),
			runs(c.M(pkg, "Runtime", "RunString"), code, c.Arg(0), source), runs(c.M(pkg, "Runtime", "RunScript"), code, c.Arg(1), source))
	}
	// the argument that is the template is the roles package's to say
	for _, pkg := range []string{"text/template", "html/template"} {
		out = append(out, c.Rule(c.M(pkg, "Template", "Parse"), c.Entry{Labels: []model.LabelKind{model.LabelProcExec}, Where: &c.LabelsWhere{At: c.Arg(0), Fixed: true},
			Source: "go1.25.7 text/template/template.go:205 and html/template/template.go:186 Parse(text)"}))
	}
	return out
}

// inPython: the loaders of the standard library, and the template engines. A Template of Mako holds Python that it runs.
func inPython() []c.Entry {
	const (
		loaders = "CPython 3.10 Lib/importlib/__init__.py:108 import_module(name, package), _bootstrap_external.py:721 spec_from_file_location(name, location), " +
			"Lib/runpy.py:199 run_module(mod_name), :260 run_path(path_name); Library Reference, Built-in Functions: __import__(name, …)"
		jinja  = "jinja2 3.1.6 environment.py:1092 from_string(source), :1167 Template(source), :773 compile_expression(source)"
		django = "django template/base.py:145 Template(template_string), template/engine.py Engine.from_string(template_code)"
	)
	out := []c.Entry{
		runs(c.Fn("py:importlib", "import_module"), module, c.Named(0, "name"), loaders),
		runs(c.Fn("py:builtins", "__import__"), module, c.Named(0, "name"), loaders),
		makes(c.Fn("py:importlib.util", "spec_from_file_location"), module, c.Named(1, "location"), loaders),
		runs(c.Fn("py:runpy", "run_path"), module, c.Named(0, "path_name"), loaders),
		runs(c.Fn("py:runpy", "run_module"), module, c.Named(0, "mod_name"), loaders),
	}
	for _, pkg := range []string{"py:jinja2", "py:jinja2.environment"} {
		out = append(out, makes(c.M(pkg, "Environment", "from_string"), template, c.Named(0, "source"), jinja),
			makes(c.M(pkg, "Environment", "compile_expression"), template, c.Named(0, "source"), jinja), makes(c.Fn(pkg, "Template"), template, c.Named(0, "source"), jinja))
	}
	for _, class := range []string{"SandboxedEnvironment", "ImmutableSandboxedEnvironment"} {
		out = append(out, makes(c.M("py:jinja2.sandbox", class, "from_string"), template, c.Named(0, "source"), jinja))
	}
	for _, pkg := range []string{"py:django.template", "py:django.template.base"} {
		out = append(out, makes(c.Fn(pkg, "Template"), template, c.Named(0, "template_string"), django))
	}
	for _, pkg := range []string{"py:django.template", "py:django.template.engine"} {
		out = append(out, makes(c.M(pkg, "Engine", "from_string"), template, c.Named(0, "template_code"), django))
	}
	return out
}

// inTypeScript: Node's vm, require with a name that is not fixed, the template engines, and the script that a Redis server runs.
func inTypeScript() []c.Entry {
	const (
		vm         = "Node.js API, vm: runInContext(code, …), runInNewContext(code, …), runInThisContext(code, …), new Script(code), compileFunction(code, …)"
		handlebars = "handlebars 4.7.9 types/index.d.ts:76 compile(input), :77 precompile(input)"
		mustache   = "mustache 4.2.0 mustache.js:743 parse(template), :751 render(template, view, …)"
		redis      = "ioredis 5.8.2 and 6.2.0 built/utils/RedisCommander.d.ts: eval(script, numkeys, …): Lua that the server runs"
	)
	out := []c.Entry{runs(c.Fn("globalThis", "require"), module, c.Arg(0), "Node.js API, Modules: require(id)")}
	for _, name := range []string{"runInContext", "runInNewContext", "runInThisContext"} {
		out = append(out, runs(c.Fn("node:vm", name), code, c.Arg(0), vm))
	}
	out = append(out, makes(c.Fn("node:vm", "compileFunction"), code, c.Arg(0), vm), makes(c.M("node:vm", "Script", "constructor"), code, c.Arg(0), vm))
	for _, name := range []string{"compile", "precompile"} {
		for _, callee := range []c.Callee{c.Fn("npm:handlebars", name), c.M("npm:handlebars", "Handlebars", name)} {
			out = append(out, makes(callee, template, c.Arg(0), handlebars))
		}
	}
	for _, callee := range []c.Callee{c.Fn("npm:mustache", "render"), c.Fn("npm:mustache", "parse"), c.M("npm:mustache", "Writer", "render"), c.M("npm:mustache", "Writer", "parse")} {
		out = append(out, makes(callee, template, c.Arg(0), mustache))
	}
	for _, recv := range []string{"Redis", "Cluster", "Commander", "RedisCommander"} {
		out = append(out, runs(c.M("npm:ioredis", recv, "eval"), code, c.Arg(0), redis))
	}
	return out
}

// inRust: a Lua state's chunk, and the templates and expressions of an environment of minijinja.
func inRust() []c.Entry {
	const jinja = "minijinja 3.1.0 src/environment.rs:169 add_template(name, source), :422 template_from_str(source), :461 render_str(source, ctx), :698 compile_expression(expr)"
	out := []c.Entry{makes(c.M("mlua", "Lua", "load"), code, c.Arg(0), "mlua 0.12.3 src/state.rs:1438 load(chunk)"),
		makes(c.M("minijinja", "Environment", "add_template"), template, c.Arg(1), jinja)}
	for _, name := range []string{"template_from_str", "render_str", "compile_expression"} {
		out = append(out, makes(c.M("minijinja", "Environment", name), template, c.Arg(0), jinja))
	}
	return out
}
