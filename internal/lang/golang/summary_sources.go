package golang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strings"
)

// heldSource is one Go file of a held package: its run path and bytes.
type heldSource struct {
	run  string
	data []byte
}

// sources are the files of directory rel of a held tree (run path runDir) the configuration selects, of the majority
// package.
func (sm *summarizer) sources(held heldTree, rel, runDir string, cfg Config) ([]heldSource, error) {
	names, err := held.goFiles(rel)
	if err != nil {
		return nil, err
	}
	type cand struct {
		heldSource
		pkg string
	}
	var cs []cand
	counts := map[string]int{}
	for _, n := range names {
		data, err := held.read(path.Join(rel, n))
		if err != nil {
			return nil, err
		}
		rp := runDir + "/" + n
		h := readHeader(rp, data, sm.p.lang.env())
		if !h.Facts.matches(cfg, sm.p.lang.env().goVersion) {
			continue
		}
		cs = append(cs, cand{heldSource{rp, data}, h.Package})
		counts[h.Package]++
	}
	pkg := majority(counts)
	var out []heldSource
	for _, c := range cs {
		if c.pkg == pkg {
			out = append(out, c.heldSource)
		}
	}
	return out, nil
}

// pruneBodyImports removes from body-stripped files the imports of held packages their remaining syntax does not
// qualify by name (the lazy-import rule of the run's library units: library_imports.go).
func (sm *summarizer) pruneBodyImports(m *heldModule, files []*ast.File) {
	for _, f := range files {
		used := map[string]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok {
				if x, ok := s.X.(*ast.Ident); ok {
					used[x.Name] = true
				}
			}
			return true
		})
		var kept []*ast.ImportSpec
		drop := map[*ast.ImportSpec]bool{}
		for _, im := range f.Imports {
			ip := strings.Trim(im.Path.Value, `"`)
			if ip == "C" || ip == "unsafe" || sm.p.lang.std.IsStd(ip) || im.Name != nil && (im.Name.Name == "_" || im.Name.Name == ".") {
				kept = append(kept, im)
				continue
			}
			name := ""
			if im.Name != nil {
				name = im.Name.Name
			} else {
				name = sm.heldName(m, ip)
			}
			if name == "" || used[name] {
				kept = append(kept, im)
				continue
			}
			drop[im] = true
		}
		if len(drop) == 0 {
			continue
		}
		f.Imports = kept
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.IMPORT {
				continue
			}
			var specs []ast.Spec
			for _, s := range gd.Specs {
				if is, ok := s.(*ast.ImportSpec); !ok || !drop[is] {
					specs = append(specs, s)
				}
			}
			gd.Specs = specs
		}
	}
}

// heldName is the package clause name most non-test Go files of held package ip declare; "" when it is not held or
// declares none.
func (sm *summarizer) heldName(from *heldModule, ip string) string {
	hm, _, _, err := sm.resolveHeld(from, ip)
	if err != nil || hm == nil {
		return ""
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(ip, hm.path), "/")
	dir := hm.held.name() + "/" + rel
	sm.mu.Lock()
	n, ok := sm.names[dir]
	sm.mu.Unlock()
	if ok {
		return n
	}
	// a directory that cannot be read, or a file whose package clause does not parse, names no package: the import is
	// kept (a package loaded that pruning would have left out costs time, never an answer)
	counts := map[string]int{}
	names, err := hm.held.goFiles(rel)
	for _, name := range names {
		if err != nil {
			break
		}
		var data []byte
		if data, err = hm.held.read(path.Join(rel, name)); err != nil {
			break
		}
		var f *ast.File
		f, err = parser.ParseFile(token.NewFileSet(), name, data, parser.PackageClauseOnly)
		if err == nil && f.Name.Name != "main" {
			counts[f.Name.Name]++
		}
	}
	if err == nil {
		n = majority(counts)
	}
	sm.mu.Lock()
	sm.names[dir] = n
	sm.mu.Unlock()
	return n
}
