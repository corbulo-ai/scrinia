package golang

import (
	"path"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// An application module (TASKS E-O1) is a module whose root directory is a command: a source file there declares
// package main. Nothing outside the repository imports it, so its packages' exported declarations are called only by
// code the index holds (a closed world, as CodeQL takes every program): no DeclOutside, its surfaces Internal. A
// module with a command only below its root (a library's cmd/tool) stays open: the library is importable.
func (p *plan) findApplications() {
	p.apps = map[*module]bool{}
	for i, f := range p.files {
		if !p.isGo(i) || f.Class != model.CodeClassSource || isTestFile(path.Base(f.Path)) || p.headers[i].Package != "main" {
			continue
		}
		dir := path.Dir(f.Path)
		if m := p.mods.moduleOf(dir); m != nil && m.Dir == dir {
			p.apps[m] = true
		}
	}
}

// internal reports whether no code outside the repository can import the unit's package: moduleInternal, or a
// package of an application module.
func (t *unitTrans) internal() bool {
	return moduleInternal(t.pkg) || t.p.apps[t.u.module]
}
