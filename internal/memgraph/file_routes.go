package memgraph

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/fronts"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Routes by where a file is. What it exports is the function that serves it, or what calls make of one: export default
// wrap({ GET: authed({ action: "x", fn }) }): each function that a wrapper returns is in front of what the wrapper was given, the
// outermost first. Before all of them may run the function of one file of the project (fronts.FilesBefore), for the paths it states.

// servedFile is a file whose place makes its exports routes: what it spells, and what it exports.
type servedFile struct {
	path    string
	routes  []catalog.FileRoute
	exports []export
	before  *servedFile // the file whose function may run before it (fronts.FilesBefore); nil: none
	row     uint32      // its file, by the manifest's row: its node once the files are numbered (holdServedFiles)
	node    uint32
}

// export is what a module exports as as: a function or a variable of its own, or of the module that it has it from.
type export struct {
	as       string
	file     string        // the file that declares it
	variable string        // the variable's key; "": a function
	key      model.KeyHash // the function's declaration; zero: known by its name alone (named)
	named    string        // what an import names, by its key: a function or a variable of another file
	line     uint32        // where the module exports it
	nodes    []uint32      // the routes that hang on the export, not on its handler (routeNodes)
	fn       uint32        // the function, once the functions are held; NoIndex: none
}

// other reports whether the export is of another file than that which exports it.
func (x *export) other(s *servedFile) bool { return x.file != s.path }

// exportReader reads what modules export, following what they have from others.
type exportReader struct {
	gr   *Graph
	rows map[string]int // the repository's files by path
	read map[string][]export
}

// noteServed notes the files that are served by where they are, with what they export, and makes the nodes of the routes that need one.
func (gr *Graph) noteServed(ctx context.Context) error {
	m := &gr.g.Manifest
	projects := &catalog.Projects{}
	projects.Add(&m.Modules, &m.Requirements, &m.Strings)
	gr.wiring.served, gr.wiring.before = nil, map[string]*servedFile{}
	rd := &exportReader{gr: gr, rows: map[string]int{}, read: map[string][]export{}}
	var files []*servedFile
	for r := range m.Files.Path {
		if u := m.Files.Unit[r]; u == model.NoIndex || int(u) < len(m.Units.Origin) && m.Units.Origin[u] == model.CodeOriginLibrary {
			continue
		}
		p := m.Files.Strings.At(m.Files.Path[r])
		rd.rows[p] = r
		if m.Files.Class[r] != model.CodeClassSource {
			continue // a test's, an example's: no route of the program
		}
		dir, name := path.Split(p)
		first := slices.Contains(fronts.FilesBefore.Names, strings.TrimSuffix(name, path.Ext(name)))
		s := &servedFile{path: p, row: uint32(r), routes: projects.Routes(fronts.FileServed, p)}
		if first {
			gr.wiring.before[dir] = s
		}
		if first || len(s.routes) > 0 {
			files = append(files, s)
		}
	}
	for _, s := range files {
		var err error
		if s.exports, err = rd.exports(ctx, s.path); err != nil {
			return fmt.Errorf("memgraph: what %s exports: %w", s.path, err)
		}
		if len(s.routes) == 0 {
			continue
		}
		s.exports = slices.Clone(s.exports) // the nodes are this file's: another may export the same
		for i := range s.exports {
			s.routeNodes(gr, i)
		}
		gr.wiring.served = append(gr.wiring.served, s)
	}
	return nil
}

// routeNodes makes the nodes that the routes of export i hang on where its handler is not enough: one function may be exported under two names
// or by two files, and each is a route of its own. An export without a method of its own may be served by an object of handlers, one for each.
func (s *servedFile) routeNodes(gr *Graph, i int) {
	x := &s.exports[i]
	n := 0
	for _, r := range s.routes {
		if method, ok := r.Rule.Export(x.as); ok && method == model.MethodAny {
			n = len(model.RequestMethodValues())
		} else if ok {
			n = max(n, 1)
		}
	}
	for k := range n {
		key := model.StableKey{Package: "\x00served", Receiver: s.path, Name: x.as, Ordinal: uint32(k)}.Hash()
		x.nodes = append(x.nodes, gr.intern(DeclKey{Unit: model.NoIndex, Path: s.path, Key: key, Plane: KindDecl}))
	}
}

// exports are what the module at path exports; nil for a file that is not the repository's, or is not read.
func (rd *exportReader) exports(ctx context.Context, file string) ([]export, error) {
	if out, ok := rd.read[file]; ok {
		return out, nil
	}
	rd.read[file] = nil // modules that export each other add nothing
	r, ok := rd.rows[file]
	if !ok {
		return nil, nil
	}
	ft := &rd.gr.g.Manifest.Files
	row := store.FileRow{Path: file, Unit: ft.Unit[r], Part: ft.Part[r], Key: ft.File[r]}
	if _, held, err := rd.gr.g.FragmentBytes(ctx, row); err != nil || !held {
		return nil, err
	}
	f, err := rd.gr.g.Fragment(ctx, row)
	if err != nil {
		return nil, err
	}
	var out []export
	d, at := &f.Decls, &f.Attributes
	from := func(as string, t model.DeclIx, line uint32) error {
		s, name := d.Target[t], ""
		if s != model.NoSym && f.Syms.Kind[s] != model.SymPackage {
			name, _ = fragSymKey(f, s)
		}
		if name == "" { // a whole module, or one that is not found: that it is exported is known, and what it is not
			out = append(out, export{as: as, line: line, fn: model.NoIndex})
			return nil
		}
		pkg := f.Strings.At(f.Syms.Pkg[s])
		x := export{as: as, file: pkg, named: name, line: line, fn: model.NoIndex}
		through, err := rd.exports(ctx, pkg) // the module named may have it from another one
		if err != nil {
			return err
		}
		for _, y := range through {
			if y.as == f.Strings.At(f.Syms.Name[s]) && y.file != pkg {
				x = y
				x.as, x.line = as, line
			}
		}
		out = append(out, x)
		return nil
	}
	for a, k := range at.Kind {
		t := at.Target[a]
		if k != model.AttributeExport || at.Key[a] == model.NoStr || int(t) >= len(d.Name) {
			continue
		}
		as, line := f.Strings.At(at.Key[a]), lineOf(f.LineStarts, at.Site[a].Start)
		switch kind := d.Kind[t]; {
		case kind == model.DeclImport:
			if err := from(as, t, line); err != nil {
				return nil, err
			}
		case kind == model.DeclCallable:
			out = append(out, export{as: as, file: file, key: d.Key[t], line: line, fn: model.NoIndex})
		case d.Name[t] != model.NoStr:
			out = append(out, export{as: as, file: file, variable: file + "." + f.Strings.At(d.Name[t]), line: line, fn: model.NoIndex})
		}
	}
	for x, k := range d.Kind {
		if k != model.DeclImport || d.Target[x] == model.NoSym {
			continue
		}
		line := lineOf(f.LineStarts, d.Site[x].Start)
		switch kind := model.ImportKind(d.Sub[x]); {
		case kind == model.ImportReExport && d.Name[x] != model.NoStr:
			if err := from(f.Strings.At(d.Name[x]), model.DeclIx(x), line); err != nil {
				return nil, err
			}
		case kind == model.ImportReExportAll && f.Syms.Pkg[d.Target[x]] != model.NoStr:
			all, err := rd.exports(ctx, f.Strings.At(f.Syms.Pkg[d.Target[x]]))
			if err != nil {
				return nil, err
			}
			for _, y := range all {
				// a name that the file exports itself is its own; the default is not among those passed on
				if y.as != "default" && !slices.ContainsFunc(out, func(o export) bool { return o.as == y.as }) {
					y.line = line
					out = append(out, y)
				}
			}
		}
	}
	rd.read[file] = out
	return out, nil
}

// holdServedFiles finds the functions that the served files export, and which file's function may run before each.
func (gr *Graph) holdServedFiles() {
	all := slices.Clone(gr.wiring.served)
	for _, s := range gr.wiring.before {
		all = append(all, s)
	}
	named := map[string]uint32{}
	for _, s := range all {
		for _, x := range s.exports {
			if x.named != "" {
				named[x.named] = model.NoIndex
			}
		}
	}
	for h, f := range gr.fns {
		if f == nil {
			continue
		}
		if at, ok := named[gr.keys[uint32(h)]]; ok && at == model.NoIndex {
			named[gr.keys[uint32(h)]] = uint32(h)
		}
	}
	for _, s := range all {
		s.node = gr.fileBase + s.row
		for i := range s.exports {
			x := &s.exports[i]
			for _, h := range gr.byKey[x.key] {
				if g := gr.fns[h]; x.named == "" && x.variable == "" && g != nil && gr.rowPath(g.fileNode-gr.fileBase) == x.file {
					x.fn = h
				}
			}
			if x.named != "" {
				if x.fn = named[x.named]; x.fn == model.NoIndex {
					x.variable = x.named
				}
			}
			for _, n := range x.nodes {
				gr.declPlaces[n] = declPlace{kind: model.DeclImport, file: s.path, line: x.line}
			}
		}
	}
	for _, s := range gr.wiring.served {
		for _, r := range s.routes {
			for _, root := range r.Rule.Roots {
				if dir, _, ok := strings.Cut("/"+s.path, "/"+root+"/"); ok && s.before == nil { // src/middleware.ts of src/pages/api
					dir = strings.TrimPrefix(strings.TrimSuffix(dir+"/"+root, path.Base(root)), "/")
					s.before = gr.wiring.before[strings.TrimSuffix(dir, "pages/")]
				}
			}
		}
	}
}

// passedOn visits the functions that a served file exports and another file declares: the framework calls them, and no row says so.
func (gr *Graph) passedOn(visit func(uint32)) {
	for _, s := range gr.wiring.served {
		for i := range s.exports {
			if x := &s.exports[i]; x.fn != model.NoIndex && x.other(s) && len(x.nodes) > 0 {
				visit(x.fn)
			}
		}
	}
}

// fileServed are the routes that the exports of the served files serve.
func (p *procedures) fileServed() []*ownRoute {
	var out []*ownRoute
	firsts := map[*servedFile]*pathFront{}
	p.gr.wiring.unlisted = map[uint32]bool{}
	taken := map[uint32]bool{} // the nodes that a route hangs on
	for _, s := range p.gr.wiring.served {
		n := len(out)
		for i := range s.exports {
			x := &s.exports[i]
			if x.fn == model.NoIndex && slices.ContainsFunc(s.exports, func(y export) bool { return y.as == x.as && y.fn != model.NoIndex }) {
				continue // export const GET = async () => …: a function, and the variable that holds it
			}
			for _, r := range s.routes {
				method, ok := r.Rule.Export(x.as)
				if !ok {
					continue
				}
				one := &ownRoute{methods: []model.RequestMethod{method}, path: r.Path, handler: model.NoIndex, library: fronts.FilesOf}
				if s.before != nil {
					if firsts[s.before] == nil {
						firsts[s.before] = p.pathFront(s.before)
					}
					firsts[s.before].onto(one)
				}
				from := len(out)
				if x.fn != model.NoIndex {
					one.call, one.handler = x.fn, x.fn
					out = append(out, one)
				} else if ws := p.c.pass.writes[x.variable]; len(ws) == 1 {
					v := ownPlace{f: ws[0].f, x: model.OpIx(ws[0].f.b.Ops.B[ws[0].op])}
					one.call = v.f.value(uint32(v.x))
					p.served(v, one, 0, &out)
				} else if x.other(s) && len(ws) == 0 && len(x.nodes) > 0 {
					// a route all the same: its path and its method are the file's, and only what serves it is not here
					one.call = x.nodes[0]
					one.open = append(one.open, fmt.Sprintf("%s:%d: what serves it is from a module that is not here: what that runs first is not read", s.path, x.line))
					out = append(out, one)
				}
				for k, o := range out[from:] {
					if (x.other(s) || taken[o.call]) && k < len(x.nodes) {
						o.call = x.nodes[k]
					}
					taken[o.call] = true
				}
			}
		}
		if len(out) == n {
			p.gr.wiring.unlisted[s.node] = true
		}
	}
	return out
}

// served adds to out route r served by value v: the function in it, inside the calls that wrap it; a route for each request method where
// a wrapper is given an object of them.
func (p *procedures) served(v ownPlace, r *ownRoute, depth int, out *[]*ownRoute) {
	v, _, ok := p.made(v, false)
	if !ok || depth > ownDepth {
		p.unserved(r, out)
		return
	}
	b := v.f.b
	switch k := b.Ops.Kind[v.x]; {
	case k == model.OpClosure || k == model.OpFuncRef:
		if gs := p.c.closureOf(v.f, v.x); len(gs) == 1 {
			r.handler = p.c.idOf(gs[0])
		}
		*out = append(*out, r)
		return
	case k != model.OpCall:
		p.unserved(r, out)
		return
	}
	r.call = v.f.value(uint32(v.x))
	p.wraps(v, r)
	var inner, made []ownPlace // functions written there or named; what a call makes of one (a schema with a check in it is such a value too)
	for _, a := range callArgs(b, v.x) {
		rd := &ownReader{Graph: p.gr, left: ownWork}
		o := rd.ownSource(v.at(a), 0)
		if o.f == nil {
			continue
		}
		if o.f.b.Ops.Kind[o.x] != model.OpConstructObject {
			if _, fn := rd.functionValue(o, 0); fn && o.f.b.Ops.Kind[o.x] == model.OpCall {
				made = append(made, v.at(a))
			} else if fn {
				inner = append(inner, v.at(a))
			}
			continue
		}
		rd.left = ownWork
		rd.ownOptions(o, "", 0, &r.options)
		byMethod := false
		rd.left = ownWork
		rd.eachMember(o, 0, func(n string, m ownPlace) {
			method, verb := ownVerbs[strings.ToLower(n)]
			if !verb || strings.ToUpper(n) != n || m.f == nil {
				return
			}
			byMethod = true
			one := *r
			one.methods, one.options, one.fronts, one.open = []model.RequestMethod{method}, nil, slices.Clone(r.fronts), slices.Clone(r.open)
			p.served(m, &one, depth+1, out)
		})
		if byMethod {
			return
		}
		rd.left = ownWork
		rd.eachMember(o, 0, func(_ string, m ownPlace) {
			if m.f == nil {
				return
			}
			rd.left = ownWork
			_, fn := rd.functionValue(m, 0)
			if at := rd.ownSource(m, 0); fn && at.f != nil && at.f.b.Ops.Kind[at.x] == model.OpCall {
				made = append(made, m)
			} else if fn {
				inner = append(inner, m)
			}
		})
	}
	slices.Sort(r.options)
	r.options = slices.Compact(r.options)
	if len(inner) == 0 {
		inner = made
	}
	if len(inner) != 1 { // none, or several of which it is not known which serves it
		p.unserved(r, out)
		return
	}
	p.served(inner[0], r, depth+1, out)
}

func (p *procedures) unserved(r *ownRoute, out *[]*ownRoute) {
	r.open = append(r.open, p.c.place(r.call)+": which function serves it, and what stands in front of that, is not known from here on")
	*out = append(*out, r)
}

// wraps adds to r the functions that the wrapper called at v returns.
func (p *procedures) wraps(v ownPlace, r *ownRoute) {
	at := p.c.place(v.f.value(uint32(v.x)))
	g, ok := p.gr.onlyCallee(v)
	if !ok || p.gr.libraryNode(p.c.idOf(g)) {
		s := calledSym(v.f.b, v.x)
		r.fronts = append(r.fronts, p.c.libraryFront(libraryName(symPkg(v.f.b, s), symRecv(v.f.b, s), nameOfSym(v.f.b, s)), at))
		return
	}
	held := nameOfSym(v.f.b, calledSym(v.f.b, v.x))
	held = held[strings.LastIndexByte(held, '.')+1:]
	hs := p.c.returnedClosures(g)
	for _, h := range hs {
		r.fronts = append(r.fronts, front{fn: p.c.idOf(h), at: at, held: held, v: p.c.refuses(p.c.idOf(h), fronts.Framework{Inside: true}, fronts.Next)})
	}
	if len(hs) == 0 {
		r.open = append(r.open, at+": what "+held+" puts in front is not known")
	}
}

// servedUnlisted, on a file whose place makes what it exports routes: no route of it is listed, as what it exports is not read (a name
// taken from another module).
func init() {
	registerAttrs(&heldAttr{Name: "servedUnlisted", Carriers: kinds(KindFile), Joined: true, Vocab: yesNo, Valid: yesNoValid,
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] != KindFile {
				return
			}
			gr.ownRoutes()
			if gr.wiring.unlisted[n] {
				visit(1)
			}
		}})
}
