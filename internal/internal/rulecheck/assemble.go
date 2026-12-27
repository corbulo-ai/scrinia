package main

import (
	"fmt"
	"go/ast"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/record"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// declSignatures reads interface methods of a Go module's source.
type declSignatures struct{ src *sources }

// interfaceMethodType finds an interface method's declaration; known is false when the package or an interface it
// embeds is not in the source, or the type is not an interface (then is is false and known true).
func (s declSignatures) interfaceMethodType(pkg, recv, name string) (*ast.FuncType, bool) {
	p, err := s.src.pkg(pkg)
	if err != nil {
		return nil, false
	}
	td, ok := p.types[recv]
	if !ok {
		return nil, false
	}
	t := tref{p, td.file, td.expr}
	if t.isInterface() != yes {
		return nil, true
	}
	ft, _, known := interfaceMethod(t, name, map[string]bool{})
	return ft, known
}

// endpointOf is the record form of a catalogue endpoint.
func endpointOf(e c.Endpoint) record.Endpoint {
	kind := map[model.PositionKind]string{model.PositionArg: "arg", model.PositionReceiver: "recv", model.PositionResult: "res"}[e.Kind]
	return record.Endpoint{Kind: kind, Index: int(e.Index), Field: e.Field, Below: e.Below}
}

// assembleOne assembles one rule as the catalogue loads it, with the module's declarations as its Signatures: the
// catalogue's own validation of the rule (callbacks, externals, facts, versions) and of its callbacks' arity.
func assembleOne(e c.Entry, sig c.Signatures) []string {
	_, err := c.New(&c.Package{ID: 1, Name: "rules", Entries: []c.Entry{e}, Signatures: sig})
	return joinedErrors(err)
}

// assembleFiles assembles every file's rules together, one catalogue package per file: what only the whole set
// shows (two files stating one callee for a common version).
func assembleFiles(files [][]c.Entry, names []string, sig c.Signatures) ([]string, error) {
	if len(files) > int(^model.FrameworkID(0)) {
		return nil, fmt.Errorf("%d rule files: more than catalogue packages can number", len(files))
	}
	pkgs := make([]*c.Package, 0, len(files))
	for i, es := range files {
		pkgs = append(pkgs, &c.Package{ID: model.FrameworkID(i + 1), Name: names[i], Entries: es, Signatures: sig})
	}
	_, err := c.New(pkgs...)
	return joinedErrors(err), nil
}

// joinedErrors lists the lines of the catalogue's error: it joins every failure it found, one per line.
func joinedErrors(err error) []string {
	if err == nil {
		return nil
	}
	return strings.Split(err.Error(), "\n")
}
