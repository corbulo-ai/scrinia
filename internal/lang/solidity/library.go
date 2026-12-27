package solidity

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The library hunt checks a rule file against a library's declarations and writes a library's
// skeleton from them. A Solidity library is Solidity source (a package's .sol files); its declarations are read
// here by this front end's own header walk (readHeader), never by a second parser.

// LibraryParam is one parameter or result of a library callable as declared: its type (canonical) and data
// location ("" for a value type).
type LibraryParam struct{ Type, Loc string }

// LibraryCallable is one callable a library package declares: its identity as a call of it is named (Pkg the
// package's source unit, <package>/<file path in the package>; Recv the library, contract or interface, "" for a
// free function; Name the function with its parameter types, name(t1,t2), which tells overloads apart), the kind
// of its owner ("library", "contract", "abstract-contract", "interface", "" for a free function), its visibility as
// written, whether it has a body, its declaration (file relative to the package root, 1-based line), parameters
// and results.
type LibraryCallable struct {
	Pkg, Recv, Name string
	Owner, Vis      string
	Body            bool
	File            string
	Line            int
	Params, Results []LibraryParam
}

// CallableName is the identity of a function of an imported library a call names: its name and its parameters'
// canonical types (Solidity documentation, "Function Overloading": the arguments' types select the overload).
func CallableName(name string, types []string) string {
	return name + "(" + strings.Join(types, ",") + ")"
}

// overloadKey is the overload key of callable f (model.Syms.Overload): its name with its parameters' types as its
// declaration states them, data locations apart (CallableName). A call that names f carries it, and a catalogue rule
// of f is keyed by it.
func overloadKey(f *funcFact) string {
	types := make([]string, len(f.Params))
	for i, s := range f.Params {
		types[i] = s.Type
	}
	return CallableName(f.Name, types)
}

// LibraryCallables reads every .sol file under root (a package's root: the directory its package.json is in) and
// lists the functions its libraries, contracts and interfaces and its free functions declare, keyed under pkg (the
// package's name), sorted by identity. A file that does not parse, or whose declarations the walk cannot read, is
// an error.
func (l *Language) LibraryCallables(ctx context.Context, root, pkg string) ([]LibraryCallable, error) {
	var files []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".sol") {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []LibraryCallable
	for _, p := range files {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil, err
		}
		rel = filepath.ToSlash(rel)
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		h, err := l.readHeader(ctx, b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", rel, err)
		}
		if len(h.Unread) > 0 || len(h.Gaps) > 0 {
			return nil, fmt.Errorf("%s: the declaration walk does not read all of it (%d unread, %d syntax gaps)", rel, len(h.Unread), len(h.Gaps))
		}
		owners := map[string]string{}
		for _, c := range h.Contracts {
			owners[c.Name] = declKindNames[c.Kind]
		}
		for _, f := range h.Funcs {
			if f.Kind != fnFunction {
				continue
			}
			c := LibraryCallable{Pkg: pkg + "/" + rel, Recv: f.Owner, Owner: owners[f.Owner], Vis: f.Vis, Body: f.Body,
				File: rel, Line: int(f.Line)}
			for _, s := range f.Params {
				c.Params = append(c.Params, LibraryParam{s.Type, s.Loc})
			}
			for _, s := range f.Results {
				c.Results = append(c.Results, LibraryParam{s.Type, s.Loc})
			}
			c.Name = overloadKey(&f)
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Pkg != b.Pkg {
			return a.Pkg < b.Pkg
		}
		if a.Recv != b.Recv {
			return a.Recv < b.Recv
		}
		return a.Name < b.Name
	})
	return out, nil
}

// Elementary reports a canonical elementary value type (Solidity documentation, "Value Types"): bool, address,
// address payable, intN and uintN, bytesN (1 to 32), fixed and ufixed. bytes and string are reference types.
func Elementary(t string) bool {
	switch t {
	case "bool", "address", "address payable":
		return true
	}
	for _, p := range []string{"uint", "int", "bytes", "ufixed", "fixed"} {
		rest, ok := strings.CutPrefix(t, p)
		if !ok || rest == "" {
			continue
		}
		if strings.Trim(rest, "0123456789x") == "" {
			return true
		}
	}
	return false
}
