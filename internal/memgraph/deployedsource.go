package memgraph

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Which contract of the checkout a recorded one is. A record names the contract and its script's file; two things tie the
// name to a source: a file the script takes in through its imports declares it, or a function of such a file takes its
// compiled code by a text that names file and contract (model.ItemNamedCode). A name alone is no proof.

// deployedSources finds the declarations of the contracts records state. What several contracts need is read once.
type deployedSources struct {
	gr      *Graph
	scripts map[string][]string        // the files named as a script is, by name
	types   map[string][]uint32        // the type declarations, by their own name
	takesIn map[string]map[string]bool // by script file: the files its run compiles
	named   map[string][]namedCode     // by file: the compiled code its functions take by a text; nil until asked
	missing map[string][]missingImport // by file: its imports that resolved to nothing
	found   map[sourceKey]*deployedSource
}

// sourceKey is what the source of a contract is found by.
type sourceKey struct{ script, dir, contract string }

// deployedSource is what one contract name of one script may be: its declaration when nodes is one, candidates when more, and
// why there is none otherwise.
type deployedSource struct {
	nodes []query.Node
	decl  *deployedDecl // the constructor of the one
	why   string
}

// namedCode is one call that takes the code of a compiled contract: the text naming it, "" for one that is no constant.
type namedCode struct{ text string }

// missingImport is an import that resolved to nothing: the path as written, the names it imports ("" for the whole file),
// and the one path of the checkout it names, "" for none (model.Unresolveds.Sought).
type missingImport struct {
	spec, sought string
	names        []string
}

func (gr *Graph) deployedSources(rows []heldDeployment) *deployedSources {
	return &deployedSources{gr: gr, scripts: gr.scriptsByName(rows), types: gr.typesByName(), takesIn: map[string]map[string]bool{},
		missing: map[string][]missingImport{}, found: map[sourceKey]*deployedSource{}}
}

// of is the source of contract h, whose script's files are in h.Scripts.
func (s *deployedSources) of(ctx context.Context, h *heldDeployment) (*deployedSource, error) {
	k := sourceKey{h.Script, h.dir, h.Contract}
	if src := s.found[k]; src != nil {
		return src, nil
	}
	scope := s.scope(h)
	named, openAt := s.namedFor(h, scope)
	var nodes []uint32
	for _, n := range s.types[h.Contract] {
		file := s.gr.declPlaces[n].file
		if s.gr.typeKinds[n] != model.TypeDeclClass {
			continue
		}
		_, imported := slices.BinarySearch(scope, file)
		if imported || s.compiledFrom(h, named, file) {
			nodes = append(nodes, n)
		}
	}
	slices.SortFunc(nodes, func(a, b uint32) int {
		pa, pb := s.gr.declPlaces[a], s.gr.declPlaces[b]
		return cmp.Or(strings.Compare(pa.file, pb.file), cmp.Compare(pa.line, pb.line))
	})
	src := &deployedSource{}
	for _, n := range nodes {
		nd, err := s.gr.place(ctx, n)
		if err != nil {
			return nil, err
		}
		src.nodes = append(src.nodes, nd)
	}
	switch len(nodes) {
	case 0:
		var err error
		if src.why, err = s.notFound(ctx, h, scope, named, openAt); err != nil {
			return nil, err
		}
	case 1:
		params, read, err := s.gr.constructorParams(ctx, nodes[0])
		if err != nil {
			return nil, err
		}
		src.decl = &deployedDecl{params: params, read: read}
	}
	s.found[k] = src
	return src, nil
}

// scope are the files the scripts of h take in, sorted.
func (s *deployedSources) scope(h *heldDeployment) []string {
	var out []string
	for _, p := range h.Scripts {
		if s.takesIn[p] == nil {
			s.takesIn[p] = s.gr.filesTakenIn(p)
		}
		for f := range s.takesIn[p] {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// compiledName is a text naming a compiled contract, and the file with the call that takes it.
type compiledName struct {
	catalog.CompiledName
	at, text string
}

// namedFor are the texts in the files of scope that name compiled code of h's contract, and the first file of the repository's
// own with a call whose text is no constant, "" for none.
func (s *deployedSources) namedFor(h *heldDeployment, scope []string) (out []compiledName, openAt string) {
	if s.named == nil {
		s.named = s.gr.namedCode()
	}
	for _, p := range scope {
		for _, nc := range s.named[p] {
			if nc.text == "" {
				if openAt == "" && !s.gr.vendoredFile(p) { // a test library's own helper passes on what it is given
					openAt = p
				}
				continue
			}
			read, ok := catalog.ReadCompiledName(nc.text)
			if !ok {
				continue
			}
			c := compiledName{CompiledName: read, at: p, text: nc.text}
			profile := c.MayBeProfile && !slices.ContainsFunc(s.types[c.Contract], func(n uint32) bool { return c.Fits(s.gr.declPlaces[n].file) })
			if c.Contract == "" || c.Contract == h.Contract || profile {
				out = append(out, c)
			}
		}
	}
	return out, openAt
}

// compiledFrom reports whether one of the texts names the source file at path p, of the project of h or of a dependency: a
// project compiles no other project's files. A text that is the path of a compiled file the checkout holds names that file's
// code, whatever the source says now.
func (s *deployedSources) compiledFrom(h *heldDeployment, named []compiledName, p string) bool {
	if h.dir != "." && !strings.HasPrefix(p, h.dir+"/") && !s.gr.vendoredFile(p) {
		return false
	}
	return slices.ContainsFunc(named, func(c compiledName) bool { return c.Fits(p) && !s.stored(h, c) })
}

// stored reports whether the text is the path of a file in the checkout.
func (s *deployedSources) stored(h *heldDeployment, c compiledName) bool {
	return c.Compiled && len(s.gr.fileRows(path.Join(h.dir, c.text))) > 0
}

// notFound says why no declaration of h's contract is found, the most certain reason first.
func (s *deployedSources) notFound(ctx context.Context, h *heldDeployment, scope []string, named []compiledName, openAt string) (string, error) {
	for _, p := range scope {
		missing, err := s.missingOf(ctx, p)
		if err != nil {
			return "", err
		}
		for _, m := range missing {
			switch {
			case slices.Contains(m.names, h.Contract):
				return fmt.Sprintf("%s imports it from %s, which is not in this checkout: %s", p, m.spec, s.gr.libraryOf(m.sought)), nil
			case slices.Contains(m.names, "") && path.Base(m.spec) == h.Contract+".sol":
				return fmt.Sprintf("%s imports %s, which may declare it and is not in this checkout: %s", p, m.spec, s.gr.libraryOf(m.sought)), nil
			}
		}
	}
	for _, c := range named {
		if s.stored(h, c) {
			return fmt.Sprintf("%s makes it from the compiled file %s of this checkout: its code is that file's, and nothing says which source it was compiled from", c.at, c.text), nil
		}
	}
	for _, c := range named {
		if c.Contract == h.Contract {
			return fmt.Sprintf("%s makes it from the compiled contract it names %q, and no contract of this checkout is declared so (a dependency that is not here may declare it)", c.at, c.text), nil
		}
	}
	why := "no file the script takes in declares a contract of the name (a dependency that is not in the checkout may, or the script makes it from a compiled file it names by text)"
	if openAt != "" {
		why += "; " + openAt + " takes compiled code by a text that is no constant there"
	}
	return why, nil
}

// missingOf are the imports of the file at path p that resolved to nothing.
func (s *deployedSources) missingOf(ctx context.Context, p string) ([]missingImport, error) {
	if held, ok := s.missing[p]; ok {
		return held, nil
	}
	ft := &s.gr.g.Manifest.Files
	var out []missingImport
	for _, r := range s.gr.fileRows(p) {
		if ft.Unit[r] == model.NoIndex {
			continue
		}
		f, err := s.gr.g.Fragment(ctx, store.FileRow{Path: p, Unit: ft.Unit[r], Part: ft.Part[r], Key: ft.File[r]})
		if err != nil {
			return nil, fmt.Errorf("memgraph: the imports of %s: %w", p, err)
		}
		u, d := &f.Unresolveds, &f.Decls
		for i, k := range u.Kind {
			if k != model.UnresolvedImport {
				continue
			}
			m := missingImport{spec: f.Strings.At(u.Name[i])}
			if i < len(u.Sought) && u.Sought[i] != model.NoStr { // a fragment stored before the column has none
				m.sought = f.Strings.At(u.Sought[i])
			}
			for x, dk := range d.Kind {
				if dk != model.DeclImport || d.Site[x] != u.Site[i] || d.Target[x] == model.NoSym {
					continue
				}
				name := ""
				if t := d.Target[x]; f.Syms.Kind[t] != model.SymPackage && f.Syms.Name[t] != model.NoStr {
					name = f.Strings.At(f.Syms.Name[t])
				}
				m.names = append(m.names, name)
			}
			out = append(out, m)
		}
	}
	s.missing[p] = out
	return out, nil
}

// libraryOf says which library the path sought from the checkout's root is of and at which commit, as far as the modules'
// requirements state one kept in a directory above it (model.Requirements, Form Path).
func (gr *Graph) libraryOf(sought string) string {
	if sought == "" {
		return "no rule of the project says where it is kept"
	}
	m := &gr.g.Manifest
	q := &m.Requirements
	best, dir := -1, ""
	for i, form := range q.Form {
		if form != model.FormPath || q.Requested[i] == model.NoStr || m.Modules.Manifest[q.From[i]] == model.NoStr {
			continue
		}
		at := path.Join(path.Dir(m.Strings.At(m.Modules.Manifest[q.From[i]])), m.Strings.At(q.Requested[i]))
		if len(at) > len(dir) && strings.HasPrefix(sought, at+"/") {
			best, dir = i, at
		}
	}
	if best < 0 {
		return "there is no file " + sought
	}
	name := m.Strings.At(m.Modules.Name[q.To[best]])
	if q.Revision[best] == model.NoStr {
		return fmt.Sprintf("a file of the library %s (%s), whose commit no file read states", name, dir)
	}
	return fmt.Sprintf("a file of the library %s (%s) at its commit %s", name, dir, m.Strings.At(q.Revision[best]))
}

// namedCode are the calls of the generation that take a compiled contract's code by a text (model.ItemNamedCode), by file.
func (gr *Graph) namedCode() map[string][]namedCode {
	ft := &gr.g.Manifest.Files
	out := map[string][]namedCode{}
	for _, f := range gr.fns {
		if f == nil || f.x == nil || f.x.Head.Status != model.DeriveComplete {
			continue
		}
		w := &f.x.Wiring
		for i, k := range w.Kind {
			if k != model.ItemNamedCode {
				continue
			}
			nc := namedCode{}
			if w.Path[i] != model.NoStr {
				nc.text = f.x.Strings.At(w.Path[i])
			}
			p := ft.Strings.At(ft.Path[f.fileNode-gr.fileBase])
			out[p] = append(out[p], nc)
		}
	}
	return out
}

// vendoredFile reports whether the file at path p is a dependency's.
func (gr *Graph) vendoredFile(p string) bool {
	return slices.ContainsFunc(gr.fileRows(p), func(r uint32) bool { return gr.g.Manifest.Files.Class[r] == model.CodeClassVendored })
}

// abbreviatedCommit is the fewest digits git shortens a commit to (git-config, core.abbrev).
const abbreviatedCommit = 4

// sourceOf compares the commit a record states, which a tool may have shortened, with the one the checkout is of.
func sourceOf(recorded, checkout string) string {
	hash := func(c string) bool { return len(c) >= abbreviatedCommit && strings.Trim(c, "0123456789abcdef") == "" }
	recorded, checkout = strings.ToLower(recorded), strings.ToLower(checkout)
	switch {
	case !hash(recorded) || !hash(checkout):
		return query.SourceOfUnknownCommit
	case strings.HasPrefix(checkout, recorded) || strings.HasPrefix(recorded, checkout):
		return query.SourceOfRecordedCommit
	}
	return query.SourceOfOtherCommit
}
