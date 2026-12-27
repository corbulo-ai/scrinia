package link

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/settingedit"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/shellrun"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// The settings commands change in files before a program reads them (model.SettingChanges).

// settingRow is a change of one setting of a file, or a change of the file that is not read. The rows before it are what the file held.
type settingRow struct {
	at         startPlace
	by         string
	does       model.SettingDoes
	file, from string
	key, was   string
	asks       bool // only where the file holds was
	part       model.SettingPart
	value      string
	is         model.DataValue
	after      *settingRow
	branch     *settingBranch
	gaps       []settingGap

	other bool   // only the sed of macOS and the BSDs reads the command so
	row   uint32 // its row of SettingChanges, once it has one
}

type settingGap struct {
	of model.SettingFact
	startGap
}

func (s *settingRow) gap(of model.SettingFact, why model.Reason, at startPlace, read string) {
	s.gaps = append(s.gaps, settingGap{of, startGap{why, at, read}})
}

// says reports rows that change the same setting of one file to the same.
func (s *settingRow) says(o *settingRow) bool {
	return s.does == o.does && s.file == o.file && s.key == o.key && s.part == o.part && s.asks == o.asks && s.was == o.was && s.value == o.value && s.is == o.is
}

// settingRead is a program that reads a file changed before.
type settingRead struct {
	at      startPlace
	program string
	last    *settingRow
	branch  *settingBranch
	gaps    []settingGap
}

// settingBranch is a condition commands stand under, below up. of and way say which of a script it is; nil for one a line has.
type settingBranch struct {
	up  *settingBranch
	of  *shellAnswer
	way int
}

// below reports that what stands under b stands under o too.
func (b *settingBranch) below(o *settingBranch) bool {
	for ; b != o; b = b.up {
		if b == nil {
			return false
		}
	}
	return true
}

// settingFile is what a file holds, as far as commands changed it.
type settingFile struct {
	last  *settingRow // nil: none did
	from  string
	spare bool // it is the copy a tool leaves of the file before it changes it
}

// there reports that something read before made the file, or may have, for a command that stands under branch b: a change made only where that
// command does not run says nothing.
func (f *settingFile) there(b *settingBranch) bool {
	for s := f.last; s != nil; s = s.after {
		if s.does == model.SettingDoesUnread || b.below(s.branch) {
			return true
		}
	}
	return f.from != ""
}

// settingCover is a command that may have changed any file at or below a path; "" for any file at all.
type settingCover struct {
	dir string
	at  startPlace
	by  string
	*settingBranch
	perhaps string
}

// settings is what the commands so far did to files of settings.
type settings struct {
	files    map[string]*settingFile
	covers   []settingCover
	programs map[string]bool // those that keep a home of settings files, met with a subcommand of it
	changed  []*settingRow   // of the command followed
	loaded   []*settingRead
	branch   *settingBranch // what the command stands under
	within   bool           // that is all that decides whether it runs
	prints   *settingOutput // the file its output goes to
}

type settingOutput struct {
	word catalog.CommandWord
	adds bool
}

// apart is a copy of s: what is done to the files of one the other does not see.
func (s *settings) apart() settings {
	c := *s
	c.files, c.covers, c.programs = make(map[string]*settingFile, len(s.files)), slices.Clone(s.covers), maps.Clone(s.programs)
	for p, f := range s.files {
		held := *f
		c.files[p] = &held
	}
	return c
}

// under has what follows stand under what decides whether c runs, until the function it gives back is called.
func (s *settings) under(c *buildstep.Command) func() {
	outer, within, prints := s.branch, s.within, s.prints
	if !within && c.Perhaps {
		s.branch = &settingBranch{up: outer}
	}
	s.within = false
	return func() { s.branch, s.within, s.prints = outer, within, prints }
}

// branch is the condition of way w of the script, below root.
func (x *shellAnswer) branch(w int, root *settingBranch) *settingBranch {
	if w == 0 {
		return root
	}
	if x.branches == nil {
		x.branches = map[int]*settingBranch{}
	}
	b := x.branches[w]
	if b == nil {
		b = &settingBranch{up: x.branch(x.Ways[w].Up, root), of: x, way: w}
		x.branches[w] = b
	}
	return b
}

// sides are the branches of one if that a and b stand in, the one where a holds the other's contrary; up is what both stand under.
func sides(a, b *settingBranch) (up *settingBranch, ok bool) {
	// Below its side each may stand under what the commands before it there did not end.
	side := func(s *settingBranch) *settingBranch {
		for s != nil && s.of != nil && s.of.Ways[s.way].Unless {
			s = s.up
		}
		return s
	}
	a, b = side(a), side(b)
	if a == nil || b == nil || a.of == nil || a.of != b.of || a.up != b.up {
		return nil, false
	}
	l, m := a.of.Ways[a.way].If, b.of.Ways[b.way].If
	return a.up, l.Cond == m.Cond && l.Not != m.Not
}

// homeless is the path that stands for the home a program takes where no word names one.
const homeless = "\x00"

// settingPath is the path word w names for a command in directory dir; ok is false where part of it is not known to be the same each time.
func settingPath(dir string, w catalog.CommandWord) (p string, ok bool) {
	if w.Made != 0 {
		return homeless + makesNames + "/" + strconv.Itoa(w.Made), true
	}
	if w.Text == "" || strings.Contains(w.Text, unsaid) || w.Withheld {
		return "", false
	}
	p = w.Text
	if p[0] != '$' && !path.IsAbs(p) { // a path that begins with a variable is taken to be whole
		if p = shellline.Join(dir, p); p == "" {
			p = path.Join(buildstep.UnsaidDir, w.Text)
		}
	}
	return path.Clean(p), true
}

// settingName is path p as an answer shows it.
func settingName(p string) string {
	if rest, is := strings.CutPrefix(p, homeless); is {
		_, rest, _ = strings.Cut(rest, "/")
		return rest
	}
	if rest, is := below(p, checkoutRoot); is && rest != "" {
		return rest
	}
	return p
}

// hold is what file p holds. One met first may have been changed by what ran before.
func (r *scripter) hold(p string) *settingFile {
	if f := r.set.files[p]; f != nil {
		return f
	}
	if r.set.files == nil {
		r.set.files = map[string]*settingFile{}
	}
	f := &settingFile{}
	r.set.files[p] = f
	if w := r.find(p, true); w.found && w.file {
		f.from = w.source
	}
	for _, c := range r.set.covers {
		if _, is := below(p, c.dir); is || c.dir == "" {
			r.unreadBy(p, f, c)
		}
	}
	return f
}

// unreadBy records that command c may have changed any setting of file p.
func (r *scripter) unreadBy(p string, f *settingFile, c settingCover) {
	if f.last != nil && f.last.does == model.SettingDoesUnread && c.below(f.last.branch) {
		return // the one before says so
	}
	s := &settingRow{at: c.at, by: c.by, does: model.SettingDoesUnread, file: settingName(p), from: f.from, after: f.last, branch: c.settingBranch, is: model.ValueNone}
	s.gap(model.SettingFactKey, model.ReasonUnexpandedMacro, c.at, "what "+cmp.Or(c.by, "this command")+" changes in this file: it is not read")
	if c.perhaps != "" {
		s.gap(model.SettingFactChange, model.ReasonUnexpandedMacro, c.at, c.perhaps)
	}
	f.last = s
	r.set.changed = append(r.set.changed, s)
}

// whether is why command c may not run, "" where it does.
func (r *scripter) whether(c *buildstep.Command) string {
	if !c.Perhaps {
		return ""
	}
	return "whether this command runs: " + r.decides(c)
}

// covers records that command c may change any file at or below path dir, "" for any at all.
func (r *scripter) covers(dir string, c *buildstep.Command, via []startPlace) {
	v := settingCover{dir: dir, at: r.place(via), by: programOf(c.Words), settingBranch: r.set.branch, perhaps: r.whether(c)}
	for _, p := range slices.Sorted(maps.Keys(r.set.files)) {
		if _, is := below(p, dir); is || dir == "" {
			r.unreadBy(p, r.set.files[p], v)
		}
	}
	if n := len(r.set.covers); n > 0 && r.set.covers[n-1].dir == dir && v.below(r.set.covers[n-1].settingBranch) {
		return
	}
	r.set.covers = append(r.set.covers, v)
}

// programOf is the program words run.
func programOf(words []catalog.CommandWord) string {
	if len(words) == 0 || !words[0].Exact {
		return ""
	}
	return path.Base(words[0].Text)
}

// edits follows command c as a call of a tool that changes settings. alone says that this is all it does.
func (r *scripter) edits(c *buildstep.Command, via []startPlace) (is, alone bool) {
	call, ok := catalog.ReadEdit(r.rules, c.Words)
	if !ok || r.put(call.Tool, c.Dir) != nil {
		return false, false
	}
	if call.Program {
		r.keepsHome(call.Tool)
	}
	place := func(w catalog.CommandWord) (string, bool) {
		if call.Home != "" {
			return homeless + call.Home + "/" + w.Text, true
		}
		return settingPath(c.Dir, w)
	}
	from, known := place(call.File)
	into, adds := call.Into, false
	if call.Into.Text == "" { // it prints what comes of it
		switch {
		case c.Prints > 0:
			into, adds = c.Into[c.Prints-1], c.Adds
		case r.set.prints != nil:
			into, adds = r.set.prints.word, r.set.prints.adds
		default:
			return true, false
		}
	}
	to, named := place(into)
	if settingedit.FormOf(into.Text) == settingedit.FormInvalid && settingedit.FormOf(call.File.Text) == settingedit.FormInvalid {
		if p, ok := place(into); ok && call.Read && call.Into.Text != "" && strings.ContainsRune(path.Base(p), '$') { // a variable names it, and the text is that of a setting
			r.hold(p)
			r.covers(p, c, via)
		}
		return true, false // else no file of settings
	}
	if !named {
		if call.Into.Text != "" { // else it is as any other output that goes to a file no word names
			r.covers("", c, via)
		}
		return true, false
	}
	if !known || adds || !call.Read || call.Into.Text == "" && from == to { // the shell empties a file before the tool reads it
		for _, w := range append([]catalog.CommandWord{into}, call.More...) {
			if p, ok := place(w); ok {
				r.hold(p)
				r.covers(p, c, via)
			} else {
				r.covers("", c, via)
			}
		}
		return true, false
	}
	more := []string{to}
	for _, w := range call.More {
		p, ok := place(w)
		if !ok {
			r.covers("", c, via)
			return true, false
		}
		more = append(more, p)
	}
	for _, to := range more {
		source := from
		if len(more) > 1 {
			source = to
		}
		held := *r.hold(source)
		held.spare = false
		if call.Copy != "" {
			r.set.files[to+call.Copy] = &settingFile{last: held.last, from: held.from, spare: true}
		}
		r.set.files[to] = &held
		for i := range call.Edits {
			r.change(&held, to, &call, &call.Edits[i], c, via)
		}
	}
	if call.Program || call.Into.Text == "" {
		return true, false
	}
	for _, p := range more {
		r.steps = append(r.steps, startStep{makes: !c.Perhaps, perhaps: c.Perhaps, open: true, key: p, at: r.at, via: via})
		if call.Copy != "" {
			r.steps = append(r.steps, startStep{makes: !c.Perhaps, perhaps: c.Perhaps, open: true, key: p + call.Copy, at: r.at, via: via})
		}
	}
	r.into(c, via)
	return true, true
}

// parts are how much of a setting's name a text states.
var parts = map[settingedit.Part]model.SettingPart{settingedit.Whole: model.SettingPartWhole, settingedit.Name: model.SettingPartName, settingedit.End: model.SettingPartEnd}

// change records change e that call makes of file p.
func (r *scripter) change(f *settingFile, p string, call *catalog.EditCall, e *settingedit.Edit, c *buildstep.Command, via []startPlace) {
	at := r.place(via)
	s := &settingRow{at: at, by: call.Tool, does: model.SettingDoesSets, file: settingName(p), from: f.from, key: e.Key, part: parts[e.Part], was: e.Was, asks: e.Asks,
		value: e.Value, is: model.ValueLiteral, after: f.last, branch: r.set.branch, other: call.Other}
	name := e.Key[strings.LastIndexByte(e.Key, '.')+1:]
	secret := func(text string) bool {
		return strings.Contains(text, withheld.Mark) || withheld.Value(name, text) != withheld.No && !loneVariable.MatchString(text)
	}
	if secret(s.was) {
		s.was = ""
		s.gap(model.SettingFactValue, model.ReasonConfiguration, at, "the value it asks for: it may be a key, which is not stored")
	}
	switch {
	case e.Removes:
		s.does, s.is = model.SettingDoesRemoves, model.ValueNone
	case e.Open != "":
		s.value, s.is = "", model.ValueOpen
		s.gap(model.SettingFactValue, model.ReasonUnexpandedMacro, at, "the value: "+e.Open)
	case secret(e.Value):
		s.value, s.is = "", model.ValueWithheld
	case shellline.Varies(e.Value):
		s.is = model.ValueOpen
		s.gap(model.SettingFactValue, model.ReasonUnexpandedMacro, at, r.lacks("the value", e.Value))
		if strings.Contains(e.Value, unsaid) {
			s.value = ""
		}
	}
	if e.Asks {
		s.gap(model.SettingFactValue, model.ReasonConfiguration, at, "whether the file held "+cmp.Or(s.was, "that")+": only then does "+call.Tool+" change it")
	}
	if call.Home != "" {
		s.gap(model.SettingFactFile, model.ReasonConfiguration, at, "which home "+call.Home+" takes: no word names one")
	}
	switch e.Part {
	case settingedit.Whole:
	case settingedit.Name:
		s.gap(model.SettingFactKey, model.ReasonConfiguration, at, "where "+e.Key+" stands in the file: each setting of that name is changed")
	case settingedit.End:
		s.gap(model.SettingFactKey, model.ReasonConfiguration, at, "which settings they are: each whose name ends in "+e.Key+" is changed, in any section")
	}
	if r.otherSide(f, s) {
		return
	}
	if why := r.whether(c); why != "" {
		s.gap(model.SettingFactChange, model.ReasonUnexpandedMacro, at, why)
	}
	if s.other {
		s.gap(model.SettingFactChange, model.ReasonConfiguration, at, "whether this is the sed of macOS or a BSD: another reads the word after -i as its script")
	}
	if !f.there(s.branch) {
		s.gap(model.SettingFactChange, model.ReasonConfiguration, at, "whether the file is there: nothing read before makes it, and "+call.Tool+" fails without it")
	}
	f.last = s
	r.set.changed = append(r.set.changed, s)
}

// otherSide has a row of the other branch of the same if that makes the same change stand for s too: one of the two is made.
func (r *scripter) otherSide(f *settingFile, s *settingRow) bool {
	for o := f.last; o != nil; o = o.after {
		up, ok := sides(o.branch, s.branch)
		if ok && o.says(s) {
			o.branch, o.other = up, false
			o.gaps = slices.DeleteFunc(o.gaps, func(g settingGap) bool { return g.of == model.SettingFactChange })
			if why := r.above(up); why != "" {
				o.gap(model.SettingFactChange, model.ReasonUnexpandedMacro, o.at, why)
			}
			return true
		}
		if o.key == s.key || o.branch == nil { // what is behind it may not go before it
			return false
		}
	}
	return false
}

// above is why what stands under b may not run, "" for nothing.
func (r *scripter) above(b *settingBranch) string {
	switch {
	case b == nil:
		return ""
	case b.of == nil:
		return "whether this command runs: the line has a shell decide it"
	}
	return "whether this command runs: " + cmp.Or(b.of.why(b.way), "a condition of the script decides it")
}

// carries follows command c, which puts files where others stood, by what does says, or changes those it names.
func (r *scripter) carries(c *buildstep.Command, does *catalog.Command, via []startPlace) {
	call, ok := catalog.ReadCarry(r.rules, c.Words)
	if !ok {
		for _, w := range does.Files {
			if to, ok := settingPath(c.Dir, catalog.CommandWord{Text: w.To}); ok && settingedit.FormOf(to) != settingedit.FormInvalid {
				r.covers(to, c, via)
			}
		}
		return
	}
	target, ok := settingPath(c.Dir, call.To)
	if !ok {
		return // what a name no word gives in full holds is asked by none
	}
	for _, w := range call.From {
		from, known := settingPath(c.Dir, w)
		to := target
		if len(call.From) > 1 || call.To.Text[len(call.To.Text)-1] == '/' || path.Ext(to) == "" && path.Ext(from) != "" && call.To.Made == 0 {
			to = path.Join(to, path.Base(from))
		}
		switch {
		case known && call.All && r.set.files[from] != nil:
			r.carry(from, to, call.Moves, c, via)
		case !known || !call.All || settingedit.FormOf(from) == settingedit.FormInvalid && path.Ext(from) == "": // a directory: what it holds goes with it
			r.covers(target, c, via)
		case settingedit.FormOf(from) == settingedit.FormInvalid && settingedit.FormOf(to) == settingedit.FormInvalid:
		default:
			r.carry(from, to, call.Moves, c, via)
		}
	}
}

// carry has file to hold what from does.
func (r *scripter) carry(from, to string, moves bool, c *buildstep.Command, via []startPlace) {
	source, was := r.hold(from), r.set.files[to]
	next := &settingFile{last: source.last, from: source.from}
	why := r.whether(c)
	if moves {
		for s := source.last; s != nil && s.file == settingName(from); s = s.after {
			s.file = settingName(to)
			switch {
			case s.does == model.SettingDoesUnread:
			case s.branch != r.set.branch:
				s.branch = r.set.branch
				if why != "" && !slices.ContainsFunc(s.gaps, func(g settingGap) bool { return g.of == model.SettingFactChange }) {
					s.gap(model.SettingFactChange, model.ReasonUnexpandedMacro, r.place(via), why)
				}
			case c.Regardless: // else what ran before it did not fail
				s.gap(model.SettingFactChange, model.ReasonConfiguration, r.place(via), "whether "+s.by+" could read the file: where it fails this puts an empty one there, and nothing asks")
			}
		}
		delete(r.set.files, from)
	}
	if why != "" && !leadsTo(source.last, was) {
		r.unreadBy(to, next, settingCover{at: r.place(via), by: programOf(c.Words), settingBranch: r.set.branch, perhaps: why})
	}
	r.set.files[to] = next
}

// leadsTo reports that the rows from s back lead to what the file was: what it held stays behind them.
func leadsTo(s *settingRow, was *settingFile) bool {
	if was == nil || was.last == nil {
		return was != nil
	}
	for ; s != nil; s = s.after {
		if s == was.last {
			return true
		}
	}
	return false
}

func (r *scripter) keepsHome(program string) {
	if r.set.programs == nil {
		r.set.programs = map[string]bool{}
	}
	r.set.programs[program] = true
}

// touches follows command c, which is not read as one of a tool that changes files: it reads those its words name, and may change them.
func (r *scripter) touches(c *buildstep.Command, via []startPlace) {
	if len(c.Words) == 0 {
		return
	}
	program := programOf(c.Words)
	node, is := catalog.ReadNode(c.Words)
	if is && !node.Opens {
		r.keepsHome(program)
	}
	opens := is && node.Opens
	var names []string
	add := func(w catalog.CommandWord) {
		for _, text := range strings.FieldsFunc(w.Text, func(r rune) bool { return r == '=' || r == ',' || r == ':' }) {
			if !strings.ContainsRune(text, '/') && text[0] != '$' && settingedit.FormOf(text) == settingedit.FormInvalid {
				continue // no path, or none of settings
			}
			if p, ok := settingPath(c.Dir, catalog.CommandWord{Text: text, Exact: w.Exact}); ok && p != "/" && p != "." && !slices.Contains(names, p) {
				names = append(names, p)
			}
		}
	}
	for _, w := range append(slices.Clip(c.Words[1:]), c.Sets...) {
		add(w)
	}
	if r.set.programs[program] && node.Home.Text == "" && !catalog.NamesHome(c.Words) {
		names = append(names, homeless+program)
	}
	if !r.set.programs[program] || !catalog.TendsHome(c.Words) {
		r.reads(c, names, node.Home.Text == "" && opens, via)
	}
	if opens {
		return
	}
	for _, p := range names {
		r.covers(p, c, via)
	}
}

// reads records the files at or below names, changed before, that the program of c reads. guess says that no word names its home.
func (r *scripter) reads(c *buildstep.Command, names []string, guess bool, via []startPlace) {
	program := programOf(c.Words)
	own := "/." + program + "/"
	if len(c.Words) > 1 && c.Words[1].Exact && !strings.ContainsAny(c.Words[1].Text, "-./=$") {
		program += " " + c.Words[1].Text
	}
	for _, p := range slices.Sorted(maps.Keys(r.set.files)) {
		f := r.set.files[p]
		named := slices.ContainsFunc(names, func(n string) bool { _, is := below(p, n); return is })
		if f.spare && !slices.Contains(names, p) {
			continue // no program reads it for that it lies beside the others
		}
		if !named && (!guess || !strings.Contains(p, own)) || !changed(f.last) {
			continue
		}
		d := &settingRead{at: r.place(via), program: program, last: f.last, branch: r.set.branch}
		if why := r.whether(c); why != "" {
			d.gaps = append(d.gaps, settingGap{model.SettingFactRead, startGap{model.ReasonUnexpandedMacro, d.at, why}})
		}
		if !named {
			d.gaps = append(d.gaps, settingGap{model.SettingFactRead, startGap{model.ReasonConfiguration, d.at, "whether it reads this file: no word names its home, and this is one of the usual name"}})
		}
		r.set.loaded = append(r.set.loaded, d)
	}
}

// changed reports that a change among the rows from s back is read.
func changed(s *settingRow) bool {
	for ; s != nil; s = s.after {
		if s.does != model.SettingDoesUnread {
			return true
		}
	}
	return false
}

// printing is where run i of the script prints to, nil where that is not one file.
func (x *shellAnswer) printing(i int) *settingOutput {
	at, _ := slices.BinarySearchFunc(x.Writes, i, func(w shellrun.Write, i int) int { return cmp.Compare(w.Runs, i) })
	for ; at < len(x.Writes) && x.Writes[at].Runs == i; at++ {
		if w := &x.Writes[at]; w.By == i+1 {
			return &settingOutput{word: x.word(w.Path, nil), adds: w.Adds}
		}
	}
	return nil
}

// settingRows are what the program at row scope of the file named by path, or the command at that row of the record's, changed and read.
type settingRows struct {
	path    model.StrIx
	scope   uint32
	changes []*settingRow
	reads   []*settingRead
}

// addSettings adds the rows of of to r. They are added once every command is followed: one that comes later may move the file to another name.
func (x *starter) addSettings(r *model.StartRecord, in *model.Interner, of settingRows) {
	p, scope := of.path, of.scope
	t, l, g := &r.Changes, &r.Loads, &r.Unsettled
	str := func(text string) model.StrIx {
		if text == "" {
			return model.NoStr
		}
		return in.Intern(text)
	}
	gaps := func(row uint32, all []settingGap) {
		for _, w := range all {
			g.Row, g.Of, g.Reason = append(g.Row, row), append(g.Of, w.of), append(g.Reason, w.why)
			g.At, g.Line, g.Read = append(g.At, in.Intern(w.at.path)), append(g.Line, w.at.line), append(g.Read, in.Intern(w.read))
		}
	}
	for _, c := range of.changes {
		c.row = uint32(len(t.Path))
		after := model.NoIndex
		if c.after != nil {
			after = c.after.row
		}
		t.Path, t.Scope, t.At, t.Line = append(t.Path, p), append(t.Scope, scope), append(t.At, in.Intern(c.at.path)), append(t.Line, c.at.line)
		t.By, t.Does, t.File, t.From = append(t.By, str(c.by)), append(t.Does, c.does), append(t.File, str(c.file)), append(t.From, str(c.from))
		t.Key, t.Part, t.Is = append(t.Key, str(c.key)), append(t.Part, c.part), append(t.Is, c.is)
		was, value := model.NoStr, str(c.value)
		if c.asks {
			was = in.Intern(c.was)
		}
		if c.is == model.ValueLiteral {
			value = in.Intern(c.value)
		}
		t.Was, t.Value, t.After, t.Branch = append(t.Was, was), append(t.Value, value), append(t.After, after), append(t.Branch, model.NoIndex)
		x.standing = append(x.standing, c.branch)
		gaps(c.row, c.gaps)
	}
	for _, d := range of.reads {
		row := uint32(len(l.Path))
		l.Path, l.Scope, l.At, l.Line = append(l.Path, p), append(l.Scope, scope), append(l.At, in.Intern(d.at.path)), append(l.Line, d.at.line)
		l.Program, l.Last, l.Branch = append(l.Program, str(d.program)), append(l.Last, d.last.row), append(l.Branch, model.NoIndex)
		x.reading = append(x.reading, d.branch)
		gaps(row, d.gaps)
	}
}

// branched gives the rows of changes and reads the conditions they stand under: of the tree of all conditions, those some row stands under.
func (x *starter) branched(r *model.StartRecord) {
	rows := map[*settingBranch]uint32{}
	used := map[*settingBranch]bool{}
	for _, b := range slices.Concat(x.standing, x.reading) {
		used[b] = true
	}
	row := func(b *settingBranch) uint32 {
		var above []*settingBranch // from b up to the first that has a row
		for ; b != nil; b = b.up {
			if _, has := rows[b]; has {
				break
			}
			if used[b] {
				above = append(above, b)
			}
		}
		up := model.NoIndex
		if b != nil {
			up = rows[b]
		}
		for _, b := range slices.Backward(above) {
			r.Branches.Up = append(r.Branches.Up, up)
			up = uint32(len(r.Branches.Up) - 1)
			rows[b] = up
		}
		return up
	}
	for i, b := range x.standing {
		r.Changes.Branch[i] = row(b)
	}
	for i, b := range x.reading {
		r.Loads.Branch[i] = row(b)
	}
}
