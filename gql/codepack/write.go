package codepack

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// write is the package at one level.
func (p *pack) write(lv level) string {
	var b strings.Builder
	b.WriteString("# Code package\n")
	fmt.Fprintf(&b, "Asked: %s\n", strings.Join(p.fc.asked, "; "))
	b.WriteString("Each line: number, `>` a line the answer names, `+` a line the pull request added or changed; the facts the answer gives of a line follow it, marked ◀. `-` lines were removed by the pull request.\n")
	switch {
	case p.in.Changes == nil:
		b.WriteString("Not given: the pull request's changes, so no line is marked added, changed or removed.\n")
	case p.in.Changes.Removed == nil:
		b.WriteString("Not given: the lines the pull request removed, so none is shown.\n")
	}
	for _, n := range p.notAsked {
		fmt.Fprintf(&b, "Not asked: %s\n", n)
	}
	for _, n := range p.fc.notes {
		fmt.Fprintf(&b, "Note: %s\n", p.displayText(n))
	}
	if len(p.fc.unnamed) > 0 {
		fmt.Fprintf(&b, "Named by the lead, not found in the graph: %s\n", strings.Join(p.fc.unnamed, ", "))
	}
	if len(p.fc.outside) > 0 {
		fmt.Fprintf(&b, "Outside the repository, no body in the graph: %s\n", strings.Join(p.fc.outside, ", "))
	}
	for _, e := range p.errs {
		if p.underOutside(e.Path) {
			continue // a field of a callee outside the repository: the callee is named in the line above
		}
		fmt.Fprintf(&b, "The graph refused part of the answer: %s (at %s)\n", p.displayText(e.Message), pathText(e.Path))
	}
	if len(p.off) > 0 {
		fmt.Fprintf(&b, "Switched off in this variant: %s.\n", strings.Join(p.off, ", "))
	}
	if !slices.Contains(p.off, "glance") {
		p.writeGlance(&b)
	}
	if lv != (level{window: Window}) && p.in.Budget > 0 {
		fmt.Fprintf(&b, "Cut to a budget of %d bytes: windows of ±%d lines", p.in.Budget, lv.window)
		var ws []string
		for s := secCallees; s < noSection; s++ {
			if lv.windowed.has(s) && !lv.dropped.has(s) {
				ws = append(ws, sectionTitles[s])
			}
		}
		if len(ws) > 0 {
			fmt.Fprintf(&b, "; bodies shown as windows in: %s", strings.Join(ws, "; "))
		}
		if lv.libWindowed != 0 {
			b.WriteString("; the bodies of a library's copy cut first")
		}
		if lv.askedWindow {
			b.WriteString("; the asked function shown as windows")
		}
		b.WriteString(".\n")
	}
	var dropped = map[section][]*unit{}
	cur := section(0)
	verdicts := false
	hosts := map[*span]bool{} // the functions this level shows
	for _, u := range p.units {
		if u.span != nil && !p.offSecs.has(u.sec) && !lv.leavesOut(u) {
			hosts[u.span] = true
		}
	}
	for _, u := range p.units {
		if u.sec == secState {
			own := *u
			own.marks = slices.DeleteFunc(slices.Clone(u.marks), func(m *mark) bool { return m.host != nil && hosts[m.host] })
			if len(own.marks) == 0 {
				continue
			}
			u = &own
		}
		if p.offSecs.has(u.sec) {
			continue
		}
		if lv.leavesOut(u) {
			dropped[u.sec] = append(dropped[u.sec], u)
			continue
		}
		if u.sec != secAsked && !verdicts {
			p.writeVerdicts(&b)
			verdicts = true
		}
		if u.sec != cur {
			cur = u.sec
			fmt.Fprintf(&b, "\n## %s\n", sectionTitles[cur])
		}
		b.WriteString("\n")
		p.writeUnit(&b, u, lv)
	}
	if !verdicts {
		p.writeVerdicts(&b)
	}
	for _, s := range p.cutOrderOf() {
		us := dropped[s]
		if len(us) == 0 {
			continue
		}
		names := make([]string, len(us))
		fieldsSeen := map[string]bool{}
		var fieldList []string
		for i, u := range us {
			names[i] = p.unitName(u)
			for _, m := range u.marks {
				if m.field != "" && !fieldsSeen[m.field] {
					fieldsSeen[m.field] = true
					fieldList = append(fieldList, m.field)
				}
			}
		}
		fmt.Fprintf(&b, "\n## %s: left out for the budget\n%d places: %s. Ask the document again with a larger budget, or ask its %s alone.\n",
			sectionTitles[s], len(us), strings.Join(names, "; "), strings.Join(fieldList, ", "))
	}
	p.writeLists(&b, lv)
	return b.String()
}

func pathText(path []any) string {
	parts := make([]string, len(path))
	for i, v := range path {
		parts[i] = fmt.Sprint(v)
	}
	return strings.Join(parts, ".")
}

func (p *pack) unitName(u *unit) string {
	if u.span != nil {
		return fmt.Sprintf("%s (%s:%d)", shortName(u.span.name), p.in.Checkout.Display(u.span.file), u.span.start)
	}
	return p.in.Checkout.Display(u.file)
}

// writeUnit writes one function, or one file's places outside every answered function.
func (p *pack) writeUnit(b *strings.Builder, u *unit, lv level) {
	f := p.file(u.file)
	byLine := lineNotes(u.marks)
	strong := map[int]bool{}
	for _, m := range u.marks {
		if len(m.notes) > 0 || m.asked {
			strong[m.line] = true
		}
	}
	marked := make([]int, 0, len(strong))
	for l := range strong {
		marked = append(marked, l)
	}
	slices.Sort(marked)
	display := p.in.Checkout.Display(u.file)
	var from, to int
	whole := false
	s := u.span
	switch {
	case s != nil:
		from, to = s.start, s.end
		if to == 0 {
			fmt.Fprintf(b, "### %s — %s:%d (the answer gives no end line: windows only)\n", shortName(s.name), display, s.start)
			to = len(f.lines)
		} else {
			fmt.Fprintf(b, "### %s — %s:%d-%d\n", shortName(s.name), display, s.start, s.end)
			lines := s.end - s.start + 1
			initWindow := u.sec == secAsked && initKinds[s.kind] && lines > p.in.BodyLines
			switch u.sec {
			case secAsked:
				whole = !lv.askedWindow && lines <= p.in.BodyLines && p.in.SiteWindow == 0
			case secCallers:
				whole = u.callerOrd < CallersWhole && lines <= CallerBodyLines && !lv.windows(u)
			default:
				limit := p.in.BodyLines
				if u.sec == secOwner {
					limit = OwnerBodyLines
				}
				whole = s.named && (wholeSections[u.sec] || u.sec == secTests && p.in.WholeTests) && lines <= limit && !lv.windows(u)
			}
			if !whole {
				why := fmt.Sprintf("the body is %d lines, over %d", lines, p.in.BodyLines)
				switch {
				case initWindow:
					why = fmt.Sprintf("no function but the %s initialiser (%d lines) holds the asked line: ±%d lines around it", s.kind, lines, InitWindow)
				case u.sec == secAsked && p.in.SiteWindow == 0 && !lv.askedWindow:
					why = fmt.Sprintf("the body is %d lines, over %d: its signature, the functions declared in it whole, ±%d lines around the asked line and the lines the answer names", lines, p.in.BodyLines, InitWindow)
					if _, ok := p.askedLineIn(s); !ok {
						why = fmt.Sprintf("the body is %d lines, over %d: its signature, the functions declared in it whole and the lines the answer names", lines, p.in.BodyLines)
					}
					if p.in.Changes != nil && len(p.in.Changes.Changed[s.file]) > 0 {
						why += fmt.Sprintf(", and its changed lines up to %d lines in all", p.in.BodyLines)
					}
				case u.sec == secCallers:
					why = fmt.Sprintf("a caller is shown whole up to %d lines, the first %d of them; this one: the call and the statements defining what it passes", CallerBodyLines, CallersWhole)
				case u.sec == secAsked && p.in.SiteWindow > 0:
					why = fmt.Sprintf("this variant shows the asked function as windows of ±%d lines", p.in.SiteWindow)
				case u.sec == secOwner && lines > OwnerBodyLines:
					why = fmt.Sprintf("the body is %d lines, over %d for the function's other calls", lines, OwnerBodyLines)
				case lines > p.in.BodyLines:
				case !wholeSections[u.sec] || !s.named:
					why = "this section shows the lines the answer names"
				default:
					why = "cut to the budget"
				}
				fmt.Fprintf(b, "(windows around its marked lines: %s; the whole body is lines %d-%d)\n", why, s.start, s.end)
			}
		}
		if u.sec == secAsked {
			p.writeEnclosingType(b, s)
			if h := p.anonHolder; h != nil && s.file == h.file && s.start <= h.start && h.end <= s.end {
				fmt.Fprintf(b, "the asked line is inside an anonymous function declared in it: %s (lines %d-%d), shown whole\n", shortName(h.name), h.start, h.end)
			}
		}
		if s.doc != "" {
			for _, l := range strings.Split(strings.TrimSpace(s.doc), "\n") {
				fmt.Fprintf(b, "doc: %s\n", l)
			}
		}
		if s.params != nil {
			fmt.Fprintf(b, "parameters: %s\n", orNone(s.params))
		}
		if s.results != nil {
			fmt.Fprintf(b, "results: %s\n", orNone(s.results))
		}
		for _, x := range s.facts {
			fmt.Fprintf(b, "%s\n", x)
		}
	case u.sec == secState:
		fmt.Fprintf(b, "### %s — declarations\n", display)
		from, to = 1, len(f.lines)
	default:
		fmt.Fprintf(b, "### %s — no function the answer gives holds these lines\n", display)
		from, to = 1, len(f.lines)
	}
	if f.refused != "" {
		fmt.Fprintf(b, "Text not shown: %s.\n", f.refused)
		for _, l := range marked {
			for _, n := range byLine[l] {
				fmt.Fprintf(b, "  line %d ◀ %s\n", l, n)
			}
		}
		return
	}
	if !f.verified {
		b.WriteString("(not verified: the generation records no digest of this file)\n")
	}
	shown := map[int]bool{}
	if whole {
		for l := from; l <= to; l++ {
			shown[l] = true
		}
	} else {
		if s != nil {
			shown[s.start] = true
		}
		if p.in.Changes != nil {
			for _, r := range p.in.Changes.Removed[u.file] {
				if r.After >= from && r.After <= to {
					shown[r.After] = true
				}
			}
		}
		w := lv.window
		switch {
		case narrowSections[u.sec]:
			w = 0
		case u.sec == secAsked && p.in.SiteWindow > 0 && !lv.askedWindow:
			w = p.in.SiteWindow
		case u.sec == secCallers && s == nil:
			w = 0 // a condition or a middleware on the way to a caller, in no function the answer gives: its line
		case u.sec == secCallers:
			w = max(w, statementLines) // the call and the statements defining what it passes
		}
		if u.sec == secAsked && s != nil && p.in.SiteWindow == 0 && !lv.askedWindow {
			// a long asked function: ±InitWindow lines around the asked line, its changed lines, and every function
			// declared in it whole
			al, asked := p.askedLineIn(s)
			if asked {
				for x := al - InitWindow; x <= al+InitWindow; x++ {
					if x >= from && x <= to {
						shown[x] = true
					}
				}
			}
			p.showChanged(shown, u.file, from, to, al, w)
			if !asked && len(shown) <= 1 {
				// asked by its name, with no line of it changed: its first lines, as many as a whole body may have
				for x := from; x < from+p.in.BodyLines && x <= to; x++ {
					shown[x] = true
				}
			}
			for _, n := range s.nested {
				for x := n.start; x <= n.end; x++ {
					shown[x] = true
				}
			}
		}
		for _, l := range marked {
			for x := l - w; x <= l+w; x++ {
				if x >= from && x <= to {
					shown[x] = true
				}
			}
		}
		for _, m := range u.marks {
			last := m.to
			if m.sec == secState && last-m.line >= OwnerBodyLines && lv.window < Window {
				// fields declared across a class's methods: the first thing a budget cuts is the methods between them;
				// the type's head and each field's line stay
				last = 0
				for _, l := range append(m.fields, m.line) {
					shown[l] = true
				}
			}
			if m.sec == secState && len(m.uses) > 0 || m.initialised {
				last = max(last, declarationEnd(f.lines, m.line))
			}
			for x := m.line; x <= last; x++ {
				shown[x] = true
			}
		}
	}
	var lines []int
	for l := range shown {
		if l >= 1 && l <= len(f.lines) {
			lines = append(lines, l)
		}
	}
	slices.Sort(lines)
	for _, l := range marked {
		if l > len(f.lines) {
			fmt.Fprintf(b, "  line %d is past the file's end (%d lines)\n", l, len(f.lines))
		}
	}
	width := len(strconv.Itoa(max(to, 1)))
	changed := map[int]bool{}
	var removed []Removal
	if p.in.Changes != nil {
		for _, l := range p.in.Changes.Changed[u.file] {
			changed[l] = true
		}
		removed = p.in.Changes.Removed[u.file]
	}
	prev := 0
	for i, l := range lines {
		if i > 0 && l != prev+1 {
			fmt.Fprintf(b, "%s ⋮\n", strings.Repeat(" ", width+2))
		}
		prev = l
		mark1, mark2 := ' ', ' '
		if changed[l] {
			mark1 = '+'
		}
		if strong[l] {
			mark2 = '>'
		}
		fmt.Fprintf(b, "%c%c%*d │ %s\n", mark1, mark2, width, l, f.lines[l-1])
		for _, n := range byLine[l] {
			fmt.Fprintf(b, "%s   ◀ %s\n", strings.Repeat(" ", width+2), n)
		}
		for _, r := range removed {
			if r.After == l {
				writeRemoval(b, r, width)
			}
		}
	}
}

// declarationEnd is the last line of the declaration beginning at line: its initialiser goes on while a bracket it
// opens stays open, for as many lines as a body shown whole may have.
func declarationEnd(lines []string, line int) int {
	open := 0
	for l := line; l <= len(lines) && l < line+DefaultBodyLines; l++ {
		quote := rune(0)
		escaped := false
		for _, c := range lines[l-1] {
			switch {
			case escaped:
				escaped = false
			case quote != 0 && c == '\\' && quote != '`':
				escaped = true
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case c == '"' || c == '`' || c == '\'' && strings.Count(lines[l-1], "'")%2 == 0:
				quote = c
			case strings.ContainsRune("([{", c):
				open++
			case strings.ContainsRune(")]}", c):
				open--
			}
		}
		if open <= 0 {
			return l
		}
	}
	return line
}

// askedLineIn is the asked line when s holds it.
func (p *pack) askedLineIn(s *span) (int, bool) {
	f, l, ok := splitPlace(p.fc.glance.place)
	if !ok || !s.holds(f, l) {
		return 0, false
	}
	return l, true
}

// showChanged adds the pull request's changed lines of file within from..to to shown, each with window lines around
// it, those nearest near first, until the lines shown are as many as a whole body may have (BodyLines): the change is
// what a review asks about, and a function written whole by the change must not take the package's budget alone.
func (p *pack) showChanged(shown map[int]bool, file string, from, to, near, window int) {
	if p.in.Changes == nil {
		return
	}
	var lines []int
	for _, l := range p.in.Changes.Changed[file] {
		if l >= from && l <= to {
			lines = append(lines, l)
		}
	}
	slices.SortStableFunc(lines, func(a, b int) int {
		if near == 0 {
			return a - b
		}
		return max(a-near, near-a) - max(b-near, near-b)
	})
	for _, l := range lines {
		if len(shown) >= p.in.BodyLines {
			return
		}
		for x := l - window; x <= l+window; x++ {
			if x >= from && x <= to {
				shown[x] = true
			}
		}
	}
}

func writeRemoval(b *strings.Builder, r Removal, width int) {
	if len(r.Lines) == 0 {
		fmt.Fprintf(b, "- %s │ (lines removed here; their text was not given)\n", strings.Repeat(" ", width))
		return
	}
	for _, t := range r.Lines {
		fmt.Fprintf(b, "- %s │ %s\n", strings.Repeat(" ", width), t)
	}
}

func orNone(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	return strings.Join(s, ", ")
}

// witnessPlace is the place a verdict's witness step names: its last word, "file:line".
func witnessPlace(w string) (file string, line int, ok bool) {
	fields := strings.Fields(w)
	if len(fields) == 0 {
		return "", 0, false
	}
	return splitPlace(fields[len(fields)-1])
}

func (p *pack) writeVerdicts(b *strings.Builder) {
	if len(p.fc.verdicts) == 0 || slices.Contains(p.off, "verdicts") {
		return
	}
	b.WriteString("\n## Verdicts\n")
	for _, v := range p.fc.verdicts {
		result := v.result
		if result == "Unresolved" {
			result += " (not decided)"
		}
		fmt.Fprintf(b, "\n%s: %s\n", v.label, result)
		for i, w := range v.witness {
			file, line, ok := witnessPlace(w)
			if !ok {
				fmt.Fprintf(b, "  witness %d: %s\n", i+1, w)
				continue
			}
			if p.fc.glance.place == fmt.Sprintf("%s:%d", file, line) {
				fmt.Fprintf(b, "  witness %d: the asked line itself\n", i+1)
				continue
			}
			// "<name> (<how>) <place>": the name as a reader writes it, the place as the checkout names it, its line
			text := strings.TrimSpace(strings.TrimSuffix(w, fmt.Sprintf("%s:%d", file, line)))
			if name, rest, ok := strings.Cut(text, " "); ok {
				text = shortName(name) + " " + rest
			} else {
				text = shortName(text)
			}
			fmt.Fprintf(b, "  witness %d: %s %s │ %s\n", i+1, text, p.displayPlace(fmt.Sprintf("%s:%d", file, line)), p.lineText(file, line))
		}
		if len(v.witness) == 0 && v.result != "Unresolved" && !v.undecided {
			b.WriteString("  no witness path decided it\n")
		}
		for _, g := range p.groupGaps(v.gaps) {
			fmt.Fprintf(b, "  the graph stops: %s\n", g)
		}
		for _, a := range v.assumed {
			fmt.Fprintf(b, "  assumed: %s\n", a)
		}
	}
}

// writeLists states every list that is cut or incomplete, and how many are whole.
func (p *pack) writeLists(b *strings.Builder, lv level) {
	whole := 0
	var lines []string
	count := map[string]int{}
	for _, l := range p.fc.lists {
		if lv.dropped.has(l.sec) || p.offSecs.has(l.sec) {
			continue // its section is left out, named with the fields that give it
		}
		cut := l.hasRows && l.shown < l.total
		if !cut && l.complete && (l.total != 0 || !l.hasRows || !emptyNamed[lastField(l.path)]) {
			whole++
			continue
		}
		s := fmt.Sprintf("* %s: %d", rowIndex.ReplaceAllString(l.path, "[*]"), l.total)
		if l.total == 0 && l.complete {
			s = fmt.Sprintf("* %s: none, and the list is complete", rowIndex.ReplaceAllString(l.path, "[*]"))
		}
		if cut {
			s += fmt.Sprintf(", %d shown; the rest: rows(after:) on that list", l.shown)
		}
		if !l.complete {
			s += "; INCOMPLETE"
			if len(l.gaps) > 0 {
				s += ": " + strings.Join(p.groupGaps(l.gaps), "; ")
			}
		}
		if count[s] == 0 {
			lines = append(lines, s)
		}
		count[s]++
	}
	b.WriteString("\n## Lists\n")
	fmt.Fprintf(b, "%d other lists are whole and complete. Past an INCOMPLETE list's rows lies what the graph does not know, not nothing; its gaps say where it stops.\n", whole)
	for _, l := range lines {
		if n := count[l]; n > 1 {
			l += fmt.Sprintf(" (×%d: one per row of the list above it)", n)
		}
		b.WriteString(l + "\n")
	}
}

func dedupe(s []string) []string {
	var out []string
	seen := map[string]int{}
	for _, x := range s {
		if _, ok := seen[x]; ok {
			seen[x]++
			continue
		}
		seen[x] = 1
		out = append(out, x)
	}
	for i, x := range out {
		if n := seen[x]; n > 1 {
			out[i] = fmt.Sprintf("%s ×%d", x, n)
		}
	}
	return out
}

// lineNotes are each line's notes in the order the answer gives them, each once; notes of one key (merge) are one
// note listing their items.
func lineNotes(marks []*mark) map[int][]string {
	type acc struct {
		notes []string
		items map[string][]string
		at    map[string]int
	}
	by := map[int]*acc{}
	for _, m := range marks {
		a := by[m.line]
		if a == nil {
			a = &acc{items: map[string][]string{}, at: map[string]int{}}
			by[m.line] = a
		}
		for _, n := range m.notes {
			if key, item, ok := strings.Cut(n, mergeSep); ok {
				if _, seen := a.at[key]; !seen {
					a.at[key] = len(a.notes)
					a.notes = append(a.notes, key)
				}
				if item != "" && !slices.Contains(a.items[key], item) {
					a.items[key] = append(a.items[key], item)
				}
				continue
			}
			if !slices.Contains(a.notes, n) {
				a.notes = append(a.notes, n)
			}
		}
	}
	out := map[int][]string{}
	for l, a := range by {
		// a note another note of the line extends says nothing more
		a.notes = slices.DeleteFunc(a.notes, func(n string) bool {
			return slices.ContainsFunc(a.notes, func(o string) bool { return o != n && strings.HasPrefix(o, n) })
		})
		notes := make([]string, len(a.notes))
		for i, n := range a.notes {
			if items, ok := a.items[n]; ok && len(items) > 0 {
				if _, isKey := a.at[n]; isKey {
					n += ": " + strings.Join(items, ", ")
				}
			}
			notes[i] = n
		}
		out[l] = notes
	}
	return out
}

var rowIndex = regexp.MustCompile(`\[\d+\]`)

// writeGlance is the package's first block: the asked line as code, what it calls, and the conditions it runs under
// as code lines with the side each must take.
func (p *pack) writeGlance(b *strings.Builder) {
	g := p.fc.glance
	file, line, ok := splitPlace(g.place)
	if !ok {
		return
	}
	b.WriteString("\n## At a glance\n")
	fmt.Fprintf(b, "%s:%d │ %s\n", p.in.Checkout.Display(file), line, p.lineText(file, line))
	for _, c := range dedupe(g.calls) {
		fmt.Fprintf(b, "  ◀ %s\n", c)
	}
	if len(g.stmt) > 0 {
		fmt.Fprintf(b, "  ◀ the line holds no call; the calls of its statement within ±%d lines:\n", statementLines)
		for _, c := range g.stmt {
			fmt.Fprintf(b, "    %s\n", c)
		}
	}
	guards := slices.Clone(g.guards)
	var middleware []string
	guards = slices.DeleteFunc(guards, func(r guardRow) bool {
		if r.kind == "Middleware" {
			middleware = append(middleware, p.displayPlace(r.place))
			return true
		}
		return false
	})
	slices.SortStableFunc(guards, func(a, b guardRow) int {
		if a.dist != b.dist {
			return b.dist - a.dist // the outermost caller's first, as a request meets them
		}
		_, la, _ := splitPlace(a.place)
		_, lb, _ := splitPlace(b.place)
		return la - lb
	})
	if len(middleware) > 0 {
		fmt.Fprintf(b, "behind %d middleware of the route: %s\n", len(middleware), strings.Join(middleware, ", "))
	}
	write := func(title string, callers bool) {
		first := true
		for _, r := range guards {
			gf, gl, ok := splitPlace(r.place)
			if !ok || (r.decides != "") != callers {
				continue
			}
			if first {
				b.WriteString(title)
				first = false
			}
			sense := "must be " + r.when
			if callers {
				sense = fmt.Sprintf("%s, %d call(s) up", r.decides, r.dist)
			}
			fmt.Fprintf(b, "  %s:%d │ %s   ◀ %s\n", p.in.Checkout.Display(gf), gl, p.lineText(gf, gl), sense)
		}
	}
	write("runs only when:\n", false)
	write("conditions in its callers, each deciding only the calls it names:\n", true)
}

// displayPlace is a graph place as the checkout names it.
func (p *pack) displayPlace(place string) string {
	if f, l, ok := splitPlace(place); ok {
		return fmt.Sprintf("%s:%d", p.in.Checkout.Display(f), l)
	}
	return place
}

// lineText is one line of a file, trimmed, or why it is not shown.
func (p *pack) lineText(file string, line int) string {
	f := p.file(file)
	switch {
	case f.refused != "":
		return "(" + f.refused + ")"
	case line > len(f.lines):
		return "(past the file's end)"
	}
	return strings.TrimSpace(f.lines[line-1])
}

// groupGaps are a list's gaps by kind and reason, each with how many and the first place.
func (p *pack) groupGaps(gaps []string) []string {
	var keys []string
	count := map[string]int{}
	first := map[string]string{}
	for _, g := range gaps {
		k, at, _ := strings.Cut(g, " at ")
		if count[k] == 0 {
			keys = append(keys, k)
			first[k] = at
		}
		count[k]++
	}
	out := make([]string, len(keys))
	for i, k := range keys {
		switch {
		case count[k] > 1 && first[k] != "":
			out[i] = fmt.Sprintf("%s ×%d, first at %s", k, count[k], p.displayPlace(first[k]))
		case first[k] != "":
			out[i] = k + " at " + p.displayPlace(first[k])
		default:
			out[i] = fmt.Sprintf("%s ×%d", k, count[k])
		}
	}
	return out
}

// underOutside reports whether an answer path passes a callee the graph holds no declaration of (code outside the
// repository): every field of such a callee is refused alike, and the package names the callee once instead.
func (p *pack) underOutside(path []any) bool {
	for _, n := range p.root.along(path) {
		if n.typ == "Function" && n.field == "callee" && n.has("place") && n.str("place") == "" {
			return true
		}
	}
	return false
}

// displayText is a text the graph wrote (a refusal, a name) with its paths as the checkout names them: the checkout's
// prefix cut where a path starts.
func (p *pack) displayText(s string) string {
	pre := p.in.Checkout.Prefix
	if pre == "" {
		return s
	}
	return regexp.MustCompile(`(^|[\s("'=,:])`+regexp.QuoteMeta(pre)).ReplaceAllString(s, "$1")
}

// writeEnclosingType writes the declaration line of the type a method of the asked function belongs to, where the
// answer places that type (Function.types gives a method's receiver type): the class, struct or trait the method's
// code reads its fields and parameters from. The block a method is written in (a Rust impl with its bounds, a class
// body) has no place in the graph: only the type's own declaration is shown.
func (p *pack) writeEnclosingType(b *strings.Builder, s *span) {
	var best *typeDecl
	for i, t := range p.fc.types {
		if t.name != "" && strings.HasPrefix(s.name, t.name+".") && (best == nil || len(t.name) > len(best.name)) {
			best = &p.fc.types[i]
		}
	}
	if best == nil {
		return
	}
	fmt.Fprintf(b, "a method of type %s, declared at %s:%d │ %s\n", shortName(best.name), p.in.Checkout.Display(best.file), best.line,
		p.lineText(best.file, best.line))
}

// emptyNamed are the lists whose being complete and empty the package states (no caller, no test, no guard, no
// other writer): a fact a reader would otherwise have to assume.
var emptyNamed = map[string]bool{"callers": true, "testedBy": true, "guards": true, "writers": true, "readers": true}

// lastField is the last field name of an answer path ("owner.function.callers" → callers).
func lastField(path string) string {
	path = rowIndex.ReplaceAllString(path, "")
	return path[strings.LastIndex(path, ".")+1:]
}
