package golang

import (
	"go/ast"
	"go/types"
	"regexp"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// linknameLine is a two-word linkname directive: the local name and the declaration it is bound to.
var linknameLine = regexp.MustCompile(`^//go:linkname\s+(\S+)\s+(\S+)\s*$`)

// linkTarget splits a linkname target "importpath.name", "importpath.T.m" or "importpath.(*T).m" into the package
// path and the member ("name", or "T m" for a method); ok false when it names no member.
func linkTarget(target string) (pkg, member string, ok bool) {
	slash := strings.LastIndex(target, "/")
	dot := strings.Index(target[slash+1:], ".")
	if dot < 0 {
		return "", "", false
	}
	pkg, member = target[:slash+1+dot], target[slash+2+dot:]
	member = strings.NewReplacer("(*", "", ")", "", ".", " ").Replace(member) // "T m" for a method
	return pkg, member, pkg != "" && member != ""
}

// linkedFromOutside reports whether a linkname directive of the file lets code elsewhere bind function name: the one-word form `//go:linkname name`, or the two-word form on a function with a body, which
// pushes it to another package's name. The two-word form on a body-less function pulls a body in (boundElsewhere).
func (d *declTrans) linkedFromOutside(name string, hasBody bool) bool {
	for _, g := range d.f.Comments {
		for _, c := range g.List {
			fs := strings.Fields(c.Text)
			if len(fs) < 2 || fs[0] != "//go:linkname" || fs[1] != name {
				continue
			}
			if len(fs) == 2 || (len(fs) == 3 && hasBody) {
				return true
			}
		}
	}
	return false
}

// boundElsewhere records what binds function declaration di, which has no body: a linkname directive of the file
// naming it and another declaration (the two-word form: `//go:linkname local importpath.name`), else an assembly
// file of the package that defines its symbol. Neither: nothing is recorded (the declaration is only body-less).
func (d *declTrans) boundElsewhere(di model.DeclIx, name string, fd *ast.FuncDecl) {
	for _, g := range d.f.Comments {
		for _, c := range g.List {
			m := linknameLine.FindStringSubmatch(c.Text)
			if len(m) != 3 || m[1] != name {
				continue
			}
			if pkg, member, ok := linkTarget(m[2]); ok {
				d.fb.AddAttribute(di, model.AttributeLinkedBody, d.fb.String(pkg), d.fb.String(member), d.site(c))
				return
			}
		}
	}
	if file, ok := d.t.foreign[name]; ok {
		d.fb.AddAttribute(di, model.AttributeForeignBody, d.fb.String(file), model.NoStr, d.site(fd))
	}
}

// unseenWriters records in the file init scope what may set package variable v (name i of vs) without a Go statement
// naming it:
//   - the linker: go build -ldflags "-X path.v=text" replaces the start value of a variable of type string that has no
//     initialiser or a constant one, before the program runs: a write that may happen (ReasonBuildModeDependent);
//   - an assembly file of the package that uses its name, and a variable a linkname directive of the file binds to
//     another package's (`//go:linkname v importpath.w`: both names are one place): the address of v, or of w, is taken
//     here, so whoever holds it may write the variable, as with &v.
func (f *fn) unseenWriters(file *ast.File, vs *ast.ValueSpec, i int, v *types.Var, write func(int, model.ValIx)) {
	site := f.site(vs.Names[i])
	head := model.OpHead{Site: site, Prov: typedOpen, Type: f.typ(types.NewPointer(v.Type()))}
	if f.t.asmNames[v.Name()] {
		f.b.Ops().AddrGlobal(head, f.b.Sym(f.t.objSym(v)))
	}
	for _, g := range file.Comments {
		for _, c := range g.List {
			m := linknameLine.FindStringSubmatch(c.Text)
			if len(m) != 3 || m[1] != v.Name() {
				continue
			}
			if pkg, name, ok := linkTarget(m[2]); ok {
				f.b.Ops().AddrGlobal(head, f.b.Sym(translate.SymSpec{Kind: model.SymGlobal, Pkg: pkg, Name: name}))
			}
		}
	}
	if types.Unalias(v.Type()) != types.Typ[types.String] || embedded(file, vs) || !f.constantStart(vs, i) {
		return
	}
	text := func() model.ValIx {
		return f.b.OpaqueValue(translate.OpaqueSpec{Row: rowByNo(rD07), Kind: model.OpaqueValue, Reason: model.ReasonBuildModeDependent,
			Open: model.LayerValue, Site: site, Type: f.typ(v.Type()),
			Sym: f.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: v.Pkg().Path(), Name: "-ldflags -X " + v.Pkg().Path() + "." + v.Name()})}, typedOpen)
	}
	set, after := f.b.Block(), f.b.Block()
	f.b.Ops().Branch(site, typedOpen, text(), set, after)
	f.b.Start(set)
	write(i, text())
	f.b.Ops().Jump(site, typedExact, model.EdgeCNext, after)
	f.b.Start(after)
}

// constantStart reports whether name i of vs has no initialiser, or a constant one: what the linker can replace.
func (f *fn) constantStart(vs *ast.ValueSpec, i int) bool {
	if len(vs.Values) == 0 {
		return true
	}
	if len(vs.Values) != len(vs.Names) {
		return false
	}
	tv, ok := f.t.info.Types[vs.Values[i]]
	return ok && tv.Value != nil
}
