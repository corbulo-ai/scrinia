package memgraph

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/fronts"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/pathlang"
)

// pathFront is a file whose function runs before the routes beside it, for the paths it states: of each route it is decided whether all
// its paths are among them, none, or some. Where some are not, the front says which one: a request for it reaches the route alone.
type pathFront struct {
	file   string
	fronts []front
	open   []string       // what of its function is not known
	always *pathlang.Lang // the paths it runs for
	asking *pathlang.Lang // those it runs for where the request has, or has not, something besides
	unread string         // why its paths are not all known; "": they are
}

// pathFront reads file s: what it exports, and the patterns of its configuration.
func (p *procedures) pathFront(s *servedFile) *pathFront {
	b := fronts.FilesBefore
	out := &pathFront{file: s.path, always: pathlang.Union(), asking: pathlang.Union()}
	config := false
	for _, x := range s.exports {
		switch {
		case x.as == b.Config:
			config = true
			ws := p.c.pass.writes[x.variable]
			if len(ws) != 1 {
				out.unread = s.path + ": its " + b.Config + " is not read"
				continue
			}
			rd := &ownReader{Graph: p.gr, left: ownWork}
			o := rd.ownSource(ownPlace{f: ws[0].f, x: model.OpIx(ws[0].f.b.Ops.B[ws[0].op])}, 0)
			m, has := rd.ownMember(o, b.Paths, 0)
			switch {
			case o.f == nil || o.f.b.Ops.Kind[o.x] != model.OpConstructObject:
				out.unread = s.path + ": its " + b.Config + " is not read"
			case !has:
				config = false // it states something else, and no paths
			default:
				out.patterns(p, rd, m, s.path)
			}
		case x.as == "default" || slices.Contains(b.Names, x.as):
			r := &ownRoute{handler: model.NoIndex}
			if x.fn != model.NoIndex {
				r.handler = x.fn
			} else if ws := p.c.pass.writes[x.variable]; len(ws) == 1 {
				var rs []*ownRoute
				v := ownPlace{f: ws[0].f, x: model.OpIx(ws[0].f.b.Ops.B[ws[0].op])}
				r.call = v.f.value(uint32(v.x))
				if p.served(v, r, 0, &rs); len(rs) == 1 {
					r = rs[0]
				}
			}
			out.fronts, out.open = r.fronts, r.open
			if r.handler != model.NoIndex {
				out.fronts = append(out.fronts, front{fn: r.handler, at: p.c.place(r.handler), held: x.as, v: p.c.refuses(r.handler, b.Form, fronts.Responds), reads: p.c.readsPath(r.handler)})
			}
		}
	}
	if !config {
		out.always = pathlang.Everything()
	}
	if len(out.fronts) == 0 && len(out.open) == 0 {
		out.open = []string{s.path + ": the function that runs before the routes is not read"}
	}
	return out
}

// patterns adds what value v states: a pattern, an object with one, or a list of these.
func (f *pathFront) patterns(p *procedures, rd *ownReader, v ownPlace, file string) {
	b := fronts.FilesBefore
	v = rd.ownSource(v, 0)
	if v.f == nil {
		f.unread = file + ": a pattern of its " + b.Paths + " is not read"
		return
	}
	at := p.c.place(v.f.value(uint32(v.x)))
	switch k := v.f.b.Ops.Kind[v.x]; {
	case k == model.OpConstructCollection:
		for i := range v.f.b.Ops.Kind {
			if v.f.b.Ops.Kind[i] == model.OpCopyElems && v.f.b.Ops.A[i] == model.Operand(v.x) {
				f.patterns(p, rd, v.at(model.OpIx(v.f.b.Ops.B[i])), file)
			} else if w, ok := v.f.b.AsElemWrite(model.OpIx(i)); ok && v.f.b.Ops.A[i] == model.Operand(v.x) {
				f.patterns(p, rd, v.at(model.OpIx(w.Value())), file)
			}
		}
		return
	case k == model.OpConstructObject:
		src, ok := rd.ownMember(v, b.Source, 0)
		if !ok {
			f.unread = at + ": a pattern is not read"
			return
		}
		into := &f.always
		for _, n := range b.Asks {
			if _, asks := rd.ownMember(v, n, 0); asks {
				into = &f.asking
			}
		}
		if _, other := rd.ownMember(v, b.Ignores, 0); other {
			f.unread = at + ": whether a path has its language before it is not read"
			return
		}
		f.pattern(rd, src, at, into)
		return
	}
	f.pattern(rd, v, at, &f.always)
}

func (f *pathFront) pattern(rd *ownReader, v ownPlace, at string, into **pathlang.Lang) {
	text, constant := rd.ownText(v, 0)
	if !constant {
		f.unread = at + ": a pattern that is no constant is not read"
		return
	}
	re, err := pathlang.PathPattern(text)
	if err == nil {
		var l *pathlang.Lang
		if l, err = pathlang.Regexp(re); err == nil {
			*into = pathlang.Union(*into, l)
			return
		}
	}
	f.unread = at + ": the pattern " + text + " is not read: " + strings.TrimPrefix(err.Error(), "pathlang: ")
}

// onto puts the file's function in front of route r where it runs for all its paths, and says what is open where it does for some, or that
// is not known.
func (f *pathFront) onto(r *ownRoute) {
	l, ok := pathlang.Route(r.path)
	if !ok {
		r.open = append(r.open, f.file+": its function runs before the routes whose paths it states; whether this is one of them is not known, as its own path is not")
		return
	}
	c, inside, outside := pathlang.Covers(f.always, l)
	if c == pathlang.All {
		r.fronts, r.open = slices.Clone(f.fronts), slices.Clone(f.open)
		return
	}
	switch {
	case f.unread != "":
		r.open = append(r.open, f.unread+"; whether its function runs before this route is not known")
	case c == pathlang.Unknown:
		r.open = append(r.open, f.file+": whether its function runs before this route was not worked out")
	case c == pathlang.Some:
		r.open = append(r.open, f.file+": its function runs before a part of this route's paths alone: before "+inside+", not before "+outside)
	}
	if c == pathlang.Unknown || f.unread != "" {
		return
	}
	may, where, _ := pathlang.Covers(f.asking, l)
	if c == pathlang.None && may == pathlang.None {
		r.left = append(r.left, f.file+": its function does not run before this route: no path of it is among those it states")
	}
	if may == pathlang.All || may == pathlang.Some {
		r.open = append(r.open, f.file+": its function runs before "+where+" only where the request has, or has not, what its "+fronts.FilesBefore.Paths+" asks for besides")
	}
}

// readsPath are the places where function h, or one of the program's that it calls, reads the path of the request: what it does for some paths
// alone is decided by these.
func (c *wrapper) readsPath(h uint32) []string {
	var out []string
	seen := map[uint32]bool{h: true}
	for next := []uint32{h}; len(next) > 0; next = next[1:] {
		f := c.gr.fns[next[0]]
		if f == nil || f.absent || c.gr.libraryNode(next[0]) {
			continue
		}
		for i, k := range f.b.Ops.Kind {
			if k == model.OpFieldRead && nameOfSym(f.b, model.SymIx(f.b.Ops.B[i])) == fronts.FilesBefore.Path {
				out = append(out, c.place(f.value(uint32(i))))
			}
			if k != model.OpCall {
				continue
			}
			for _, t := range c.calleesOf(f, model.OpIx(i)) {
				if !seen[t] {
					seen[t] = true
					next = append(next, t)
				}
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
