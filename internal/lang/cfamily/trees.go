package cfamily

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// declKey identifies a declaration across the compiled files that see it (a header's, once).
type declKey struct {
	file, kind, name string
	start            uint32
}

// program is what the compiled files' outputs hold together: every declaration once, with the translation unit it
// was read from, and what the units say of the files (the arms they skipped, the errors clang recovered from). It
// is the unit's reader (front.Reader): the outputs are added one compiled file at a time, in path order.
type program struct {
	l       *Language
	decls   []*Decl
	at      map[declKey]int   // the place of each in decls
	seen    map[declKey]*Decl // each declaration added, by its identity across the units
	sh      *sharedDecls      // the declarations decoded, by their bytes: each decoded once (decoded.go)
	defined map[string]bool   // the USRs of the callables some file defines
	tests   map[string]bool   // the USRs of the functions a test framework's runner call registers (registeredTests)
	nominal map[*Decl]bool    // the classes whose fields are reached only by declaration (nominalRecords)
	unseen  unseen            // the fields code the index does not resolve may name (unseenNames)
	arms    *arms             // the conditional arms each unit skipped
	gaps    *gaps             // the errors clang recovered from and the includes it did not find, in every unit
	of      map[*Decl]dialect // the dialect of the unit a declaration was read from
	unitOf  map[*Decl]string  // the unit a declaration was read from (the first that read it)
	statics map[string]bool   // the variables with internal linkage several units declare (internalVars)
	recs    *records          // the record declarations, with the units that read each
	failed  map[string]error  // per file, why its declarations could not be read (the first reason)
	files   map[string]*ctree.File
	// includes are the include directives the units ran, each once (a header's, whichever units read it); entered
	// the checkout files some unit entered: each states its includes (ctree.File.ImportsStated)
	includes map[Include]bool
	entered  map[string]bool
	installs []installRule   // the build files that install headers (ReadConfig)
	own      map[string]bool // the headers no code outside the repository includes (ownHeaders)
	// heap is what the declarations kept hold on the heap (sharedDecls.heapOf): what Held charges for them
	heap int64
	// partial counts the functions with a part that was not read (Unreadable)
	partial int
}

// fail records that file p's declarations could not be read: the file fails alone (ctree.File.Err), with the first
// reason found. Every other file of the program stands.
func (p *program) fail(file string, err error) {
	if p.failed[file] == nil {
		p.failed[file] = err
	}
}

func (p *program) file(path string) *ctree.File {
	if p.files[path] == nil {
		p.files[path] = &ctree.File{Path: path, SignaturesStated: true} // the emitter writes every signature fact clang holds
	}
	return p.files[path]
}

// Reader starts the reading of one unit's outputs (front.Streamed).
func (l *Language) Reader() front.Reader {
	return &program{l: l, at: map[declKey]int{}, seen: map[declKey]*Decl{}, sh: newSharedDecls(), defined: map[string]bool{}, arms: newArms(), gaps: newGaps(), of: map[*Decl]dialect{},
		unitOf: map[*Decl]string{}, recs: newRecords(), failed: map[string]error{}, files: map[string]*ctree.File{},
		includes: map[Include]bool{}, entered: map[string]bool{}}
}

// Trees reads every compiled file's output into one checked tree per file (front.Hooks): each output decoded and
// added in turn, as the reader is given them.
func (l *Language) Trees(outs []front.Output) ([]*ctree.File, error) {
	rd := l.Reader()
	for _, o := range outs {
		rd.Decode(o)()
	}
	return rd.Trees()
}

// Trees makes one checked tree per file from the outputs added. A header's declarations are read from the first
// compiled file (in path order) that includes it; a function declared without a body is kept only where no file
// of the unit defines it. An output or a declaration that cannot be read fails its own file (the compiled file of
// the output, the file of the declaration) and nothing else: the tree of such a file carries the reason.
func (p *program) Trees() ([]*ctree.File, error) {
	p.seen, p.at, p.sh = nil, nil, nil // the outputs are all added: only the declarations kept are held from here
	p.recs.name()
	p.arms.markDiffering(p.decls)
	p.gaps.place(p)
	p.alternatives()
	units := p.translate()
	p.arms.record(p.files, p.file, units)
	p.fileIncludes()
	out := make([]*ctree.File, 0, len(p.files)+len(p.failed))
	for path, err := range p.failed {
		p.file(path).Err = err
	}
	for _, f := range p.files {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// fileIncludes are each entered file's include directives as its imports, in source order: the checkout file each
// entered by its path, else (a system or dependency header, an absent one) the name as written. Every file a unit
// entered states its includes; one no unit entered (no compiled file includes it) does not.
func (p *program) fileIncludes() {
	byFile := map[string][]Include{}
	for i := range p.includes {
		byFile[i.File] = append(byFile[i.File], i)
	}
	for path := range p.entered {
		f := p.file(path)
		f.ImportsStated = true
		is := byFile[path]
		sort.Slice(is, func(a, b int) bool {
			if is[a].S != is[b].S {
				return is[a].S < is[b].S
			}
			return is[a].To < is[b].To
		})
		for _, i := range is {
			to := i.To
			if to == "" {
				to = i.Name
			}
			f.Imports = append(f.Imports, ctree.Import{Site: ctree.Site{Start: i.S, End: i.E}, Kind: model.ImportPlain, Path: to})
		}
	}
	p.includes, p.entered = nil, nil
}

// Held is what the program holds of the outputs added (front.Reader), by its shape: the declarations kept
// (sharedDecls.heapOf) and its tables of them, one entry per declaration kept in each of seen, at, of and unitOf and in
// the share's by, of and heap (sharedDecls), and the list of them. The declarations' bodies are what grows: none is
// released before the trees are made (Trees), since translating any body reads what every unit gave (the functions
// some file defines, the overloads, the tests registered, the names unresolved code may name).
func (p *program) Held() int64 {
	n := len(p.decls)
	return p.heap + capacity.AllocBytes(int64(cap(p.decls))*8) +
		capacity.MapBytes(n, capacity.SlotOf[declKey, *Decl]()) + capacity.MapBytes(n, capacity.SlotOf[declKey, int]()) + capacity.MapBytes(n, capacity.SlotOf[*Decl, dialect]()) +
		capacity.MapBytes(n, capacity.SlotOf[*Decl, string]()) + capacity.MapBytes(n, capacity.SlotOf[[sha256.Size]byte, *Decl]()) +
		capacity.MapBytes(n, capacity.SlotOf[*Decl, [sha256.Size]byte]()) + capacity.MapBytes(n, capacity.SlotOf[*Decl, int64]())
}

// Decode decodes one compiled file's output and returns what adds it to the program. It reads nothing of the
// program, so the outputs of several files are decoded at once; an output that does not decode adds nothing but
// its file's failure. The output's bytes are not kept: what is added holds the decoded declarations alone.
func (p *program) Decode(o front.Output) func() {
	path := o.Path
	tu, u, err := p.l.decodeUnit(o, p.sh)
	return func() {
		if err != nil {
			p.fail(path, err)
			return
		}
		p.add(path, tu, u)
	}
}

// decodeUnit is the decoded output of compiled file o with its dialect, its declarations shared through sh with the
// unit's other outputs (decode).
func (l *Language) decodeUnit(o front.Output, sh *sharedDecls) (dialect, *unitDoc, error) {
	tu, ok := l.dialectOf(o.Path)
	if !ok {
		return tu, nil, fmt.Errorf("%s: no dialect compiles it", o.Path)
	}
	u, err := decode(o.Bytes, sh)
	if err != nil {
		return tu, nil, fmt.Errorf("%s: %w", o.Path, err)
	}
	for _, d := range u.Decls {
		if d.File == "" || d.Self == nil {
			return tu, nil, fmt.Errorf("%s: a declaration without its file or identity", o.Path)
		}
	}
	return tu, u, nil
}

// add adds the decoded output u of compiled file unit: its declarations (each once, whichever unit read it first),
// the arms it skipped and the errors clang recovered from. A declaration another unit already gave is dropped
// with the rest of u once its implicit members are merged.
func (p *program) add(unit string, tu dialect, u *unitDoc) {
	p.arms.add(unit, u)
	p.gaps.add(unit, u)
	p.entered[unit] = true
	for _, f := range u.Files {
		p.entered[f] = true
	}
	for _, i := range u.Includes {
		p.includes[i] = true
	}
	for _, d := range u.Decls {
		// one declaration of a file, whichever unit read it: by its name's offset (a unit that defines a macro
		// differently, an amalgamation including the file under static, starts the same declaration elsewhere)
		k := declKey{d.File, d.Decl, d.Self.Q, d.At}
		if prev := p.seen[k]; prev != nil && prev != d && d.Decl == "Record" && !sameFields(prev, d) {
			prev.Varied, d.Varied = true, true
		}
		if prev := p.seen[k]; prev != nil && d.Unread < prev.Unread && (d.Parts || prev.Parts) {
			// a unit that has the headers the one before lacked read more of it (a header of the repository, included
			// by both): its reading is the declaration's
			mergeImplicit(d, prev)
			p.heap += p.sh.heapOf(d) - p.sh.heapOf(prev)
			p.sh.drop(prev)
			p.recs.replace(prev, d)
			p.recs.read(unit, d)
			p.decls[p.at[k]] = d
			delete(p.of, prev)
			delete(p.unitOf, prev)
			p.seen[k], p.of[d], p.unitOf[d] = d, tu, unit
			continue
		}
		if prev := p.seen[k]; prev != nil {
			if prev != d {
				p.sh.drop(d) // not kept: no later output shares it
			}
			mergeImplicit(prev, d)
			p.recs.read(unit, prev)
			continue
		}
		p.seen[k] = d
		p.heap += p.sh.heapOf(d)
		p.recs.read(unit, d)
		p.of[d], p.unitOf[d] = tu, unit
		p.at[k] = len(p.decls)
		p.decls = append(p.decls, d)
		if d.Decl == "Function" && d.Body != nil {
			p.defined[d.Self.USR] = true
		}
	}
}

// sameFields reports whether two readings of a record have the same members in the same order.
func sameFields(a, b *Decl) bool {
	return slices.EqualFunc(a.Fields, b.Fields, func(x, y Field) bool { return x.Name == y.Name })
}

// translate turns every declaration into its file's tree and reports the unit each body was read from. A
// declaration the adapter cannot translate fails its file (program.fail). A declaration's decoded bodies are
// released as soon as it is translated: the decoded trees are freed while the checked trees are made, never held
// beside all of them.
func (p *program) translate() map[*ctree.Func]string {
	units := map[*ctree.Func]string{}
	inits := map[string][]*ctree.Stmt{} // per file, its variables' initialisers in source order
	dups := duplicates(p.decls)
	ov := overloadsOf(p.decls)
	p.tests = registeredTests(p.decls) // before any body is translated (and released)
	p.unseen = p.unseenNames()         // likewise: it reads every declaration's code
	p.nominal = p.nominalRecords(p.unseen)
	p.statics = internalVars(p.decls, p.unitOf)
	p.own = p.ownHeaders() // before any body is released
	for _, d := range p.decls {
		p.declare(d, ov, dups, units, inits)
		// nothing reads a body after its declaration's translation: what other declarations read of this one are
		// its fields, its bases and its members' identities
		d.Body, d.Inits = nil, nil
		for _, m := range d.Methods {
			m.Body, m.Inits = nil, nil
		}
	}
	for _, t := range p.gaps.unread {
		tu, ok := p.l.dialectOf(t.File)
		if !ok {
			continue
		}
		c := &Ctx{t: tu.table, ov: ov, defined: p.defined, lib: tu.d.Library(), records: p.recs, dups: dups, statics: p.statics, self: t.File, unit: t.File,
			unseen: p.unseen, gap: model.ReasonMissingDependency}
		inits[t.File] = append(inits[t.File], c.lost(t.Text))
		if c.err != nil {
			p.fail(t.File, fmt.Errorf("%s: %w", t.File, c.err))
		}
	}
	p.partial += len(p.gaps.unread)
	for path, list := range inits {
		p.file(path).Funcs = append(p.file(path).Funcs, initializer(path, list))
	}
	return units
}

// declare translates declaration d into its file's tree (translate).
func (p *program) declare(d *Decl, ov overloads, dups map[string][]string, units map[*ctree.Func]string, inits map[string][]*ctree.Stmt) {
	tu := p.of[d]
	c := &Ctx{t: tu.table, ov: ov, defined: p.defined, tests: p.tests, lib: tu.d.Library(), ub: tu.d.UndefinedFails(), records: p.recs, dups: dups,
		statics: p.statics, self: d.File, source: tu.d.Compiled(d.File), nominal: p.nominal[d], own: p.own[d.File], unseen: p.unseen, unit: p.unitOf[d], gap: p.gaps.unit(p.unitOf[d])}
	if d.Parts && c.gap == model.ReasonParseRecovery {
		c.gap = model.ReasonTypeCheckError // the text is read, and what is not known of it is a name or a type
	}
	f := p.file(d.File)
	switch d.Decl {
	case "Record":
		t := c.recordType(d)
		f.Types = append(f.Types, t)
		for _, m := range t.Methods {
			units[m] = p.unitOf[d]
		}
	case "Enum", "Typedef":
		if err := c.declareNamed(f, d); err != nil {
			p.fail(d.File, err)
		}
	case "Var":
		g, init := c.global(d)
		f.Globals = append(f.Globals, g)
		if init != nil {
			inits[d.File] = append(inits[d.File], init)
		}
	case "Function":
		if d.Body == nil && p.defined[d.Self.USR] {
			return
		}
		var owner *Decl
		if d.Self.Owner != "" {
			// a member defined outside its class (void T::m() {…}): declared in its own file as one of the
			// class's members (the kit's definition block); the class lists it no more
			if owner = c.record(d.Self.Owner); owner == nil {
				p.fail(d.File, fmt.Errorf("%s: %s defines a member of %s, which the unit does not declare", d.File, d.Self.Q, d.Self.Owner))
				return
			}
			c.owner = owner
		}
		fn := c.function(d, owner)
		units[fn] = p.unitOf[d]
		f.Funcs = append(f.Funcs, fn)
	default:
		p.fail(d.File, fmt.Errorf("%s: declaration kind %q", d.File, d.Decl))
	}
	f.Opaque = append(f.Opaque, c.opaque...)
	p.partial += c.partial
	if c.err != nil {
		p.fail(d.File, fmt.Errorf("%s: %w", d.File, c.err))
	}
}

// Unreadable are the functions with a part that was not read, and the headers no unit found (front.Unreadable).
func (p *program) Unreadable() (functions int, headers []string) {
	names := map[string]bool{}
	for a := range p.gaps.absent {
		names[a.Name] = true
	}
	return p.partial, slices.Sorted(maps.Keys(names))
}
