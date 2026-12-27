package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/record"
	"github.com/corbulo-ai/scrinia/internal/lang/solidity"
)

// solidityLibrary is a Solidity package's declarations as the Solidity front end's header walk reads them: -src is
// the package's root (the directory of its package.json, whose name and version are -module's), and a callable's
// identity is the one a call of it names: Pkg the source unit (<package>/<file in the package>), Recv the library,
// contract or interface ("" for a free function), Name the function with its parameter types (max(uint256,uint256)):
// the overload the arguments select.
type solidityLibrary struct {
	root, module string
	by           map[c.Callee]solidity.LibraryCallable
}

func newSolidityLibrary(ctx context.Context, root, module, version string) (*solidityLibrary, error) {
	raw, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return nil, fmt.Errorf("-src is a package's root, which holds its package.json: %w", err)
	}
	var pj struct{ Name, Version string }
	if err := json.Unmarshal(raw, &pj); err != nil {
		return nil, fmt.Errorf("package.json: %w", err)
	}
	if pj.Name != module || pj.Version != version {
		return nil, fmt.Errorf("-src holds %s@%s, not %s@%s", pj.Name, pj.Version, module, version)
	}
	l, err := solidity.New()
	if err != nil {
		return nil, err
	}
	cs, err := l.LibraryCallables(ctx, root, module)
	if err != nil {
		return nil, err
	}
	lib := &solidityLibrary{root: root, module: module, by: map[c.Callee]solidity.LibraryCallable{}}
	for _, x := range cs {
		k := c.Callee{Pkg: x.Pkg, Recv: x.Recv, Name: x.Name}
		if prev, dup := lib.by[k]; dup {
			return nil, fmt.Errorf("%s declared twice (%s:%d, %s:%d)", k, prev.File, prev.Line, x.File, x.Line)
		}
		lib.by[k] = x
	}
	return lib, nil
}

func (l *solidityLibrary) declaration(r record.Record, name string, rep *report) decl {
	if !strings.HasPrefix(r.Pkg, l.module+"/") || !strings.HasSuffix(r.Pkg, ".sol") {
		rep.add(name, "identity", fmt.Sprintf("%s is not a source unit of package %s (<package>/<file>.sol)", r.Pkg, l.module))
		return nil
	}
	x, ok := l.by[c.Callee{Pkg: r.Pkg, Recv: r.Recv, Name: r.Name}]
	if !ok {
		rep.add(name, "declaration", fmt.Sprintf("no function %s%s in %s (a name states its parameters' types: f(uint256,address))", recvPrefix(r.Recv), r.Name, r.Pkg))
		return nil
	}
	if x.Vis == "private" {
		rep.add(name, "declaration", "private: no caller outside its library or contract can call it")
	}
	return solidityDecl{x}
}

func (l *solidityLibrary) find(callee c.Callee) decl {
	if x, ok := l.by[callee]; ok {
		return solidityDecl{x}
	}
	return nil
}

// field is not decided from Solidity declarations: no Solidity rule names a cell.
func (l *solidityLibrary) field(string, string, string) tri { return unknown }

func (l *solidityLibrary) interfaceMethod(pkg, recv, name string) (params, results int, is, known bool) {
	x, ok := l.by[c.Callee{Pkg: pkg, Recv: recv, Name: name}]
	if !ok {
		return 0, 0, false, false
	}
	return len(x.Params), len(x.Results), x.Owner == "interface", true
}

// cite: a source names the package, read at the rule's first version.
func (l *solidityLibrary) cite(cite citation, r record.Record) (root string, bad []string) {
	if cite.of != l.module {
		bad = append(bad, fmt.Sprintf("%s is not package %s: a source names the package", cite.of, l.module))
	}
	if v := r.Versions; v != nil && cite.version != v.Min {
		bad = append(bad, fmt.Sprintf("read at %s, but the rule's range starts at %s", cite.version, v.Min))
	}
	return l.root, bad
}

// solidityDecl is one Solidity callable. A library's or a free function is called with its arguments only (a
// library function attached by `using … for` takes the value it is called on as argument 0); a contract's or an
// interface's is called on an instance, its receiver.
type solidityDecl struct{ c solidity.LibraryCallable }

func (d solidityDecl) paramCount() int  { return len(d.c.Params) }
func (d solidityDecl) isVariadic() bool { return false }
func (d solidityDecl) resultCount() int { return len(d.c.Results) }
func (d solidityDecl) hasReceiver() bool {
	return d.c.Owner != "" && d.c.Owner != "library"
}
func (d solidityDecl) hasBody() bool { return d.c.Body }

func (d solidityDecl) slot(e record.Endpoint) (slotType, bool) {
	switch {
	case e.Kind == "arg" && e.Index >= 0 && e.Index < len(d.c.Params):
		return soliditySlot{d.c.Params[e.Index]}, true
	case e.Kind == "res" && e.Index >= 0 && e.Index < len(d.c.Results):
		return soliditySlot{d.c.Results[e.Index]}, true
	case e.Kind == "recv" && d.hasReceiver():
		return soliditySlot{solidity.LibraryParam{Type: d.c.Recv}}, true
	}
	return nil, false
}

// soliditySlot is a position's declared type: a reference type (with a data location, or bytes, string, an array or
// a mapping) holds memory a callee can write through when it is storage or memory; an elementary value type holds
// none; nothing in Solidity is nil.
type soliditySlot struct{ p solidity.LibraryParam }

func (s soliditySlot) isFunc() bool { return strings.HasPrefix(s.p.Type, "function(") }

func (s soliditySlot) pointerLike() tri {
	switch {
	case s.p.Loc == "storage" || s.p.Loc == "memory" || s.isFunc():
		return yes
	case s.p.Loc == "calldata":
		return no // read-only: a callee cannot write calldata
	case solidity.Elementary(s.p.Type):
		return no
	}
	return unknown
}

func (s soliditySlot) nilable() tri { return no }

func (s soliditySlot) function() (params, results int, is tri) {
	if s.isFunc() {
		return -1, -1, yes
	}
	if solidity.Elementary(s.p.Type) || s.p.Type == "bytes" || s.p.Type == "string" || strings.HasSuffix(s.p.Type, "]") ||
		strings.HasPrefix(s.p.Type, "mapping(") {
		return 0, 0, no
	}
	return 0, 0, unknown // a struct, enum or contract named: not read here
}

func (s soliditySlot) invocable() tri {
	_, _, fn := s.function()
	return fn
}

func (s soliditySlot) hasMethod(string) tri { return unknown }

func (s soliditySlot) text() string {
	if s.p.Loc != "" {
		return s.p.Type + " " + s.p.Loc
	}
	return s.p.Type
}

func (s soliditySlot) errorOrBool() bool { return s.p.Type == "bool" }

// entries are the skeleton's: the functions of libraries and the free functions a caller can call (not private).
// A contract's or an interface's function is called on an instance whose code the call does not name: it is
// listed as skipped.
func (l *solidityLibrary) entries() (out []skelEntry, skipped []string) {
	n := 0
	for _, k := range sortedCallees(l.by) {
		x := l.by[k]
		if x.Vis == "private" || x.Owner != "library" && x.Owner != "" {
			n++
			continue
		}
		out = append(out, skelEntry{pkg: x.Pkg, recv: x.Recv, name: x.Name, cited: l.module, file: x.File, line: x.Line, d: solidityDecl{x}})
	}
	return out, []string{fmt.Sprintf("%d functions of contracts and interfaces, or private: no rule written (a call of one names an instance, not the function)", n)}
}
