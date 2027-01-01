package memgraph

import (
	"unicode"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/internal/catalog/imports"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Whether another module can bring a type of its own to a call through an interface of the repository. In Go a value goes into an interface
// wherever its type has the methods; nobody has to name the interface for that. There are two ways for a type to come:
//
// The program loads the module. A driver may import another package of the repository, and then its methods can name what that declares; the
// program hands its value over like any other (use(driver.New())), or asserts it from an any. A library's part in the index does not state
// what it imports, so this is known not to be only where a method of the interface names a type of package main, which nobody can import, or
// where the repository uses no other module at all (alone).
//
// The other module imports the repository and is the program. A package main it cannot import. Of any other package it is asked whether
// something that another module can use leads to the interface (reachable), for it is not enough that this is unexported or under internal/:
// func New(s store) of a package that can be imported takes any type that fits. What leads there:
//
//   - an exported function, variable or constant of a package that can be imported, whose type is written with it;
//   - an exported type of such a package that carries it: by an exported field or method, or as what the type is made of;
//   - either of these through other types of the repository, unexported ones too: a function that gives a *server, which has an exported
//     method that takes the interface;
//   - an assertion to it, anywhere: the value may have come as an any;
//   - a wider interface of the repository, one with all its methods, to which one of these leads: its value goes into this one.
//
// Where in doubt it leads there.

// ownReach is what the repository's Go code declares that leads from one type to another, gathered while the declarations are read.
type ownReach struct {
	mains    map[string]bool     // by import path, whether every file there is of package main: a generator beside a library is one too
	carries  map[string][]string // of a type: the types that whoever has a value of it can bring a value to
	exported map[string][]string // of a package: the types that its exported declarations name, and its exported types
	asserted map[string]bool     // the types that a value is asserted to be
	imports  map[string]bool     // what its files, but for tests, import
	unstated bool                // some file does not state what it imports
	// of who calls (own_callers.go): the types that each method names, by type and name; what a type holds; and what is put into interfaces
	signatures map[string][]string
	holds      map[string][]string
	embeds     map[string][]string // of what it holds, what is embedded: its methods are the type's too
	boxes      []boxed
}

// note notes the declarations of f, a file of package pkg; key is the key of a type declaration's row.
func (r *ownReach) note(pkg string, f *model.FileFragment, key func(x int) string) {
	if r.carries == nil {
		r.mains, r.carries, r.exported, r.asserted, r.imports = map[string]bool{}, map[string][]string{}, map[string][]string{}, map[string]bool{}, map[string]bool{}
		r.holds, r.embeds = map[string][]string{}, map[string][]string{}
	}
	d := &f.Decls
	if in := f.Strings.At(f.Header.Package); !imports.ProgramTest(in) || f.Header.Class != model.CodeClassTest {
		was, noted := r.mains[pkg]
		r.mains[pkg] = imports.Program(in) && (was || !noted)
	}
	names := func(t model.TypeIx) []string {
		out, _ := namedTypes(&f.Types, &f.TypeMembers, t, func(s model.SymIx) (string, bool) { return fragSymKey(f, s) })
		return out
	}
	test := f.Header.Class == model.CodeClassTest
	r.unstated = r.unstated || !test && f.Header.Semantics&model.UnitImportsStated == 0
	for x, k := range d.Kind {
		outside := d.Flags[x]&(model.DeclExported|model.DeclOutside) != 0
		switch k {
		case model.DeclTypeDecl:
			t := key(x)
			if outside {
				r.exported[pkg] = append(r.exported[pkg], t)
			}
			of := r.madeOf(f, x, names)
			r.carries[t], r.holds[t] = append(r.carries[t], of...), append(r.holds[t], of...)
		case model.DeclField:
			if d.Parent[x] != model.NoDecl {
				t := key(int(d.Parent[x]))
				r.holds[t] = append(r.holds[t], names(d.Type[x])...)
				if model.FieldKind(d.Sub[x]) == model.FieldEmbedded {
					r.embeds[t] = append(r.embeds[t], names(d.Type[x])...)
				}
				if outside {
					r.carries[t] = append(r.carries[t], names(d.Type[x])...)
				}
			}
		case model.DeclCallable, model.DeclVariable, model.DeclTypeParam:
			if k == model.DeclTypeParam && d.Parent[x] != model.NoDecl { // its constraint is one of what has it
				outside = d.Flags[d.Parent[x]]&(model.DeclExported|model.DeclOutside) != 0
			}
			if !outside {
				continue
			}
			if recv := d.Recv[x]; k == model.DeclCallable && recv != model.NoStr && f.Strings.At(recv) != "" {
				t := pkg + "." + f.Strings.At(recv)
				of := names(d.Type[x])
				r.carries[t] = append(r.carries[t], of...)
				r.noteMethod(t, f.Strings.At(d.Name[x]), of)
				continue
			}
			r.exported[pkg] = append(r.exported[pkg], names(d.Type[x])...)
		case model.DeclImport:
			if s := d.Target[x]; !test && s != model.NoSym && int(s) < len(f.Syms.Pkg) && f.Syms.Pkg[s] != model.NoStr {
				r.imports[model.PackageImportPath(f.Strings.At(f.Syms.Pkg[s]))] = true
			} else if !test {
				r.unstated = true
			}
		case model.DeclInvalid, model.DeclParam, model.DeclResult, model.DeclNamespace, model.DeclVariant, model.DeclBase:
			// a parameter and a result are in the type of the function; the others are of no value
		}
	}
}

// madeOf are the types that type declaration x of f is made of: of an interface what its exported methods name and what it embeds, of a
// struct nothing here, for its fields have declarations of their own, and of any other the types it is written with.
func (r *ownReach) madeOf(f *model.FileFragment, x int, names func(model.TypeIx) []string) (out []string) {
	t := f.Decls.Type[x]
	if t == model.NoType || int(t) >= len(f.Types.Kind) || model.TypeDeclKind(f.Decls.Sub[x]) == model.TypeDeclStruct {
		return nil
	}
	if f.Types.Kind[t] != model.TypeInterface {
		return names(t)
	}
	for m := f.Types.Members[t].Off; m < f.Types.Members[t].Off+f.Types.Members[t].N; m++ {
		if f.TypeMembers.Kind[m] != model.MemberMethod || goExported(f.Strings.At(f.TypeMembers.Name[m])) {
			out = append(out, names(f.TypeMembers.Type[m])...)
		}
	}
	return out
}

func goExported(name string) bool {
	c, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(c)
}

// noteAsserted notes the types that body b asserts a value to be.
func (r *ownReach) noteAsserted(b *model.Body, key func(model.SymIx) (string, bool)) {
	if r.asserted == nil {
		r.asserted = map[string]bool{}
	}
	for i, k := range b.Ops.Kind {
		if k != model.OpTypeAssert {
			continue
		}
		names, _ := namedTypes(&b.Types, &b.TypeMembers, model.TypeIx(b.Ops.B[i]), key)
		for _, n := range names {
			r.asserted[n] = true
		}
	}
}

// importable reports whether another module can import the package.
func (r *ownReach) importable(pkg string) bool {
	return !r.mains[pkg] && !imports.Hidden(pkg)
}

// alone reports whether the repository uses no other module: it imports packages of its own and of the standard library alone.
func (o *ownInterfaces) alone() bool {
	if o.reach.unstated {
		return false
	}
	for pkg := range o.reach.imports {
		if !o.packages[pkg] && !imports.Standard(pkg) {
			return false
		}
	}
	return true
}

// closed are the interfaces of the repository to which no other module can bring a type.
func (o *ownInterfaces) closed() map[string]bool {
	alone, to, out := o.alone(), o.reachable(), map[string]bool{}
	for k := range o.declared {
		names, _ := o.asks(k)
		for n := range names {
			out[k] = out[k] || o.reach.mains[packageOf(n)]
		}
		out[k] = out[k] || alone && (o.reach.mains[packageOf(k)] || !to[k])
	}
	return out
}

// reachable are the types of the repository to which something leads that a module which imports it can use.
func (o *ownInterfaces) reachable() map[string]bool {
	r := &o.reach
	to := map[string]bool{}
	var next []string
	lead := func(types ...string) {
		for _, t := range types {
			if !to[t] {
				to[t], next = true, append(next, t)
			}
		}
	}
	for pkg, types := range r.exported {
		if r.importable(pkg) {
			lead(types...)
		}
	}
	for t := range r.asserted {
		lead(t)
	}
	methods := map[string]map[string]bool{}
	for k := range o.declared {
		_, methods[k] = o.asks(k)
	}
	for len(next) > 0 {
		t := next[0]
		next = next[1:]
		lead(r.carries[t]...)
		if wide := methods[t]; wide != nil {
			for k, m := range methods { // what is in the wider one goes into each that asks for less
				if !to[k] && containsAll(wide, m) {
					lead(k)
				}
			}
		}
	}
	return to
}

func containsAll(all, some map[string]bool) bool {
	for m := range some {
		if !all[m] {
			return false
		}
	}
	return true
}
