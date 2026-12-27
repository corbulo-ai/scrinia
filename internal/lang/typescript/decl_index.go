package typescript

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// declIndex is a module's declarations by the identifiers translation asks about them, built once when the
// declaration walk ends (analyze): each question reads its few declarations, never every declaration of the
// module. The declarations do not change after the walk (markExported sets only flags the index does not read).
type declIndex struct {
	children  map[int][]int       // a declaration's children (parent -1: the module's), in declaration order
	byBinding map[int][]int       // the declarations of each binding, in order
	typeDecl  map[string]int      // the first type declaration of each printed name (joinRecv)
	member    map[memberAsk]int   // the first callable or field of each type's member name, static or not
	extends   map[string]int      // the first extends clause of each class, by its printed name
	merged    map[mergedAsk][]int // the merged class and interface declarations of a name under a parent
	callables map[nid][]int       // the callables with a body by their body's and their own node
}

// memberAsk names a member of a type: the type's printed name, the member's and whether it is static.
type memberAsk struct {
	recv, name string
	static     bool
}

// indexDecls builds the module's declaration index.
func (m *mod) indexDecls() {
	x := &declIndex{children: map[int][]int{}, byBinding: map[int][]int{}, typeDecl: map[string]int{},
		member: map[memberAsk]int{}, extends: map[string]int{}, merged: map[mergedAsk][]int{}, callables: map[nid][]int{}}
	for i := range m.decls {
		m.declReads.Add(1)
		d := &m.decls[i]
		x.children[d.parent] = append(x.children[d.parent], i)
		x.byBinding[d.binding] = append(x.byBinding[d.binding], i)
		switch d.kind {
		case model.DeclTypeDecl:
			if _, ok := x.typeDecl[joinRecv(d.recv, d.name)]; !ok {
				x.typeDecl[joinRecv(d.recv, d.name)] = i
			}
			if d.flags&model.DeclMerged != 0 && (d.sub == uint8(model.TypeDeclClass) || d.sub == uint8(model.TypeDeclInterface)) {
				k := mergedKey(m.decls, i)
				x.merged[k] = append(x.merged[k], i)
			}
		case model.DeclCallable, model.DeclField:
			k := memberAsk{recv: d.recv, name: d.name, static: d.flags&model.DeclStatic != 0}
			if _, ok := x.member[k]; !ok {
				x.member[k] = i
			}
		case model.DeclBase:
			if d.sub == uint8(model.BaseExtends) && d.parent >= 0 {
				c := &m.decls[d.parent]
				if _, ok := x.extends[joinRecv(c.recv, c.name)]; !ok {
					x.extends[joinRecv(c.recv, c.name)] = i
				}
			}
		case model.DeclInvalid, model.DeclImport, model.DeclNamespace, model.DeclParam, model.DeclResult, model.DeclTypeParam,
			model.DeclVariable, model.DeclVariant: // asked about by binding and parent only
		}
		if d.kind == model.DeclCallable && d.body != noNode {
			x.callables[d.body] = append(x.callables[d.body], i)
			if d.node != d.body {
				x.callables[d.node] = append(x.callables[d.node], i)
			}
		}
	}
	m.dx = x
}

// mergedAsk is what the merged parts of a type declaration share: its name and its parent.
type mergedAsk struct {
	name   string
	parent int
}

// mergedKey is the merged parts' key of declaration i.
func mergedKey(decls []declIR, i int) mergedAsk {
	return mergedAsk{name: decls[i].name, parent: decls[i].parent}
}

// childrenOf are the children of the declarations parts, in declaration order.
func (m *mod) childrenOf(parts map[int]bool) []int {
	var out []int
	for p := range parts {
		out = append(out, m.dx.children[p]...)
	}
	m.declReads.Add(int64(len(out)))
	slices.Sort(out)
	return out
}
