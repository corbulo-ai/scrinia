package cfamily

import (
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// gaps are what clang could not read in the units and went on from: the includes it did not find and the errors it
// recovered from. An absent include is a record of the file that wrote it; an error is a record of the body it is
// in (the body is not translated) or, outside every body, of its file.
//
// The reason of an error's record is ParseRecovery when a unit with every include present reported it: the source
// has the error on its own. It is MissingDependency when only units with an absent include reported it: clang
// cannot tell an error the absent declarations cause from any other, so in such a unit every error is recorded as
// a use of what the absent header would have declared.
type gaps struct {
	errs    map[Error]bool        // each error, and whether a unit with every include present reported it
	unread  map[declKey]Swallowed // each text that holds a function no unit read as one, by its file and place
	absent  map[Absent]bool       // each include directive no unit found the file of
	lacking map[string]bool       // the units with an absent include
	byFile  map[string][]uint32   // per file, its errors' offsets in order (set by place)
}

func newGaps() *gaps {
	return &gaps{errs: map[Error]bool{}, unread: map[declKey]Swallowed{}, absent: map[Absent]bool{}, lacking: map[string]bool{}}
}

// add records one unit's errors and absent includes. An include a file outside the checkout wrote is recorded at
// the start of the unit's own file.
func (g *gaps) add(unit string, u *unitDoc) {
	for _, a := range u.Absent {
		if a.File == "" {
			a = Absent{File: unit, Name: a.Name}
		}
		g.absent[a] = true
		g.lacking[unit] = true
	}
	for _, t := range u.Swallowed {
		if at := (declKey{file: t.File, start: t.Text.S}); g.unread[at].Text == nil {
			g.unread[at] = t
		}
	}
	whole := len(u.Absent) == 0
	for _, e := range u.Errors {
		g.errs[e] = g.errs[e] || whole
	}
}

// why is the reason of the errors of file from s to e ("" when it has none there), marking them placed.
func (g *gaps) why(file string, s, e uint32, placed map[Error]bool) model.Reason {
	offs := g.byFile[file]
	var why model.Reason
	for i := sort.Search(len(offs), func(i int) bool { return offs[i] >= s }); i < len(offs) && offs[i] < e; i++ {
		x := Error{File: file, S: offs[i]}
		placed[x] = true
		if g.errs[x] {
			why = model.ReasonParseRecovery
		} else if why == 0 {
			why = model.ReasonMissingDependency
		}
	}
	return why
}

// unit is the reason of a gap of a declaration read from unit that no error of its own explains (it names a
// declaration that is invalid).
func (g *gaps) unit(unit string) model.Reason {
	if g.lacking[unit] {
		return model.ReasonMissingDependency
	}
	return model.ReasonParseRecovery
}

// place marks each body holding an error or naming an invalid declaration (Decl.Open: it is not translated), and
// records on its file every absent include, every error outside the bodies and every declaration outside them
// whose type or initialiser is not the source's.
func (g *gaps) place(p *program) {
	g.byFile = map[string][]uint32{}
	for e := range g.errs {
		g.byFile[e.File] = append(g.byFile[e.File], e.S)
	}
	for _, offs := range g.byFile {
		sort.Slice(offs, func(i, j int) bool { return offs[i] < offs[j] })
	}
	open := model.LayerDecl | model.LayerControl | model.LayerValue | model.LayerCall
	record := func(file string, s, e uint32, row uint16, why model.Reason) {
		f := p.file(file)
		f.Opaque = append(f.Opaque, ctree.FileOpaque{Site: ctree.Site{Start: s, End: e}, Row: row, Reason: why, Open: open})
	}
	placed := map[Error]bool{}
	body := func(file string, d *Decl, unit string) {
		if d.Body == nil {
			return
		}
		if d.Parts {
			g.why(file, d.S, d.E, placed) // the body states each error in its place
			return
		}
		if d.Open = g.why(file, d.S, d.E, placed); d.Open == 0 && (d.Invalid || d.BadRef) {
			d.Open = g.unit(unit)
		}
	}
	for _, d := range p.decls {
		switch d.Decl {
		case "Function":
			body(d.File, d, p.unitOf[d])
		case "Record":
			for _, m := range d.Methods {
				body(d.File, m, p.unitOf[d])
			}
			for _, f := range d.Fields {
				if f.Invalid && !g.has(d.File, f.S, f.E) {
					record(d.File, f.S, f.E, RowInvalidDecl, g.unit(p.unitOf[d]))
				}
			}
		case "Var", "Typedef":
			if (d.Invalid || d.BadRef) && !g.has(d.File, d.S, d.E) {
				record(d.File, d.S, d.E, RowInvalidDecl, g.unit(p.unitOf[d]))
			}
		}
	}
	for _, e := range sortedErrors(g.errs) {
		if !placed[e] { // an error outside every function body: the declarations there are not known
			why := model.ReasonMissingDependency
			if g.errs[e] {
				why = model.ReasonParseRecovery
			}
			record(e.File, e.S, e.S, RowInvalidDecl, why)
		}
	}
	for at, t := range g.unread {
		if slices.ContainsFunc(p.decls, func(d *Decl) bool {
			return d.File == t.File && d.Decl == "Function" && d.Body != nil && d.S < t.Text.E && t.Text.S < d.E
		}) {
			delete(g.unread, at) // another unit read it
			continue
		}
		// what it declares is not known; what it names is stated where it stands (program.translate)
		f := p.file(t.File)
		f.Opaque = append(f.Opaque, ctree.FileOpaque{Site: Site(t.Text), Row: RowLost, Reason: model.ReasonParseRecovery, Open: model.LayerDecl})
	}
	for _, a := range sortedAbsent(g.absent) {
		record(a.File, a.S, a.E, RowAbsentInclude, model.ReasonMissingDependency)
	}
}

// has reports an error of file from s to e.
func (g *gaps) has(file string, s, e uint32) bool {
	offs := g.byFile[file]
	i := sort.Search(len(offs), func(i int) bool { return offs[i] >= s })
	return i < len(offs) && offs[i] < e
}

func sortedAbsent(m map[Absent]bool) []Absent {
	out := make([]Absent, 0, len(m))
	for a := range m {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		x, y := out[i], out[j]
		return x.File < y.File || x.File == y.File && (x.S < y.S || x.S == y.S && x.Name < y.Name)
	})
	return out
}

func sortedErrors(m map[Error]bool) []Error {
	out := make([]Error, 0, len(m))
	for e := range m {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].File < out[j].File || out[i].File == out[j].File && out[i].S < out[j].S
	})
	return out
}
