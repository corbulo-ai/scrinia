package typescript

import (
	"bufio"
	"bytes"
	"path"
	"regexp"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// manifestNames are the manifests the language reads by base name (index.html and nest-cli.json for their entry
// modules).
var manifestNames = map[string]bool{npmrcName: true, npm.YarnrcName: true, "package.json": true, "package-lock.json": true, "npm-shrinkwrap.json": true,
	"yarn.lock": true, "pnpm-lock.yaml": true, "bun.lock": true, npm.BunBinaryLock: true, "pnpm-workspace.yaml": true, "lerna.json": true, "jsconfig.json": true,
	"index.html": true, "nest-cli.json": true}

// isConfigName reports a tsconfig or jsconfig file: tsconfig.json, tsconfig.<name>.json, jsconfig.json.
func isConfigName(base string) bool {
	return base == "jsconfig.json" || base == "tsconfig.json" ||
		(strings.HasPrefix(base, "tsconfig.") && strings.HasSuffix(base, ".json"))
}

// Claims reports whether p is a source file of the language or a manifest it reads.
func (*Language) Claims(p string) bool {
	base := path.Base(p)
	if manifestNames[base] || isConfigName(base) {
		return true
	}
	_, _, ok := dialectOf(p)
	return ok
}

// testInfixes are the test runners' default name forms (vitest, jest, mocha, node:test, playwright): the infix
// before the source extension.
var testInfixes = []string{".test", ".spec"}

// generatedLines are the generated-code conventions of the ecosystem's generators: an @generated tag (protobuf-ts,
// Relay, openapi generators) or the Go convention line some TypeScript generators write (buf, sqlc).
var generatedLines = []*regexp.Regexp{regexp.MustCompile(`(^|[\s*/])@generated(\s|$)`),
	regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)}

// Classify classifies a claimed file by the tools' rules: node_modules is
// ignored (every tool resolves into it, none compiles it as the project's code), test files by the runners' name
// forms, generated code by its leading comment. Build-output directories and minified names are hints only.
func (*Language) Classify(p string, content []byte, _ lang.Tree) (lang.Classification, error) {
	c := lang.Classification{Class: model.CodeClassSource, Role: lang.RoleSource}
	base := path.Base(p)
	if inNodeModules(p) {
		c.Class, c.Ignored, c.Hints = model.CodeClassVendored, lang.IgnoredByToolRule, model.HintForeignVendor
		if manifestNames[base] || isConfigName(base) {
			c.Role = lang.RoleManifest
		}
		return c, nil
	}
	if manifestNames[base] || isConfigName(base) {
		c.Class, c.Role = model.CodeClassConfig, lang.RoleManifest
		return c, nil
	}
	if markupDocument(content) {
		// a Qt Linguist translation file (bitcoin's src/qt/locale/*.ts) shares the extension: no program
		c.Ignored, c.KnownForm = lang.IgnoredNotLanguage, true
		return c, nil
	}
	if strings.HasSuffix(base, ".min.js") {
		c.Hints |= model.HintGeneratedName
	}
	switch {
	case isTestName(base) || underTests(p):
		c.Class = model.CodeClassTest
	case generatedHeader(content):
		c.Class = model.CodeClassGenerated
	case minified(p, content):
		// a minifier's or bundler's output: library code, read where the repository's code uses it
		c.Class, c.Ignored = model.CodeClassVendored, lang.IgnoredMinified
	}
	return c, nil
}

// markupDocument reports content that opens as an XML document — an XML declaration (<?xml) or a document type
// declaration (<!DOCTYPE), after an optional byte order mark and whitespace — which no TypeScript or JavaScript
// source can begin with (<? and <! start no expression, statement or JSX element).
func markupDocument(content []byte) bool {
	b := bytes.TrimLeft(bytes.TrimPrefix(content, []byte("\xef\xbb\xbf")), " \t\r\n")
	return bytes.HasPrefix(b, []byte("<?xml")) || bytes.HasPrefix(b, []byte("<!DOCTYPE"))
}

func inNodeModules(p string) bool {
	return strings.HasPrefix(p, "node_modules/") || strings.Contains(p, "/node_modules/")
}

func underTests(p string) bool {
	return strings.HasPrefix(p, "__tests__/") || strings.Contains(p, "/__tests__/")
}

// isTestName reports "x.test.ts", "x.spec.mjs", ... for every claimed source extension (a declaration file's
// ".d" stays part of the stem), and the type tests "x.test-d.ts", "x.spec-d.tsx" (vitest typecheck's default
// include, **/*.{test,spec}-d.?(c|m)[jt]s?(x); tsd's *.test-d.ts).
func isTestName(base string) bool {
	stem := strings.TrimSuffix(base, path.Ext(base))
	for _, in := range testInfixes {
		if strings.HasSuffix(stem, in) || strings.HasSuffix(stem, in+".d") || strings.HasSuffix(stem, in+"-d") {
			return true
		}
	}
	return false
}

// generatedHeader reports a generated-code line among the comments before the first statement.
func generatedHeader(content []byte) bool {
	sc := bufio.NewScanner(bytes.NewReader(content))
	sc.Buffer(nil, len(content)+1)
	inBlock := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "":
			continue
		case inBlock || strings.HasPrefix(line, "/*"):
			inBlock = !strings.Contains(line, "*/")
		case strings.HasPrefix(line, "//"), strings.HasPrefix(line, "#!"):
		default:
			return false
		}
		for _, re := range generatedLines {
			if re.MatchString(line) {
				return true
			}
		}
	}
	return false
}
