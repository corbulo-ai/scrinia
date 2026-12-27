package python

import (
	"bytes"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Emitting library files. A library file is emitted once per run, when it is first reached; files reached together
// (the modules the repository's import statements name, each level of what those re-export, each level of what the
// closure of the needed declarations asks) are emitted as one batch at the run's width.

// failure is the first failure of the library reading: cancellation, the emitter's own failure on a library file,
// or a held directory that could not be read.
func (w *libWorld) failure() error {
	switch {
	case w.ctx.Err() != nil:
		return w.ctx.Err()
	case w.err != nil:
		return w.err
	}
	return w.reg.err
}

// fetch emits library modules names together and keeps what the emitter gave of each: its tree, or the reason it
// has none (a file the interpreter's parser rejects fails alone: its names stay library references). Any other
// failure of the emitter is its own and fails the reading (libWorld.err).
func (w *libWorld) fetch(names []string) {
	if w.err != nil || w.ctx.Err() != nil {
		return
	}
	var files []front.LibraryFile
	var mods []*libModule
	for _, n := range names {
		lm, _ := w.reg.locate(n)
		if _, asked := w.docs[n]; asked || lm == nil || lm.path == "" {
			continue
		}
		mods = append(mods, lm)
		files = append(files, lm.file())
	}
	if len(files) == 0 {
		return
	}
	outs, err := w.run.Emit(w.ctx, files)
	if err == nil && len(outs) != len(mods) {
		err = fmt.Errorf("%d emitter outputs for %d library files", len(outs), len(mods))
	}
	if err != nil {
		w.err = err
		return
	}
	for i, o := range outs {
		ld := &libDoc{lm: mods[i]}
		if o.Err != nil {
			var rej *front.Rejected
			if !errors.As(o.Err, &rej) {
				w.err = fmt.Errorf("library file %s: the emitter failed: %w", mods[i].path, o.Err)
				return
			}
			ld.reason = model.ReasonParseRecovery
			w.docs[mods[i].name] = ld
			continue
		}
		ld.errs = &sink{}
		d, err := decode(o.Bytes, ld.errs)
		if err == nil {
			ld.content, err = w.reg.read(mods[i])
		}
		if err != nil {
			w.err = fmt.Errorf("library file %s: %w", mods[i].path, err)
			return
		}
		ld.doc = d
		w.docs[mods[i].name] = ld
	}
}

// eachImport calls f with each name every import statement of the repository's modules binds, at module level or
// in a function or class, in module order: what the repository's code imports (prefetch, plannedLibraries).
func (u *unit) eachImport(f func(importSpec)) {
	for _, m := range u.order {
		eachStatement(m.doc.Module, func(n *Node) {
			if n.C != "Import" && n.C != "ImportFrom" {
				return
			}
			for _, ss := range u.importsOf(m, []*Node{n}) {
				for _, s := range ss {
					f(s)
				}
			}
		})
	}
}

// statementLists are the fields of a node that hold statements (a compound statement's blocks, an except handler's
// and a match case's body), in key order (Node.Children's). An expression holds no statement (a lambda's body is an
// expression), so the statements of a tree are reached through these fields alone.
var statementLists = []string{"body", "cases", "finalbody", "handlers", "orelse"}

// eachStatement visits n and every statement below it (and the except handlers and match cases between), in walk's
// order, without reading the expressions: what an import search needs of a tree.
func eachStatement(n *Node, f func(*Node)) {
	f(n)
	for _, k := range statementLists {
		raw, ok := n.raw(k)
		if !ok || !bytes.HasPrefix(raw, []byte("[")) {
			continue // a lambda's or an if expression's body is one expression
		}
		for _, c := range n.List(k) {
			if c != nil {
				eachStatement(c, f)
			}
		}
	}
}

// prefetch emits, together, the library modules the repository's import statements reach, so the unit's resolution
// finds them read: the modules the statements name, then, level by level, the modules those take the imported
// names from (kit/__init__.py's from .core import make, for the repository's from kit import make), each level one
// batch at the run's width. Only names the repository imports are followed: a module reached any other way (a base
// class's, an attribute chain's) is emitted when it is asked for, and one nothing reaches never.
func (u *unit) prefetch() {
	type name struct{ mod, name string }
	asked := map[string]bool{}
	followed := map[name]bool{}
	var batch []string
	var frontier []name
	ask := func(mod string) {
		if !asked[mod] {
			asked[mod] = true
			if u.libraryName(mod) {
				batch = append(batch, mod)
			}
		}
	}
	follow := func(mod, n string) {
		if k := (name{mod, n}); !followed[k] {
			followed[k] = true
			frontier = append(frontier, k)
		}
	}
	u.eachImport(func(s importSpec) {
		ask(s.base)
		if !s.module {
			follow(s.base, s.name)
		}
	})
	specs := map[string]map[string][]importSpec{} // each library module's import bindings, read once
	for len(batch) > 0 || len(frontier) > 0 {
		sort.Strings(batch)
		u.lib.fetch(batch)
		batch = nil
		level := frontier
		frontier = nil
		for _, k := range level {
			d := u.lib.docs[k.mod]
			if d == nil || d.doc == nil {
				continue
			}
			if specs[k.mod] == nil {
				lm := &module{path: d.lm.path, name: k.mod, doc: d.doc}
				specs[k.mod] = u.importsOf(lm, d.doc.Module.List("body"))
			}
			ss, imported := specs[k.mod][k.name]
			if _, bound := d.doc.Scope[k.name]; !imported && bound {
				continue // the module's own def, class or variable: nothing further is reached
			}
			if !imported {
				ss = specs[k.mod]["*"]   // a name no statement of the module binds: its star imports',
				ask(join(k.mod, k.name)) // or the package's submodule of the name
			}
			for _, s := range ss {
				ask(s.base)
				if !s.module && s.name != "*" {
					follow(s.base, s.name)
				} else if s.name == "*" {
					follow(s.base, k.name)
				}
			}
		}
	}
}
