package golang

import (
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"
)

// header is what the comment block and import declarations of a file say.
type header struct {
	Package    string   // package clause name
	Imports    []string // import paths in source order
	Facts      facts    // build-relevant facts
	Generated  bool     // carries the generated-code line
	Source     string   // the input file a generated file's header names ("// source: x.proto"); "" when it names none
	ParseError string   // the header does not parse
}

// generatedLine is the go command's generated-code convention (go.dev/s/generatedcode).
var generatedLine = regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)

// sourceLine is the header line with which protoc-gen-go and sqlc name a generated file's input.
var sourceLine = regexp.MustCompile(`^// source: (\S+)$`)

// readHeader parses a file's package clause, imports and the comments before the package clause.
func readHeader(name string, src []byte, e *env) header {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ImportsOnly|parser.ParseComments)
	if f == nil {
		return header{ParseError: err.Error()}
	}
	h := header{Package: f.Name.Name}
	if err != nil {
		h.ParseError = err.Error()
	}
	var lines []string
	for _, g := range f.Comments {
		if g.Pos() >= f.Package {
			break
		}
		for _, c := range g.List {
			lines = append(lines, c.Text)
			if generatedLine.MatchString(c.Text) {
				h.Generated = true
			}
			if m := sourceLine.FindStringSubmatch(c.Text); len(m) == 2 && h.Source == "" {
				h.Source = m[1]
			}
		}
	}
	h.Facts.Expr, h.Facts.ExprBroken = headerConstraint(lines)
	h.Facts.NameOS, h.Facts.NameArch = nameConstraint(name, e.knownOS, e.knownArch)
	for _, im := range f.Imports {
		p, err := strconv.Unquote(im.Path.Value)
		if err != nil {
			continue
		}
		if p == "C" {
			h.Facts.Cgo = true
		}
		h.Imports = append(h.Imports, p)
	}
	return h
}

// requiresTag reports whether every configuration satisfying expr sets tag: whether expr with tag unset is
// unsatisfiable (the satisfiability search over its other tags, the platform none and toolchain go1.0). When it cannot
// decide, undecided says why (a constraint that does not parse; the search passing its work fuse, a defect of the
// index), req is false and the file is recorded Uncovered with that reason (cover), never classified by a guess.
func requiresTag(expr, tag string) (req bool, undecided uncoveredReason) {
	if expr == "" {
		return false, 0
	}
	ts, err := atoms(expr)
	if err != nil {
		return false, uncoveredParse
	}
	if !contains(ts, tag) {
		return false, 0
	}
	var others []string
	for _, t := range without(ts, tag) {
		if !fixedTags[t] && !strings.HasPrefix(t, "go1.") {
			others = append(others, t)
		}
	}
	s, err := newSearch(expr, others)
	if err != nil {
		return false, uncoveredParse
	}
	s.assign[tag] = false
	f := facts{Expr: expr}
	ok := s.first(func(set []string) bool { return f.matches(Config{GOOS: "none", GOARCH: "none", Tags: set}, "go1.0") })
	if s.tripped() {
		return false, uncoveredBudget
	}
	return !ok, 0
}

// toolingTags are the tags whose requirement classifies a file as tooling.
var toolingTags = []string{"tools", "ignore"}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
