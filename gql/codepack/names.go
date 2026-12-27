package codepack

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
)

// A lead names a function as its author wrote it, and many functions can have that name. The answer around the asked
// line says which is meant: the one the asked code calls or is called by, or one its files or its type declare. Only
// where nothing of that holds a function of the name is the name open; then every function it names is stated, once.

// Candidate is a function a name names: its name and place as the graph gives them, and its last line (0: not given).
type Candidate struct {
	Name  string
	Place string
	End   int
}

// Near is the code around an answer's asked line, which decides what a name means there.
type Near struct {
	files  map[string]bool // the asked line's file and the lead's
	scope  string          // what declares the asked function: its type, else its package or module
	called map[string]bool // the asked function, what it calls and what calls it, by place
	named  map[string]bool // every other function the answer names, by place
}

// NearOf is the code around the asked line of an answer; files are the lead's other files (graph paths).
func NearOf(document string, answer []byte, files []string) (*Near, error) {
	root, _, err := parse(document, answer)
	if err != nil {
		return nil, err
	}
	return collect(root, func(p string) string { return p }).near(files), nil
}

// near reads Near of the collected answer, without the functions the lead names.
func (fc *facts) near(files []string) *Near {
	n := &Near{files: map[string]bool{}, called: map[string]bool{}, named: fc.functions}
	for _, f := range files {
		n.files[f] = true
	}
	file, line, ok := splitPlace(fc.site)
	if ok {
		n.files[file] = true
	}
	var asked *span
	for _, s := range fc.spans {
		if ok && s.holds(file, line) && !s.anon && !initKinds[s.kind] && (asked == nil || s.end-s.start < asked.end-asked.start) {
			asked = s
		}
		if fc.functions[s.key()] && (s.sec == secAsked || s.sec == secCallees || s.sec == secOwner) {
			n.called[s.key()] = true
		}
	}
	for _, m := range fc.marks {
		if m.sec == secCallers && m.owner != "" {
			n.called[m.owner] = true
		}
	}
	if asked != nil {
		n.called[asked.key()] = true
		n.scope = scopeOf(asked.name)
	}
	return n
}

// scopeOf is what declares a function of this name: the name up to its last part.
func scopeOf(name string) string {
	return name[:max(strings.LastIndex(name, "."), 0)]
}

// Of is the candidates the code around the asked line means, nearest first: those it calls or is called by and those
// its files or its type declare, else those the answer names elsewhere. None: the name is open.
func (n *Near) Of(cands []Candidate) []Candidate {
	pick := func(keep func(c *Candidate) bool) []Candidate {
		var out []Candidate
		for i := range cands {
			if keep(&cands[i]) {
				out = append(out, cands[i])
			}
		}
		return out
	}
	near := pick(func(c *Candidate) bool { return n.called[c.Place] || n.declares(c) })
	if len(near) == 0 {
		return pick(func(c *Candidate) bool { return n.named[c.Place] })
	}
	slices.SortStableFunc(near, func(a, b Candidate) int {
		return cmp.Compare(btoi(n.called[b.Place]), btoi(n.called[a.Place]))
	})
	return near
}

// declares reports whether the lead's files or the asked function's type declare c.
func (n *Near) declares(c *Candidate) bool {
	f, _, ok := splitPlace(c.Place)
	return ok && (n.files[f] || n.scope != "" && scopeOf(c.Name) == n.scope)
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Order sorts open candidates by what they have to do with the change and the asked line: those the change touches,
// then those sharing the longest directory with a file of the lead's.
func (n *Near) Order(cands []Candidate, changes *Changes) (touched, rest []Candidate) {
	for _, c := range cands {
		if changes.touches(c) {
			touched = append(touched, c)
		} else {
			rest = append(rest, c)
		}
	}
	shared := func(c Candidate) int {
		f, _, _ := splitPlace(c.Place)
		best := 0
		for own := range n.files {
			a, b := strings.Split(path.Dir(f), "/"), strings.Split(path.Dir(own), "/")
			i := 0
			for i < len(a) && i < len(b) && a[i] == b[i] {
				i++
			}
			best = max(best, i)
		}
		return best
	}
	slices.SortStableFunc(rest, func(a, b Candidate) int { return cmp.Compare(shared(b), shared(a)) })
	return touched, rest
}

// touches reports whether the change adds or changes a line of c.
func (c *Changes) touches(f Candidate) bool {
	file, line, ok := splitPlace(f.Place)
	if c == nil || !ok {
		return false
	}
	return slices.ContainsFunc(c.Changed[file], func(l int) bool { return l >= line && l <= max(f.End, line) })
}

// PlacesText is cands as places, each file once with its lines, in the order the files first come.
func PlacesText(cands []Candidate, disp func(string) string) string {
	lines := map[string][]int{}
	var files []string
	for _, c := range cands {
		f, l, ok := splitPlace(c.Place)
		if !ok {
			continue
		}
		if lines[f] == nil {
			files = append(files, f)
		}
		lines[f] = append(lines[f], l)
	}
	for i, f := range files {
		slices.Sort(lines[f])
		at := make([]string, len(lines[f]))
		for k, l := range lines[f] {
			at[k] = strconv.Itoa(l)
		}
		files[i] = disp(f) + ":" + strings.Join(at, ",")
	}
	return strings.Join(files, "; ")
}

// sharedName is a name of the lead's that several functions have.
type sharedName struct {
	name  string
	cands []Candidate
	nodes map[string]*node // the answer's node of each candidate, by place
}

// openName is what is stated of the names nothing around the asked line decides: the functions they name whose bodies
// are not shown. Names that name the same functions are one.
type openName struct {
	names   []string
	total   int
	touched int
	rest    []Candidate
}

// resolveShared shows, of each name several functions have, those the code around the asked line means; of an open
// one, those the change touches, the others kept as places (openNames).
func (p *pack) resolveShared() {
	fc := p.fc
	if len(fc.shared) == 0 {
		return
	}
	near := fc.near(p.in.LeadFiles)
	open := map[string]*openName{}
	for _, sh := range fc.shared {
		meant := near.Of(sh.cands)
		if len(meant) > 0 {
			for i := range meant {
				c := &meant[i]
				s := fc.spans[c.Place]
				if s != nil && s.sec < noSection && len(meant) > 1 && !near.declares(c) && !p.in.Changes.touches(*c) {
					continue // one of the several functions a call may run: shown where that call's are
				}
				fc.leadNamed(sh.nodes[c.Place], len(meant) > 1)
			}
			touched, rest := near.Order(slices.DeleteFunc(slices.Clone(sh.cands), func(c Candidate) bool { return slices.Contains(meant, c) }), p.in.Changes)
			for _, c := range append(touched, rest...) {
				p.fellows = append(p.fellows, sh.nodes[c.Place])
			}
			fc.notes = append(fc.notes, fmt.Sprintf("the lead's %s is the name of %d functions; the lead's own code calls, is called by or declares %d of them, and the package shows those",
				sh.name, len(sh.cands), len(meant)))
			continue
		}
		touched, rest := near.Order(sh.cands, p.in.Changes)
		for _, c := range touched {
			fc.leadNamed(sh.nodes[c.Place], true)
		}
		for _, c := range rest {
			p.fellows = append(p.fellows, sh.nodes[c.Place])
		}
		key := PlacesText(sh.cands, func(f string) string { return f })
		if o := open[key]; o != nil {
			o.names = append(o.names, sh.name)
			continue
		}
		o := &openName{names: []string{sh.name}, total: len(sh.cands), touched: len(touched), rest: rest}
		open[key] = o
		p.open = append(p.open, o)
	}
}

// leadNamed shows a function the lead names whole, in the section of those.
func (fc *facts) leadNamed(n *node, several bool) {
	s := fc.spanOf(n, true)
	if s == nil {
		return
	}
	note := "named by the lead"
	if several {
		note = "named by the lead (one of the functions its name names)"
	}
	fc.add(&mark{file: s.file, line: s.start, sec: secNamed, notes: []string{note}, owner: s.key(), field: n.field})
}

// writeFellows is the functions of the lead's names that its own code does not mean, whole, those the change touches
// and then the nearest first, while room bytes last (0: no limit): what the lead's function is compared with. They take
// only what the rest of the package leaves.
func (p *pack) writeFellows(room int) string {
	if len(p.fellows) == 0 || p.offSecs.has(secNamed) {
		return ""
	}
	const title = "\n## Other functions of the same names\n"
	var b strings.Builder
	b.WriteString(title)
	library := func(n *node) int {
		if f, _, ok := splitPlace(n.str("place")); ok && p.in.Libraries[f] {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(p.fellows, func(a, b *node) int { return cmp.Compare(library(a), library(b)) }) // a library's take what the others leave
	for _, n := range p.fellows {
		file, line, ok := splitPlace(n.str("place"))
		end, given := n.num("endLine")
		if !ok || !given || end-line >= p.in.BodyLines || p.fc.spans[n.str("place")] != nil {
			continue
		}
		var one strings.Builder
		one.WriteString("\n")
		p.writeUnit(&one, &unit{file: file, sec: secNamed, span: &span{name: n.str("name"), file: file, start: line, end: end, sec: secNamed, named: true, doc: n.str("doc")}}, level{window: Window})
		if room > 0 && b.Len()+one.Len() > room {
			continue // a shorter one after it may fit
		}
		b.WriteString(one.String())
	}
	if b.Len() == len(title) {
		return ""
	}
	return b.String()
}

// writeOpenNames states every open name's functions as places. It is outside the budget: code is never cut for it,
// and it is never cut itself.
func (p *pack) writeOpenNames() string {
	if len(p.open) == 0 || p.offSecs.has(secNamed) {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## Names of the lead that stay open\nNo call, file or type of the lead's code says which function is meant.\n")
	for _, o := range p.open {
		fmt.Fprintf(&b, "* %s: %d functions", strings.Join(o.names, ", "), o.total)
		if o.touched > 0 {
			fmt.Fprintf(&b, ", %d of them changed by the pull request and in %q; the others", o.touched, sectionTitles[secNamed])
		}
		if len(o.rest) > 0 {
			fmt.Fprintf(&b, ", nearest the lead first: %s", PlacesText(o.rest, p.in.Checkout.Display))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Holds reads a rendered package: whether it shows every line of file (as the checkout names it) from first to last.
func Holds(pkg string) func(file string, first, last int) bool {
	shown := map[string]map[int]bool{}
	file := ""
	for _, l := range strings.Split(pkg, "\n") {
		if head, ok := strings.CutPrefix(l, "### "); ok {
			if _, place, ok := strings.Cut(head, " — "); ok && strings.Contains(place, ":") {
				head = place
			}
			file, _, _ = strings.Cut(head, ":")
			file, _, _ = strings.Cut(file, " — ")
			continue
		}
		num, _, ok := strings.Cut(l, " │ ")
		if !ok {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimLeft(num, " +>")); err == nil {
			if shown[file] == nil {
				shown[file] = map[int]bool{}
			}
			shown[file][n] = true
		}
	}
	return func(file string, first, last int) bool {
		for l := first; l <= last; l++ {
			if !shown[file][l] {
				return false
			}
		}
		return true
	}
}
