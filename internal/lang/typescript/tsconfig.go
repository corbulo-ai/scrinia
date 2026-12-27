package typescript

import (
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// option is one compiler option's value with the config that set it (paths are relative to it).
type option struct {
	v   *npm.Value
	dir string // directory of the config file that set it
}

// rawConfig is one tsconfig or jsconfig file as written.
type rawConfig struct {
	path, dir string
	err       string // does not parse
	extends   []string
	opts      map[string]option // compilerOptions by lower-cased name
	files     *option
	include   *option
	exclude   *option
	refs      []string             // referenced config paths, resolved
	runs      map[string]runOption // the options of "ts-node" that change what it runs (ts_node.go)
	listed    bool                 // extends is an array
	extLine   uint32               // the line of extends
}

func readRawConfig(p string, b []byte) *rawConfig {
	rc := &rawConfig{path: p, dir: dirOf(p), opts: map[string]option{}}
	v, err := npm.ParseJSONC(b)
	if err == nil && v.Kind != npm.KindObject {
		err = fmt.Errorf("not a JSON object")
	}
	if err != nil {
		rc.err = fmt.Sprintf("%s does not parse: %v", p, err)
		return rc
	}
	rc.runs = runOptions(v, b)
	if e, ok := v.Get("extends"); ok {
		rc.listed, rc.extLine = e.Kind == npm.KindArray, npm.KeyLine(v, b, "extends")
		switch e.Kind {
		case npm.KindString:
			rc.extends = []string{e.Str}
		case npm.KindArray:
			xs, err := e.Strings()
			if err != nil {
				rc.err = fmt.Sprintf("%s: extends: %v", p, err)
				return rc
			}
			rc.extends = xs
		default:
			rc.err = fmt.Sprintf("%s: extends is neither a string nor an array", p)
			return rc
		}
	}
	if co, ok := v.Get("compilerOptions"); ok && co.Kind == npm.KindObject {
		for i, k := range co.Keys {
			rc.opts[strings.ToLower(k)] = option{v: co.Vals[i], dir: rc.dir}
		}
	}
	for key, dst := range map[string]**option{"files": &rc.files, "include": &rc.include, "exclude": &rc.exclude} {
		if x, ok := v.Get(key); ok {
			*dst = &option{v: x, dir: rc.dir}
		}
	}
	if refs, ok := v.Get("references"); ok && refs.Kind == npm.KindArray {
		for _, r := range refs.Items {
			rp, ok := r.StringAt("path")
			if !ok {
				continue
			}
			ref := join(rc.dir, rp)
			if ref != "" && !strings.HasSuffix(ref, ".json") {
				ref += "/tsconfig.json"
			}
			rc.refs = append(rc.refs, ref)
		}
	}
	return rc
}

// config is a project's effective configuration: its file's options merged over its extends chain.
type config struct {
	path, dir  string
	label      string       // the configuration's name in unit names and records: the config path, or "default"
	err        string       // why it cannot be read (it or a base); every import of its files is Configuration
	errReason  model.Reason // why, as a reason: Configuration
	jsconfig   bool         // a jsconfig.json (allowJs defaults on)
	synthetic  bool         // the default configuration of files with no config above them
	chain      []string     // the extends chain, depth-first from the file
	opts       map[string]option
	files      *option
	include    *option
	exclude    *option
	references []string
	missing    []missingBase // bases its chain names that are not in the checkout: completed without them
}

// resolveConfig merges rc over its extends chain. A base is a config file of the checkout (relative, or a
// workspace package's); one not in the checkout is a gap (apply), an extends cycle a Configuration error. The chain
// is bounded by the checkout's config files: a base visited twice on one chain is that cycle.
func (m *manifests) resolveConfig(rc *rawConfig) *config {
	c := &config{path: rc.path, dir: rc.dir, label: rc.path, opts: map[string]option{}, references: rc.refs,
		jsconfig: strings.HasSuffix(rc.path, "jsconfig.json")}
	if rc.err != "" {
		c.err, c.errReason = rc.err, model.ReasonConfiguration
		return c
	}
	if err := m.apply(c, rc, map[string]bool{rc.path: true}); err != nil {
		c.err, c.errReason = err.msg, err.reason
	}
	return c
}

// missingBase is a base an extends entry names that is not in the checkout (a package not installed, as
// "@grafana/tsconfig" when node_modules is not checked out): the configuration is completed without it, a gap of
// reason MissingDependency that the resolve step's coverage names (coverage.go).
type missingBase struct {
	config string // the config file whose extends names it
	spec   string // the extends entry as written
}

// configErr is why a configuration cannot be completed.
type configErr struct {
	msg    string
	reason model.Reason
}

// apply merges rc's bases (in order) and then rc itself into c. A base not in the checkout is skipped and recorded
// in c.missing: the options it might have set keep the values the code uses for an option no config states —
// moduleResolution from module, module from target, target ES5 (so node10: options.go algorithm); no baseUrl, paths
// or customConditions; allowJs off (on for a jsconfig); jsx unset (the automatic runtime the build chooses,
// jsx_runtime.go); lib the default of target, types the installed @types (std_scope.go); useDefineForClassFields
// from target (lower_class.go); no outDir, declarationDir, rootDir or composite; files, include and exclude unset
// (include "**/*"). The file's own options and its readable bases are merged as for any chain.
func (m *manifests) apply(c *config, rc *rawConfig, onChain map[string]bool) *configErr {
	for _, ext := range rc.extends {
		bp, ok := m.extendsTarget(rc.dir, ext)
		if !ok {
			if mb := (missingBase{config: rc.path, spec: ext}); !slices.Contains(c.missing, mb) { // a base reached twice
				c.missing = append(c.missing, mb)
			}
			continue
		}
		base := m.raw[bp]
		if base.err != "" {
			return &configErr{fmt.Sprintf("%s extends %s: %s", rc.path, bp, base.err), model.ReasonConfiguration}
		}
		if onChain[bp] {
			return &configErr{fmt.Sprintf("%s: extends cycle through %s", rc.path, bp), model.ReasonConfiguration}
		}
		c.chain = append(c.chain, bp)
		onChain[bp] = true
		if err := m.apply(c, base, onChain); err != nil {
			return err
		}
		delete(onChain, bp)
	}
	for k, o := range rc.opts {
		c.opts[k] = o
	}
	for _, f := range []struct {
		src *option
		dst **option
	}{{rc.files, &c.files}, {rc.include, &c.include}, {rc.exclude, &c.exclude}} {
		if f.src != nil {
			*f.dst = f.src
		}
	}
	return nil
}

// extendsTarget resolves an extends entry: a relative path (".json" added when the file has none), or a config of
// a workspace package ("pkg" → its "tsconfig" field or tsconfig.json; "pkg/sub" → that file).
func (m *manifests) extendsTarget(dir, ext string) (string, bool) {
	for _, cand := range m.extendsCandidates(dir, ext) {
		if _, ok := m.raw[cand]; ok {
			return cand, true
		}
	}
	return "", false
}

// extendsCandidates are the files an extends entry may name, in the order TypeScript tries them (extendsTarget).
func (m *manifests) extendsCandidates(dir, ext string) []string {
	if strings.HasPrefix(ext, "./") || strings.HasPrefix(ext, "../") || ext == "." || ext == ".." {
		p := join(dir, ext)
		if p == "" {
			return nil
		}
		return []string{p, p + ".json"}
	}
	name, sub := splitPackage(ext)
	pkgDir, ok := m.linkedPackage(dir, name)
	if !ok {
		return nil
	}
	if sub == "" {
		f := "tsconfig.json"
		if pk := m.pkgs[join(pkgDir, "package.json")]; pk != nil && pk.tsconfigField != "" {
			f = pk.tsconfigField
		}
		sub = f
	}
	return []string{join(pkgDir, sub), join(pkgDir, sub) + ".json", join(pkgDir, sub+"/tsconfig.json")}
}

// splitPackage splits a bare specifier into its package name and subpath ("@s/p/x/y" → "@s/p", "x/y").
func splitPackage(spec string) (name, sub string) {
	parts := strings.SplitN(spec, "/", 3)
	if strings.HasPrefix(spec, "@") && len(parts) >= 2 {
		name = parts[0] + "/" + parts[1]
		if len(parts) == 3 {
			sub = parts[2]
		}
		return name, sub
	}
	name, sub, _ = strings.Cut(spec, "/")
	return name, sub
}
