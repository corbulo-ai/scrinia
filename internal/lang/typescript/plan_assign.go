package typescript

import (
	"context"
	"path"
)

// assign places every source file in its configurations and chooses its home:
//   - a project's program is its include selection and every file the type view of its members' dependencies
//     reaches (TypeScript compiles them too), stopping at a referenced project's own files;
//   - a file's home is the program of the nearest tsconfig.json or jsconfig.json above it that holds it (or of a
//     project that config references), as the editor finds it; else the first project that includes it; else that
//     nearest config by convention, or the default configuration when no config is above it, which the file then
//     joins with the files its dependencies reach.
//
// The home publishes the file; every member's dependencies are resolved under each configuration it is in.
func (p *plan) assign(ctx context.Context) error {
	n := len(p.configs)
	roots := make([][]int, n)
	for ci, c := range p.configs {
		roots[ci] = p.included(c)
		for _, f := range roots[ci] {
			p.members[ci][f] = howInclude
		}
	}
	refOwned := make([]map[int]bool, n)
	for ci := range p.configs {
		refOwned[ci] = p.referencedRoots(ci, roots)
	}
	p.refOwned = refOwned
	for ci := range p.configs {
		if err := p.close(ctx, ci, roots[ci], refOwned[ci]); err != nil {
			return err
		}
		types, err := p.includeTypes(ctx, ci, refOwned[ci])
		if err != nil {
			return err
		}
		if err := p.close(ctx, ci, types, refOwned[ci]); err != nil {
			return err
		}
	}
	late := make([][]int, n)
	for f := range p.files[:p.census] { // a library file's home is the first configuration reaching it (loadLibrary)
		if p.headers[f] == nil {
			continue
		}
		ci, h, joins := p.home(f)
		p.owner[f] = ci
		if joins {
			p.members[ci][f] = h
			late[ci] = append(late[ci], f)
		}
	}
	for ci := range p.configs {
		if err := p.close(ctx, ci, late[ci], refOwned[ci]); err != nil {
			return err
		}
	}
	return nil
}

// home finds a file's home configuration; joins reports a membership the file does not have yet.
func (p *plan) home(f int) (ci int, h how, joins bool) {
	nearest := -1
	for d := dirOf(p.files[f].Path); ; d = dirOf(d) {
		for _, name := range []string{"tsconfig.json", "jsconfig.json"} {
			cj, ok := p.configByPath(path.Join(d, name))
			if !ok {
				continue
			}
			if holder, found := p.holder(cj, f); found {
				return holder, p.members[holder][f], false
			}
			if nearest < 0 {
				nearest = cj
			}
		}
		if d == "." {
			break
		}
	}
	for cj := range p.configs {
		if p.members[cj][f] == howInclude {
			return cj, howInclude, false
		}
	}
	if nearest >= 0 {
		return nearest, howNearest, true
	}
	return len(p.configs) - 1, howRoot, true
}

// holder is the configuration among cj and the projects it references (transitively) whose program holds f.
func (p *plan) holder(cj, f int) (int, bool) {
	seen := map[int]bool{}
	queue := []int{cj}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if seen[c] {
			continue
		}
		seen[c] = true
		if _, ok := p.members[c][f]; ok {
			return c, true
		}
		for _, ref := range p.configs[c].references {
			if r, ok := p.configByPath(ref); ok {
				queue = append(queue, r)
			}
		}
	}
	return 0, false
}

func (p *plan) configByPath(cp string) (int, bool) {
	for ci, c := range p.configs {
		if !c.synthetic && c.path == cp {
			return ci, true
		}
	}
	return 0, false
}

// referencedRoots are the include selections of the projects a project references, transitively: its imports
// of them stay in their own configurations.
func (p *plan) referencedRoots(ci int, roots [][]int) map[int]bool {
	out := map[int]bool{}
	seen := map[int]bool{ci: true}
	queue := append([]string(nil), p.configs[ci].references...)
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		cj, ok := p.configByPath(ref)
		if !ok || seen[cj] {
			continue
		}
		seen[cj] = true
		for _, f := range roots[cj] {
			out[f] = true
		}
		queue = append(queue, p.configs[cj].references...)
	}
	return out
}

// close resolves the members from start and adds every file the type view of their dependencies reaches,
// breadth first.
func (p *plan) close(ctx context.Context, ci int, start []int, refOwned map[int]bool) error {
	queue := append([]int(nil), start...)
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		f := queue[0]
		queue = queue[1:]
		if _, done := p.res[ci][f]; done {
			continue
		}
		outs := p.resolveFile(ci, f)
		p.res[ci][f] = outs
		if p.isLibrary(f) {
			if err := p.probeStars(ctx, ci, f); err != nil {
				return err
			}
		}
		for k, o := range outs {
			if len(o.alts) == 0 || o.alts[0].view != viewTypes {
				continue
			}
			needs := func(t int) error { return p.demand(f, k, t) }
			t, ok := p.byPath[o.alts[0].path]
			switch {
			case !ok:
				var err error
				if t, ok, err = p.loadLibrary(ctx, ci, o.alts[0].path, needs); err != nil {
					return err
				}
			case p.isLibrary(t) && p.headers[f] != nil:
				if err := needs(t); err != nil {
					return err
				}
			}
			if !ok || refOwned[t] || p.headers[t] == nil {
				continue
			}
			if _, member := p.members[ci][t]; !member {
				p.members[ci][t] = howImport
				if _, held := p.members[p.owner[t]][t]; p.isLibrary(t) && !held {
					p.owner[t] = ci // a library file read before (plan.probeStars) is published by the first configuration holding it
				}
			}
			queue = append(queue, t)
		}
	}
	return nil
}

// resolveFile resolves every fact of a file under configuration ci.
func (p *plan) resolveFile(ci, f int) []outcome {
	h := p.headers[f]
	outs := make([]outcome, len(h.Facts))
	for k, fc := range h.Facts {
		outs[k] = p.resolvers[ci].resolve(p.files[f].Path, fc)
	}
	return outs
}

// includeTypes adds to configuration ci's program the declaration files of the type packages TypeScript includes in
// it with no import (typeRoots) — the globals they declare are in scope for every member (@types/jest's describe, it
// and expect, @types/mocha's, vitest/globals') — each resolved as a /// <reference types> of the configuration's
// directory resolves, and returns those that joined. A type package that resolves to nothing adds nothing: a global
// only it declares stays unresolved (MissingDependency), as before.
func (p *plan) includeTypes(ctx context.Context, ci int, refOwned map[int]bool) ([]int, error) {
	importer := path.Join(p.configs[ci].dir, "tsconfig.json") // the configuration's directory is where TypeScript looks
	var out []int
	for _, name := range p.typeRoots(ci) {
		o := p.resolvers[ci].resolve(importer, fact{Form: formReferenceTypes, Spec: name})
		if len(o.alts) == 0 || o.alts[0].view != viewTypes {
			continue
		}
		global := func(int) error { p.needs.settle(); return nil } // a reference binds nothing: what it declares is global
		t, ok := p.byPath[o.alts[0].path]
		if !ok {
			var err error
			if t, ok, err = p.loadLibrary(ctx, ci, o.alts[0].path, global); err != nil {
				return nil, err
			}
		}
		if !ok || refOwned[t] || p.headers[t] == nil {
			continue
		}
		if _, member := p.members[ci][t]; !member {
			p.members[ci][t] = howImport
			if _, held := p.members[p.owner[t]][t]; p.isLibrary(t) && !held {
				p.owner[t] = ci
			}
		}
		out = append(out, t)
	}
	return out, nil
}
