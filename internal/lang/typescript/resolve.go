package typescript

import (
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// resolver resolves dependencies under one configuration: TypeScript 5.9's module
// resolution for its algorithm, run once for the type view and once for the run-time view.
type resolver struct {
	m       *manifests
	c       *config
	alg     algorithm
	paths   []pathMapping
	conds   []string
	baseURL string
	out     outputLayout
	stubs   *stubIndex // nil when the language runs without the stub artifact (a stub build)
}

// assetExts are specifier extensions of files that are no module the index translates: stylesheets, images,
// fonts, documents, data. A bundler loads them through plugins; TypeScript only through declarations.
var assetExts = map[string]bool{".css": true, ".scss": true, ".sass": true, ".less": true, ".styl": true, ".svg": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".avif": true, ".ico": true, ".bmp": true,
	".woff": true, ".woff2": true, ".ttf": true, ".otf": true, ".eot": true, ".html": true, ".txt": true, ".md": true,
	".mdx": true, ".wasm": true, ".json": true, ".json5": true, ".yaml": true, ".yml": true, ".toml": true,
	".graphql": true, ".gql": true, ".mp3": true, ".mp4": true, ".webm": true, ".wav": true, ".pdf": true, ".vue": true,
	".svelte": true, ".astro": true}

// resolve resolves one dependency of file.
func (r *resolver) resolve(file string, f fact) outcome { return r.resolveIn(file, f, false) }

// resolveRuntime resolves one dependency of file in the run-time view alone: the module that runs, whatever
// declaration file types it (the run-time reading of library code, summary_runtime.go).
func (r *resolver) resolveRuntime(file string, f fact) outcome { return r.resolveIn(file, f, true) }

// resolveIn resolves one dependency of file: in both views, or (runtime) in the run-time view alone.
func (r *resolver) resolveIn(file string, f fact, runtime bool) outcome {
	if f.Dynamic {
		return outcome{kind: outOpen, reason: model.ReasonDynamicName, detail: "the specifier is an expression"}
	}
	if r.c.err != "" {
		return outcome{kind: outUnresolved, reason: model.ReasonConfiguration, detail: r.c.err}
	}
	if f.Form == formJSXRuntime || f.Form == formJSXRuntimePragma {
		return r.jsxRuntime(file, f)
	}
	spec := f.Spec
	if f.Form != formReferencePath && f.Form != formReferenceTypes {
		if std, ok := builtin(spec); ok {
			return outcome{kind: outStandard, std: std, method: "builtin"}
		}
		if strings.HasPrefix(spec, "node:") {
			return outcome{kind: outUnresolved, reason: model.ReasonMissingDependency, detail: spec + " is no Node built-in"}
		}
		if i := strings.Index(spec, ":"); i > 1 && !strings.HasPrefix(spec, "#") {
			return outcome{kind: outUnresolved, reason: model.ReasonUnsupportedConstruct, detail: "a URL specifier"}
		}
	}
	if runtime {
		run, rm := r.view(file, f, viewRuntime)
		return r.stubbed(file, f, r.combine(file, f, nil, nil, run, rm))
	}
	d, _, _ := dialectOf(file)
	types, tm := r.view(file, f, viewTypes)
	if f.Form.typeOnly() || d == DialectDeclaration {
		return r.stubbed(file, f, r.combine(file, f, types, tm, nil, nil))
	}
	run, rm := r.view(file, f, viewRuntime)
	return r.stubbed(file, f, r.combine(file, f, types, tm, run, rm))
}

// combine joins the views: one file → exact; two files → a closed set of both; the type view's file alone → exact
// when only the type view applies (a type-only import, a declaration file: rm is nil), and open with the run-time
// view's reason when the run-time view was resolved and reached nothing (the module that runs is not established; the declaration file stays the alternative that types it); the run-time view's file alone → exact;
// none → the type view's reason.
func (r *resolver) combine(file string, f fact, t *hit, tm *miss, rt *hit, rm *miss) outcome {
	switch {
	case t != nil && rt != nil && t.path != rt.path:
		return outcome{kind: outClosed, alts: []alt{{viewTypes, t.key, t.path}, {viewRuntime, rt.key, rt.path}},
			method: t.method, detail: joinDetail(t.detail, rt.detail)}
	case t != nil && rt == nil && rm != nil:
		return outcome{kind: outOpen, alts: []alt{{viewTypes, t.key, t.path}}, reason: rm.reason, method: t.method,
			detail: joinDetail(t.detail, "run time: "+rm.detail)}
	case t != nil:
		return outcome{kind: outExact, alts: []alt{{viewTypes, t.key, t.path}}, method: t.method, detail: t.detail}
	case rt != nil:
		return outcome{kind: outExact, alts: []alt{{viewRuntime, rt.key, rt.path}}, method: rt.method, detail: rt.detail}
	}
	m := tm
	if m == nil {
		m = rm
	}
	o := outcome{kind: outUnresolved, reason: m.reason, detail: m.detail}
	if m.reason == model.ReasonMissingDependency && isBare(f.Spec) {
		name, _ := splitPackage(f.Spec)
		if pk := r.m.nearestPackage(file); pk != nil {
			if v, ok := r.m.locks.Locked(pk.dir, name, pk.deps[name]); ok {
				o.locked = v
			}
		}
	}
	return o
}

func joinDetail(a, b string) string {
	if a == "" || a == b {
		return b
	}
	if b == "" {
		return a
	}
	return a + "; " + b
}

// isRelative reports a relative or absolute path specifier.
func isRelative(spec string) bool {
	return spec == "." || spec == ".." || strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") || strings.HasPrefix(spec, "/")
}

// isBare reports a package specifier.
func isBare(spec string) bool { return !isRelative(spec) && !strings.HasPrefix(spec, "#") }

// mode is how a dependency is loaded: the "import" or "require" condition.
func (r *resolver) mode(file string, f fact) string {
	if f.Form.requireMode() {
		return "require"
	}
	if f.Form == formDynamicImport {
		return "import"
	}
	if (r.alg == algNode16 || r.alg == algNodeNext) && r.m.formatOf(file) != formatESM {
		return "require" // TypeScript emits a CommonJS file's import as require
	}
	return "import"
}

// esmStrict reports Node's ES module rules for relative specifiers: no extension probing, no directory index.
func (r *resolver) esmStrict(file string, f fact) bool {
	return (r.alg == algNode16 || r.alg == algNodeNext) && r.mode(file, f) == "import"
}

// conditionsFor are the export conditions a view matches ("default" always matches).
func (r *resolver) conditionsFor(file string, f fact, v view) []string {
	c := []string{r.mode(file, f)}
	if v == viewTypes {
		c = append(c, "types")
	}
	if r.alg == algNode16 || r.alg == algNodeNext {
		c = append(c, "node")
	}
	return append(c, r.conds...)
}

// view resolves under one view.
func (r *resolver) view(file string, f fact, v view) (*hit, *miss) {
	dir := dirOf(file)
	spec := f.Spec
	switch f.Form {
	case formReferencePath:
		return r.loadAs(join(dir, spec), v, true, "reference")
	case formReferenceTypes:
		return r.typeReference(file, spec)
	}
	if ext := path.Ext(spec); assetExts[ext] {
		if isRelative(spec) && v == viewTypes {
			if p := join(dir, strings.TrimSuffix(spec, ext)+".d"+ext+".ts"); r.m.sources[p] {
				return &hit{path: p, method: "relative"}, nil
			}
		}
		return nil, unsupported(ext + " module")
	}
	if isRelative(spec) {
		p := join(dir, spec)
		if p == "" {
			return nil, missing(spec + " leaves the checkout")
		}
		if r.alg == algClassic {
			return r.loadFile(p, v, "relative")
		}
		return r.loadAs(p, v, !r.esmStrict(file, f), "relative")
	}
	if strings.HasPrefix(spec, "#") {
		if r.alg == algNode10 || r.alg == algClassic {
			return nil, missing("package imports need node16, nodenext or bundler")
		}
		return r.packageImports(file, f, v)
	}
	if h, m, matched := r.viaPaths(spec, v); matched && h != nil {
		return h, nil
	} else if m != nil && m.reason != model.ReasonMissingDependency {
		return nil, m
	}
	if r.baseURL != "" {
		if h, _ := r.loadAs(join(r.baseURL, spec), v, true, "baseUrl"); h != nil {
			return h, nil
		}
	}
	if r.alg == algClassic {
		return r.classic(dir, spec, v)
	}
	return r.bare(file, f, v)
}
