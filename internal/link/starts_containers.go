package link

import (
	"cmp"
	"context"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// The images commands build and the containers they start (model.ContainerCalls).

// startContainer is one container a command starts or enters, or one name of an image it builds.
type startContainer struct {
	at          startPlace
	does        model.ContainerDoes
	of          *startScope // the service or the build stage whose program it is
	image, name string
	runs        model.ContainerRuns
	needs       *startContainer // the one whose service needs it
	files       []containerFile
	sets        []containerSet
	gaps        []containerGap

	row uint32 // its row of ContainerCalls, once it has one
}

type containerFile struct {
	path string
	use  model.ContainerFileUse
}

type containerSet struct {
	name, value string
	is          model.DataValue
}

type containerGap struct {
	of model.ContainerFact
	startGap
}

// startContained is what a program starts: its functions, the chains it opens and talks to, and the containers it starts itself.
type startContained struct {
	found      []startFound
	gaps       []startGap
	chains     []*startChain
	containers []*startContainer
	changed    []*settingRow
	loaded     []*settingRead
}

// startImage is a build that gives an image a name: of stage of build file file, the last where none is stated, in directory dir, "" where
// that is not known.
type startImage struct {
	name, file, dir string
	store           string // of the tool that built it (catalog.ContainerForm.Store)
	stage           startWord
	at              startPlace
	perhaps         bool // it may not run
}

func (c *startContainer) gap(of model.ContainerFact, why model.Reason, at startPlace, read string) {
	if g := (containerGap{of, startGap{why, at, read}}); !slices.Contains(c.gaps, g) {
		c.gaps = append(c.gaps, g)
	}
}

// same reports calls that say the same at one place.
func (c *startContainer) same(o *startContainer) bool {
	return c.at == o.at && c.does == o.does && c.of == o.of && c.image == o.image && c.name == o.name && c.runs == o.runs &&
		(c.needs == o.needs || c.needs != nil && o.needs != nil && c.needs.same(o.needs)) &&
		slices.Equal(c.files, o.files) && slices.Equal(c.sets, o.sets) && slices.Equal(c.gaps, o.gaps)
}

// contain is what the program of scope sc starts, in the image that b builds where it is not nil.
func (x *starter) contain(ctx context.Context, sc *startScope, b *startImage) (*startContained, error) {
	if a := x.done[sc]; a != nil && b == nil {
		return a, nil
	}
	open, refused := sc.unplaced()
	if refused {
		a := &startContained{gaps: []startGap{*open}}
		if b == nil {
			x.done[sc] = a
		}
		return a, nil
	}
	of, starts, changed, loaded := x.of, x.starts, x.changed, x.loaded
	defer func() { x.of, x.starts, x.changed, x.loaded = of, starts, changed, loaded }()
	x.of, x.starts, x.changed, x.loaded = nil, nil, nil, nil
	defer x.files.follows(sc.path, sc.row)()
	a := &startContained{}
	var err error
	if b != nil {
		a.found, a.gaps, err = x.imaged(ctx, b, sc)
	} else {
		a.found, a.gaps, err = x.program(ctx, sc)
	}
	if err != nil {
		return nil, err
	}
	if open != nil {
		a.gaps = append(slices.Clip(a.gaps), *open)
	}
	a.found, a.gaps, a.chains, a.containers = slices.Clip(a.found), slices.Clip(a.gaps), x.of, x.starts
	a.changed, a.loaded = x.changed, x.loaded
	if b == nil {
		x.done[sc] = a
	}
	return a, nil
}

// containing is contain for the length of one run: what a scripter whose commands start containers asks.
func (x *starter) containing(ctx context.Context) func(*startScope, *startImage) (*startContained, error) {
	return func(sc *startScope, b *startImage) (*startContained, error) { return x.contain(ctx, sc, b) }
}

// The parts a name of an image has where it does not state them (docs.docker.com/reference/cli/docker/image/tag).
const (
	imageHost, imageOwner = "docker.io/", "library/"
	imageTag              = ":latest"
)

// imageName is the name of image text in full, "" for one named by what it holds.
func imageName(text string) string {
	if strings.ContainsRune(text, '@') || text == "" {
		return ""
	}
	text = strings.TrimPrefix(strings.TrimPrefix(text, imageHost), imageOwner)
	if !strings.ContainsRune(path.Base(text), ':') {
		text += imageTag
	}
	return text
}

// tag records that build b gives an image its name, once for each place.
func (x *starter) tag(b *startImage) {
	if b.name != "" && !slices.ContainsFunc(x.tagged[b.name], func(o *startImage) bool { return *o == *b }) {
		x.tagged[b.name] = append(x.tagged[b.name], b)
	}
}

// imageOf is the one build of the repository that gives image its name, with what is not known of that; nil where there is none, or several,
// or where a step of a workflow gives it, which gaps then name. name is its name in full, stores
// that of the tool that asks, none for a file, which several may read: what a tool built in a store of its own under a name of no owner, another finds
// nowhere.
func (x *starter) imageOf(image startWord, name string, stores ...string) (b *startImage, gaps []startGap) {
	by := x.tagged[name]
	if len(stores) > 0 && !strings.ContainsRune(name, '/') {
		by = slices.DeleteFunc(slices.Clone(by), func(o *startImage) bool { return !slices.Contains(stores, o.store) })
	}
	if len(by) == 0 {
		if name != "" {
			x.wanted[name] = true
		}
		return nil, x.byStep(image.text, name)
	}
	if slices.ContainsFunc(by, func(o *startImage) bool { return o.file != by[0].file || o.stage.text != by[0].stage.text }) {
		for _, o := range by {
			gaps = append(gaps, startGap{model.ReasonConfiguration, o.at, "which image " + image.text + " is: this build gives one the name, and another does too"})
		}
		return nil, gaps
	}
	b = by[0]
	if slices.ContainsFunc(by, func(o *startImage) bool { return o.dir != b.dir }) {
		b = &startImage{name: b.name, file: b.file, stage: b.stage, at: b.at}
	}
	return b, []startGap{{model.ReasonConfiguration, b.at, "whether " + image.text + " is the image built here: nothing says that this build ran before, or that no other image of the name is pulled"}}
}

// buildsOf are the builds of the repository that give an image the name, where they build several: one for each build file and stage, in the
// order of their places.
func (x *starter) buildsOf(name string) []*startImage {
	var out []*startImage
	for _, b := range x.tagged[name] {
		at := slices.IndexFunc(out, func(o *startImage) bool { return o.file == b.file && o.stage.text == b.stage.text })
		switch {
		case at < 0:
			out = append(out, b)
		case out[at].dir != b.dir: // the directory is one of several
			o := *out[at]
			o.dir = ""
			out[at] = &o
		}
	}
	if len(out) < 2 {
		return nil
	}
	slices.SortStableFunc(out, func(a, b *startImage) int {
		return cmp.Or(cmp.Compare(a.at.path, b.at.path), cmp.Compare(a.at.line, b.at.line))
	})
	return out
}

// eitherImage is what the command of scope sc starts in the image of each of the builds bs, one of which it runs in: the way of each function
// begins at the build it is in the image of. A function both images start is given for each.
func (x *starter) eitherImage(ctx context.Context, bs []*startImage, sc *startScope) (found []startFound, gaps []startGap, err error) {
	var of []*startChain
	var starts []*startContainer
	var changed []*settingRow
	var loaded []*settingRead
	for _, b := range bs {
		x.of, x.starts, x.changed, x.loaded = nil, nil, nil, nil
		fs, gs, err := x.imaged(ctx, b, sc)
		if err != nil {
			return nil, nil, err
		}
		for _, f := range fs {
			f.places = append([]startPlace{b.at}, f.places...)
			found = append(found, f)
		}
		gaps = append(gaps, gs...)
		of, starts, changed, loaded = append(of, x.of...), append(starts, x.starts...), append(changed, x.changed...), append(loaded, x.loaded...)
	}
	x.of, x.starts, x.changed, x.loaded = of, starts, changed, loaded
	return found, distinctGaps(gaps), nil
}

// stageOf is the stage of build file file that stage names, the last where it names none: -1 where there is none.
func (x *startFiles) stageOf(file string, stage startWord) int {
	stages := x.stages[file]
	if stage.text == "" {
		return len(stages) - 1
	}
	return slices.IndexFunc(stages, func(s *startScope) bool { return stage.exact && strings.EqualFold(s.name, stage.text) })
}

// imaged is what the command of scope sc starts in the image b builds.
func (x *starter) imaged(ctx context.Context, b *startImage, sc *startScope) ([]startFound, []startGap, error) {
	si := x.files.stageOf(b.file, b.stage)
	switch {
	case si < 0:
		return nil, []startGap{{model.ReasonConfiguration, b.at, "the stage " + b.stage.text + " of " + b.file + ": the index holds none"}}, nil
	case b.dir == "":
		return x.nearest(ctx, b.file, si, sc)
	}
	return x.start(ctx, x.follower(b.file, b.dir), si, sc)
}

// filled are the variables of a word, and the directory a command runs in, as a command prints it.
var filled = regexp.MustCompile(`\$\$|\$\((?:pwd)\)|\$(\w+)|\$\{(\w+)(?:(:?)([-?+])([^}]*))?\}`)

// What a form of a variable gives beside the value: the other text where the variable is set, or where it is not.
const otherWhereSet, otherWhereNot = "+", "-"

// printed begins what a command prints, in a text.
const printed = "$("

// fill is text with the values value gives its variables. known is false where one has none, and stands there as it was; by names those that
// have only the value the text has for where they are not set.
// A variable that is set to a value that is not known has neither.
func fill(text, dir string, value func(name string) (string, bool)) (out string, by []string, known bool) {
	known = true
	out = filled.ReplaceAllStringFunc(text, func(v string) string {
		m := filled.FindStringSubmatch(v)
		name, emptyToo, form, other := m[1]+m[2], m[3] != "", m[4], m[5]
		if v == "$$" {
			return "$"
		}
		if name == "" || name == "PWD" {
			known = known && dir != ""
			if dir == "" {
				return v
			}
			return dir
		}
		x, set := value(name)
		if set && v != unsaid && !shellline.Varies(x) && (x != "" || !emptyToo) && form != otherWhereSet {
			return x
		}
		if form == otherWhereNot && !shellline.Varies(other) && (!set || !shellline.Varies(x)) {
			by = append(by, name)
			return other
		}
		known = false
		return v
	})
	return out, by, known && !strings.Contains(out, printed) && !strings.ContainsRune(out, '`')
}

// containerCall is one call being followed.
type containerCall struct {
	*scripter
	*catalog.ContainerCall
	c      *buildstep.Command
	at     startPlace
	via    []startPlace
	made   []*startContainer
	uses   []containerFile   // the files read for all it makes
	open   []containerGap    // what is not known of all of them
	values map[string]string // those of the variables the files of services name
	valued string            // the file they are from
}

// container follows command c as a call of a tool that builds images or starts containers.
func (r *scripter) container(c *buildstep.Command, via []startPlace) bool {
	call, ok := catalog.ReadContainer(r.rules, c.Words)
	if !ok || r.put(call.Tool, c.Dir) != nil {
		return false
	}
	if r.contained == nil {
		r.apart = r.apart || call.Tells()
		return false
	}
	outer := r.env
	r.env = envWith(r.env, c.Sets)
	defer func() { r.env = outer }()
	x := &containerCall{scripter: r, ContainerCall: &call, c: c, at: r.place(via), via: via}
	switch {
	case call.Task == nil:
		x.unread(model.ContainerDoesUnknown, "what it does")
	case call.Task.Names:
		x.renames()
	case call.Task.Does == model.ContainerDoesInvalid:
		if call.Task.Ends {
			for _, s := range r.served {
				if s.inside != nil && s.stopped == nil {
					s.stopped = &x.at
				}
			}
		}
	case call.Unread != "":
		x.unread(call.Task.Does, "what it is of")
	case call.Form.Services != nil:
		x.services()
	case call.Task.Does == model.ContainerDoesBuilds:
		x.builds()
	case call.Task.Does == model.ContainerDoesEnters:
		x.enters()
	default:
		x.starts()
	}
	x.finish()
	r.into(c, via)
	return true
}

// unread adds the row of a call of which a word is not read.
func (x *containerCall) unread(does model.ContainerDoes, what string) {
	n := x.add(&startContainer{does: does})
	fact := model.ContainerFactProgram
	if does == model.ContainerDoesUnknown {
		fact = model.ContainerFactDoes
	}
	word := x.Unread
	switch {
	case word == "":
		n.gap(fact, model.ReasonConfiguration, x.at, what+": the call names none")
	case shellline.Varies(word):
		n.gap(fact, model.ReasonUnexpandedMacro, x.at, x.lacks(what, word))
	default:
		word, _, _ = strings.Cut(word, "=")
		n.gap(fact, model.ReasonNotBuilt, x.at, what+": no rule reads "+word+" of "+x.Tool)
	}
	x.anything(x.via)
}

func (x *containerCall) add(n *startContainer) *startContainer {
	n.at = x.at
	x.made = append(x.made, n)
	return n
}

// finish gives the containers of the call to the command, with what is not known of what they start.
func (x *containerCall) finish() {
	r := x.scripter
	same := map[*startContainer]*startContainer{} // of those that say what one there says, that one
	for _, n := range x.made {
		if o := same[n.needs]; o != nil {
			n.needs = o
		}
		n.files = append(slices.Clip(x.uses), n.files...)
		n.gaps = append(slices.Clip(n.gaps), x.open...)
		if n.does != model.ContainerDoesBuilds {
			for _, g := range n.gaps {
				if g.of != model.ContainerFactImage && g.of != model.ContainerFactName && g.of != model.ContainerFactVariables && !r.said[g.startGap] {
					r.add(g.startGap)
				}
			}
		}
		if x.c.Perhaps && !x.c.Starts {
			n.gap(model.ContainerFactCall, model.ReasonUnexpandedMacro, n.at, "whether this command runs: "+r.decides(x.c))
			if n.does != model.ContainerDoesBuilds {
				r.maybe(x.c, n.at)
			}
		}
		r.entered++
		if i := slices.IndexFunc(r.containers, n.same); i >= 0 {
			same[n] = r.containers[i]
			continue
		}
		r.containers = append(r.containers, n)
	}
}

// eitherContainer records that a condition decides which of the calls from the one at from on is made.
func (r *scripter) eitherContainer(from int) {
	for _, n := range r.containers[from:] {
		n.gap(model.ContainerFactCall, model.ReasonUnexpandedMacro, n.at, "whether the command has these words: a condition of the script decides it")
	}
}

// text is word w with the values of its variables.
func (x *containerCall) text(w catalog.CommandWord) (string, bool) {
	if w.Exact {
		return w.Text, true
	}
	out, _, known := fill(w.Text, x.c.Dir, func(name string) (string, bool) { v, ok := x.env[name]; return v, ok })
	return out, known && shellline.Varies(w.Text)
}

// path is the path of the checkout word w names, "" where it is not known, or none.
func (x *containerCall) path(w catalog.CommandWord) string {
	text, known := x.text(w)
	if !known || text == "" {
		return ""
	}
	rel, in := below(shellline.Join(x.c.Dir, text), checkoutRoot)
	switch {
	case !in:
		return ""
	case rel == "":
		return "."
	}
	return rel
}

// word is w for a scope of the container.
func (x *containerCall) word(w catalog.CommandWord) startWord {
	text, known := x.text(w)
	return startWord{text: text, exact: known, at: x.at}
}

// source is the source of path p of the checkout as the commands before leave it, "" where nothing is there.
func (x *containerCall) source(p string) (source string, doubts []startGap) {
	w := x.find(path.Join(checkoutRoot, p), false)
	if !w.found || !w.file {
		return "", w.doubts
	}
	return w.source, w.doubts
}

// builds follows a call that builds an image of a build file.
func (x *containerCall) builds() {
	b := &startImage{at: x.at, perhaps: x.c.Perhaps, store: x.Form.Store}
	n := &startContainer{does: model.ContainerDoesBuilds}
	dir := ""
	if len(x.Operands) > 0 {
		dir = x.path(x.Operands[len(x.Operands)-1])
	}
	b.dir = dir
	if f, given := x.Last(catalog.ContainerFlagFile); given {
		b.file = x.path(f)
	} else if dir != "" {
		for _, name := range x.Form.Builds {
			b.file = path.Join(dir, name)
			source, doubts := x.source(b.file)
			if source != "" {
				break
			}
			for _, d := range doubts {
				n.gap(model.ContainerFactProgram, d.why, d.at, d.read)
			}
		}
	}
	if s, given := x.Last(catalog.ContainerFlagStage); given {
		b.stage = x.word(s)
	}
	si := -1
	if b.file == "" {
		n.gap(model.ContainerFactProgram, model.ReasonUnexpandedMacro, x.at, "the build file: the call does not say a path of the checkout")
	} else {
		source, doubts := x.source(b.file)
		for _, d := range doubts {
			n.gap(model.ContainerFactProgram, d.why, d.at, d.read)
		}
		if b.file = source; source != "" {
			n.files = append(n.files, containerFile{source, model.ContainerFileUseBuild})
			si = x.files.stageOf(source, b.stage)
		}
		if si >= 0 {
			n.of = x.files.stages[source][si]
		} else {
			n.gap(model.ContainerFactProgram, model.ReasonConfiguration, x.at, "the stage built: the index holds no such stage of the build file named")
		}
	}
	for _, a := range x.All(catalog.ContainerFlagArgument) {
		n.sets = append(n.sets, x.set(a))
	}
	tags := x.All(catalog.ContainerFlagTag)
	if len(tags) == 0 {
		x.add(n)
		return
	}
	for _, t := range tags {
		one := *n
		one.gaps = slices.Clip(n.gaps)
		text, known := x.text(t)
		if one.image = said(text); !known {
			one.gap(model.ContainerFactImage, model.ReasonUnexpandedMacro, x.at, x.lacks("the image's name", t.Text))
		}
		x.add(&one)
		if known && si >= 0 {
			img := *b
			img.name = x.named(text)
			x.names(&img)
		}
	}
}

// names records that image b has its name from here on.
func (x *containerCall) names(b *startImage) {
	x.images = append(x.images, b)
	x.host.tags = append(x.host.tags, b)
}

// named is the name in full of the image text names to the tool.
func (x *containerCall) named(text string) string {
	return imageName(strings.TrimPrefix(text, x.Form.Local))
}

// renames follows a call that gives an image another name: one built here is then known by both.
func (x *containerCall) renames() {
	if len(x.Operands) != 2 || x.Unread != "" {
		return
	}
	from, to := x.word(x.Operands[0]), x.word(x.Operands[1])
	if !from.exact || !to.exact {
		return // the name another asks for is then one no build gives, which it says
	}
	b := x.builtBefore(from.text)
	if b == nil {
		b, _ = x.host.imageOf(from, x.named(from.text), x.Form.Store)
	}
	if b != nil {
		img := *b
		img.name, img.at, img.perhaps = x.named(to.text), x.at, b.perhaps || x.c.Perhaps
		x.names(&img)
	}
}

// builtBefore is the image of the name that a command of this run built, of the tool's own store, nil where none did.
func (x *containerCall) builtBefore(text string) *startImage {
	name := x.named(text)
	for _, b := range slices.Backward(x.images) {
		if b.name == name && name != "" && b.store == x.Form.Store {
			return b
		}
	}
	return nil
}

// set is a variable the call gives, NAME=value or a name alone for the caller's own.
func (x *containerCall) set(w catalog.CommandWord) containerSet {
	name, value, stated := strings.Cut(w.Text, "=")
	if !stated {
		return containerSet{name: name, is: model.ValueNone}
	}
	text, known := x.text(catalog.CommandWord{Text: value, Exact: w.Exact, One: true})
	switch {
	case withheld.Value(name, value) != withheld.No || withheld.Value(name, text) != withheld.No || w.Withheld:
		if loneVariable.MatchString(value) && value != unsaid && !w.Exact {
			return containerSet{name, value, model.ValueOpen} // the name of a variable is no key
		}
		return containerSet{name: name, is: model.ValueWithheld}
	case known:
		return containerSet{name, text, model.ValueLiteral}
	case loneVariable.MatchString(value) && value != unsaid:
		return containerSet{name, value, model.ValueOpen}
	}
	return containerSet{name: name, is: model.ValueOpen}
}

// said is text, a name or an image, as far as a row shows it: nothing of one of which a part is not even a variable's name.
func said(text string) string {
	if strings.Contains(text, unsaid) {
		return ""
	}
	return shown(text)
}

// called is the name w gives container n.
func (x *containerCall) called(n *startContainer, w catalog.CommandWord) string {
	text, _ := x.text(w)
	if text = said(text); text == "" {
		n.gap(model.ContainerFactName, model.ReasonUnexpandedMacro, x.at, x.lacks("the container's name", w.Text))
	}
	return text
}

// enters follows a call that runs a command in a container that runs.
func (x *containerCall) enters() {
	n := &startContainer{does: model.ContainerDoesEnters, runs: model.ContainerRunsCommand}
	if len(x.Operands) == 0 {
		x.unread(model.ContainerDoesEnters, "which container it is")
		return
	}
	n.name = x.called(n, x.Operands[0])
	for _, o := range slices.Backward(x.running) {
		if o.name == n.name && n.name != "" {
			n.of, n.image = o.of, o.image
			break
		}
	}
	switch {
	case n.of != nil:
	case n.name == "":
		n.gap(model.ContainerFactProgram, model.ReasonUnexpandedMacro, x.at, x.lacks("which container it is", x.Operands[0].Text))
	default:
		n.gap(model.ContainerFactProgram, model.ReasonConfiguration, x.at, "which container "+n.name+" is: no command before it that is read here starts one of the name")
	}
	x.given(n, nil)
	x.within(x.add(n))
}

// within records of a command run in a container that what the container holds by then is not known.
func (x *containerCall) within(n *startContainer) {
	n.gap(model.ContainerFactRuns, model.ReasonNotBuilt, x.at, "what the command starts: what the container holds while it runs is not followed")
}

// given puts the variables the call sets into n, and into scope sc where it has one.
func (x *containerCall) given(n *startContainer, sc *startScope) {
	for _, f := range x.All(catalog.ContainerFlagSetsFile) {
		p := x.path(f)
		if sc != nil {
			sc.imports = append(slices.Clip(sc.imports), startImport{name: x.from(sc, p), at: x.at})
		}
		if p == "" {
			n.gap(model.ContainerFactVariables, model.ReasonOutsideCode, x.at, "the variables of a file that is no path of the checkout")
			continue
		}
		x.variables(n, p, x.at)
	}
	for _, w := range x.All(catalog.ContainerFlagSets) {
		s := x.set(w)
		n.sets = append(n.sets, s)
		if sc == nil {
			continue
		}
		value := unsaid
		if _, v, stated := strings.Cut(w.Text, "="); stated {
			if text, known := x.text(catalog.CommandWord{Text: v, Exact: w.Exact, One: true}); known {
				value = text
			}
		} else if v := x.env[s.name]; v != "" && !shellline.Varies(v) {
			value = v
		}
		sc.sets(s.name, value)
	}
}

// variables adds the file of variables p, stated at at, to those read for n.
func (x *containerCall) variables(n *startContainer, p string, at startPlace) {
	n.files = append(n.files, containerFile{p, model.ContainerFileUseVariables})
	if source, _ := x.source(p); source == "" {
		n.gap(model.ContainerFactVariables, model.ReasonGeneratedCodeAbsent, at, "the variables of "+p+": the checkout does not hold it")
	}
}

// from is path p of the checkout as scope sc states one, "" for none.
func (x *containerCall) from(sc *startScope, p string) string {
	if p == "" {
		return ""
	}
	up := strings.Repeat("../", strings.Count(path.Clean(sc.dir()), "/")+1)
	if sc.dir() == "." {
		up = "./"
	}
	return up + p
}

// overlay puts what the flags of the call state over scope sc, that of a container it starts.
func (x *containerCall) overlay(n *startContainer, sc *startScope) {
	sc.env, sc.said = maps.Clone(sc.env), maps.Clone(sc.said)
	x.given(n, sc)
	if d, is := x.Last(catalog.ContainerFlagDirectory); is {
		sc.said[model.KeyRunDirectory] = x.word(d)
	}
	mounts := startMounts{items: slices.Clone(sc.mounts.items), by: maps.Clone(sc.mounts.by)}
	for i, w := range x.All(catalog.ContainerFlagMount) {
		t := x.word(w)
		if at := strings.LastIndex(t.text, ":/"); at > 0 {
			if p := x.path(catalog.CommandWord{Text: t.text[:at], Exact: t.exact}); p != "" && (t.text[0] == '.' || t.text[0] == '/') {
				t.text = x.from(sc, p) + t.text[at:]
			}
		}
		mounts.add("given["+strconv.Itoa(i)+"]", t)
	}
	for i, w := range x.All(catalog.ContainerFlagMountParts) {
		key := "parts[" + strconv.Itoa(i) + "]."
		t := x.word(w)
		for part := range strings.SplitSeq(t.text, ",") {
			name, value, _ := strings.Cut(part, "=")
			v := startWord{text: value, exact: t.exact || !shellline.Varies(value), at: x.at}
			switch name {
			case "type":
				mounts.add(key+"type", v)
			case "source", "src":
				if p := x.path(catalog.CommandWord{Text: value, Exact: v.exact}); p != "" && path.IsAbs(value) {
					v.text = x.from(sc, p)
				}
				mounts.add(key+"source", v)
			case "target", "dst", "destination":
				mounts.add(key+"target", v)
			}
		}
	}
	for i, w := range x.All(catalog.ContainerFlagEmpty) {
		mounts.add("tmpfs["+strconv.Itoa(i)+"]", x.word(w))
	}
	sc.mounts = mounts
	ports := startPorts{items: slices.Clone(sc.ports.items), by: maps.Clone(sc.ports.by)}
	for i, w := range x.All(catalog.ContainerFlagPort) {
		ports.add("given["+strconv.Itoa(i)+"]", x.word(w))
	}
	sc.ports = ports
	x.replaces(n, sc)
}

// replaces puts the words of the call in place of the command of scope sc, and what it says takes the entrypoint's place there.
func (x *containerCall) replaces(n *startContainer, sc *startScope) {
	words := startCommand{stated: true, list: true, at: x.at}
	for _, w := range x.Operands[1:] {
		words.words = append(words.words, x.word(w))
	}
	n.runs = model.ContainerRunsOwn
	if len(words.words) > 0 {
		sc.command, n.runs = words, model.ContainerRunsCommand
	}
	e, is := x.Last(catalog.ContainerFlagEntrypoint)
	if !is {
		return
	}
	n.runs = model.ContainerRunsEntrypoint
	entry := startCommand{stated: true, list: true, at: x.at, words: []startWord{x.word(e)}}
	if x.Form.Services != nil && entry.words[0].exact { // it splits the text as a shell does
		entry = startCommand{}
		entry.add("", x.word(e))
	}
	if len(words.words) == 0 {
		sc.command = startCommand{} // the image's is not given to it, nor the service's
	}
	if e.Exact && e.Text == "" { // none: the words are the program
		entry, sc.command = words, startCommand{}
	}
	sc.entry = entry
}

// starts follows a call that starts a container of an image.
func (x *containerCall) starts() {
	if len(x.Operands) == 0 {
		x.unread(model.ContainerDoesStarts, "which image it is")
		return
	}
	n := x.add(&startContainer{does: model.ContainerDoesStarts})
	sc := &startScope{path: x.at.path, kind: model.DataScopeContainer, at: x.at, said: map[model.KeyRole]startWord{}, home: ".", docker: x.Form.Store == ""}
	image := x.word(x.Operands[0])
	sc.said[model.KeyRunImage] = image
	n.image = said(image.text)
	if w, is := x.Last(catalog.ContainerFlagName); is {
		n.name = x.called(n, w)
		x.running = append(x.running, n)
	}
	x.overlay(n, sc)
	if !image.exact {
		n.gap(model.ContainerFactImage, model.ReasonUnexpandedMacro, x.at, x.lacks("the image", image.text))
	}
	network, _ := x.Last(catalog.ContainerFlagNetwork)
	x.runs(n, sc, network.Exact && network.Text == machineNetwork, true)
}

// imageFor is the build whose image container n runs, that of a command of the same run first. foreign says that none read here is known to be.
func (x *containerCall) imageFor(n *startContainer, image startWord) (b *startImage, foreign bool) {
	if b = x.builtBefore(image.text); b != nil {
		if b.perhaps {
			n.gap(model.ContainerFactProgram, model.ReasonUnexpandedMacro, b.at, "whether "+image.text+" is the image built here: this build may not run")
		}
		return b, false
	}
	b, gaps := x.host.imageOf(image, x.named(image.text), x.Form.Store)
	for _, g := range gaps {
		n.gap(model.ContainerFactProgram, g.why, g.at, g.read)
	}
	if len(gaps) == 0 {
		n.gap(model.ContainerFactProgram, model.ReasonOutsideCode, image.at, "what the image "+image.text+" holds: no build read here gives one the name")
	}
	return b, b == nil
}

// machineNetwork is the network of the machine itself (docs.docker.com/engine/network/drivers/host).
const machineNetwork = "host"

// runs follows the program of container n, stated by scope sc. inside says that it is on the machine's own network, own that its chains are
// the call's, and not those of a service that has rows of its own.
func (x *containerCall) runs(n *startContainer, sc *startScope, inside, own bool) {
	image, stated := sc.said[model.KeyRunImage]
	var b *startImage
	foreign := false
	switch {
	case built(sc):
	case !stated:
		foreign = true
		n.gap(model.ContainerFactImage, model.ReasonConfiguration, sc.at, "the image: the files read state none")
		n.gap(model.ContainerFactProgram, model.ReasonConfiguration, sc.at, "the program: the files read state no image")
	case !image.exact:
		foreign = true
		n.gap(model.ContainerFactProgram, model.ReasonUnexpandedMacro, image.at, x.lacks("which image it is of", image.text))
	default:
		b, foreign = x.imageFor(n, image)
	}
	if b != nil && n.of != nil {
		n.files = append(n.files, containerFile{b.file, model.ContainerFileUseBuild})
	} else if b != nil {
		if si := x.files.stageOf(b.file, b.stage); si >= 0 {
			n.of = x.files.stages[b.file][si]
		}
	}
	if open, _ := sc.unplaced(); open != nil {
		n.gap(model.ContainerFactProgram, open.why, open.at, open.read)
	}
	if len(sc.mounts.items) > 0 {
		defer x.anything(x.via) // the program may write what is mounted
	}
	a, err := x.contained(sc, b)
	if err != nil {
		x.failed = err
		return
	}
	if foreign { // n says it
		a = &startContained{chains: a.chains}
	}
	x.loads = append(x.loads, startLoad{way: startWay{source: sc.path + " " + sc.name + n.image}, via: x.via, contained: a})
	if own {
		for _, c := range a.chains { // scripter.met would have what follows reach them where they answer within the container
			x.calls++
			if x.c.Perhaps && !x.c.Starts {
				c.gap(model.ChainFactCall, model.ReasonUnexpandedMacro, "whether this command runs: "+x.decides(x.c))
			}
			if !slices.ContainsFunc(x.chains, c.same) {
				x.chains = append(x.chains, c)
			}
		}
	}
	if len(x.All(catalog.ContainerFlagDetached)) == 0 && !x.c.Beside && !x.beside {
		return // what follows waits for its end
	}
	for _, c := range a.chains {
		x.publishes(c, &sc.ports, inside, func(text string) (string, bool) {
			out, _, known := fill(text, "", x.inserted)
			return out, known
		}, x.fileOf)
	}
}

// lacks is scripter.lacks, which names the file beside the files of services too, where that sets the variable.
func (x *containerCall) lacks(what, text string) string {
	return lacksOf(what, text, x.fileOf)
}

// fileOf is the file that gives variable name of a file of services a value the index does not hold, "" for none: one the command runs with, then the
// one beside the files of services.
func (x *containerCall) fileOf(name string) string {
	if v, own := x.env[name]; own {
		return x.keptIn(name, v)
	}
	if shellline.Varies(x.values[name]) {
		return x.valued
	}
	return ""
}

// inserted is the value of a variable named in a file of services: the command's own, then that of the file beside them.
func (x *containerCall) inserted(name string) (string, bool) {
	if v, ok := x.env[name]; ok {
		return v, true
	}
	v, ok := x.values[name]
	return v, ok
}

// addContainers adds to r the containers cs, of the program at row scope of the file named by p, or of the command at that row of r's
// commands, where p is NoStr.
func addContainers(r *model.StartRecord, in *model.Interner, p model.StrIx, scope uint32, cs []*startContainer) {
	t, f, s, g := &r.Containers, &r.Reads, &r.Sets, &r.Unread
	str := func(text string) model.StrIx {
		if text == "" {
			return model.NoStr
		}
		return in.Intern(text)
	}
	for _, c := range cs {
		c.row = uint32(len(t.Path))
		file, row, needs := model.NoStr, model.NoIndex, model.NoIndex
		if c.of != nil {
			file, row = in.Intern(c.of.path), c.of.row
		}
		if c.needs != nil {
			needs = c.needs.row // it stands before those its service needs
		}
		t.Path, t.Scope, t.At, t.Line = append(t.Path, p), append(t.Scope, scope), append(t.At, in.Intern(c.at.path)), append(t.Line, c.at.line)
		t.Does, t.OfFile, t.OfScope = append(t.Does, c.does), append(t.OfFile, file), append(t.OfScope, row)
		t.Image, t.Name, t.Runs, t.For = append(t.Image, str(c.image)), append(t.Name, str(c.name)), append(t.Runs, c.runs), append(t.For, needs)
		for _, x := range c.files {
			f.Call, f.Path, f.Use = append(f.Call, c.row), append(f.Path, in.Intern(x.path)), append(f.Use, x.use)
		}
		for _, x := range c.sets {
			value := model.NoStr
			if x.is == model.ValueLiteral || x.value != "" {
				value = in.Intern(x.value)
			}
			s.Call, s.Name, s.Value, s.Is = append(s.Call, c.row), append(s.Name, in.Intern(x.name)), append(s.Value, value), append(s.Is, x.is)
		}
		for _, w := range c.gaps {
			g.Call, g.Of, g.Reason = append(g.Call, c.row), append(g.Of, w.of), append(g.Reason, w.why)
			g.At, g.Line, g.Read = append(g.At, in.Intern(w.at.path)), append(g.Line, w.at.line), append(g.Read, in.Intern(w.read))
		}
	}
}
