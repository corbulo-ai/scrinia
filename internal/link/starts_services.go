package link

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// The services of files that a command starts (items 4 and 6).

// anyProfile is the profile that asks for all of them.
const anyProfile = "*"

// service is one service as the files read for a call state it together: of is where the first of them does.
type service struct {
	of, sc *startScope
	image  string // as written
	open   []containerGap
}

// services follows a call of a tool whose operands are services of files.
func (x *containerCall) services() {
	task := x.Task
	files := x.serviceFiles()
	all, names := x.laid(files)
	asked, sure := x.profiles()
	if len(x.open) > 0 && len(files) == 0 {
		x.add(&startContainer{does: task.Does, name: x.first()})
		x.anything(x.via)
		return
	}
	if task.One && len(x.Operands) == 0 {
		x.unread(task.Does, "which service it is of")
		return
	}
	named := x.Operands
	if task.One {
		named = named[:1]
	}
	rows := map[string]*startContainer{}
	var queue []string
	for _, w := range named {
		name, known := x.text(w)
		s := all[name]
		if s == nil {
			n := x.add(&startContainer{does: task.Does, name: name})
			if known {
				n.gap(model.ContainerFactProgram, model.ReasonConfiguration, x.at, "the service "+name+": the files read state none of the name")
			} else {
				n.name = ""
				n.gap(model.ContainerFactProgram, model.ReasonUnexpandedMacro, x.at, x.lacks("which service it is of", w.Text))
			}
			continue
		}
		if rows[name] == nil && x.concerns(s) {
			rows[name] = x.serves(s, nil)
			queue = append(queue, name)
			for _, p := range s.sc.profiles { // what it needs may be of its own profile
				asked[p.text] = true
			}
		}
	}
	takes := func(s *service) (is, known bool) {
		if len(s.sc.profiles) == 0 || asked[anyProfile] || slices.ContainsFunc(s.sc.profiles, func(p startWord) bool { return p.exact && asked[p.text] }) {
			return true, true
		}
		return false, sure && !slices.ContainsFunc(s.sc.profiles, func(p startWord) bool { return !p.exact })
	}
	if len(named) == 0 {
		for _, name := range names {
			is, known := takes(all[name])
			if !is && known || !x.concerns(all[name]) {
				continue
			}
			rows[name] = x.serves(all[name], nil)
			if !known {
				rows[name].gap(model.ContainerFactCall, model.ReasonUnexpandedMacro, x.at, "whether "+name+" is taken: a variable decides the profiles asked for, or its own")
			}
			queue = append(queue, name)
		}
	}
	if task.Does == model.ContainerDoesStarts && len(x.All(catalog.ContainerFlagNoNeeds)) == 0 {
		for i := 0; i < len(queue); i++ {
			by := rows[queue[i]]
			for _, w := range all[queue[i]].sc.needs {
				s := all[w.text]
				if s == nil || rows[w.text] != nil {
					if s == nil {
						by.gap(model.ContainerFactCall, model.ReasonConfiguration, w.at, "whether it is started: it needs "+w.text+", which the files read do not state")
					}
					continue
				}
				if is, known := takes(s); !is && known { // the tool then starts nothing at all
					by.gap(model.ContainerFactCall, model.ReasonConfiguration, w.at, "whether it is started: it needs "+w.text+", of a profile that is not asked for")
					continue
				}
				rows[w.text] = x.serves(s, by)
				queue = append(queue, w.text)
			}
		}
	}
	if task.Does == model.ContainerDoesBuilds {
		return
	}
	for i, name := range queue {
		n, s := rows[name], all[name]
		if i == 0 && task.One {
			x.inPlace(n, s)
			continue
		}
		n.runs = model.ContainerRunsOwn
		x.runs(n, s.sc, false, false)
	}
}

// first is the service the call names first, "" where it names none that is known.
func (x *containerCall) first() string {
	if len(x.Operands) == 0 {
		return ""
	}
	if name, known := x.text(x.Operands[0]); known {
		return name
	}
	return ""
}

// inPlace follows the one service n of a call that gives it a command of its own.
func (x *containerCall) inPlace(n *startContainer, s *service) {
	if n.does == model.ContainerDoesEnters {
		n.runs = model.ContainerRunsCommand
		x.given(n, nil)
		x.within(n)
		return
	}
	sc := *s.sc
	sc.ports = startPorts{} // those of the service are not published
	if w, is := x.Last(catalog.ContainerFlagName); is {
		n.name = x.called(n, w)
	}
	x.overlay(n, &sc)
	x.runs(n, &sc, false, false)
}

// concerns reports a service the call does something for: one with an image from elsewhere is not built.
func (x *containerCall) concerns(s *service) bool {
	return x.Task.Does != model.ContainerDoesBuilds || built(s.sc)
}

// serves adds the row of service s, needed by that of by.
func (x *containerCall) serves(s *service, by *startContainer) *startContainer {
	n := x.add(&startContainer{does: x.Task.Does, of: s.of, image: said(s.image), name: s.of.name, needs: by, gaps: slices.Clip(s.open)})
	if w, stated := s.sc.said[model.KeyRunName]; stated && w.exact {
		n.name = w.text
	}
	for _, im := range s.sc.imports {
		if im.name != "" && n.does != model.ContainerDoesBuilds {
			x.variables(n, path.Join(s.sc.dir(), im.name), im.at)
		}
	}
	_, file, ok := buildOf(s.sc)
	if ok {
		n.files = append(n.files, containerFile{file, model.ContainerFileUseBuild})
	}
	if n.does == model.ContainerDoesBuilds {
		for _, a := range x.All(catalog.ContainerFlagArgument) {
			n.sets = append(n.sets, x.set(a))
		}
	}
	if image := s.sc.said[model.KeyRunImage]; ok && image.exact && x.Task.Does == model.ContainerDoesBuilds {
		dir, _, _ := buildOf(s.sc)
		x.images = append(x.images, &startImage{name: imageName(image.text), file: file, dir: dir, stage: s.sc.said[model.KeyRunBuildStage], at: x.at, perhaps: x.c.Perhaps})
	}
	if n.does != model.ContainerDoesBuilds {
		x.running = append(x.running, n)
	}
	return n
}

// lacking records what is not known of the files of the call.
func (x *containerCall) lacking(why model.Reason, at startPlace, read string) {
	if g := (containerGap{model.ContainerFactFiles, startGap{why, at, read}}); !slices.Contains(x.open, g) {
		x.open = append(x.open, g)
	}
}

// held is the source of path p of the checkout, "" where there is none; what may have written it is recorded.
func (x *containerCall) held(p string) string {
	source, doubts := x.source(p)
	for _, d := range doubts {
		x.lacking(d.why, d.at, d.read)
	}
	return source
}

// serviceFiles are the files of services the call reads, in the order they count, with the values it gives their variables in x.values.
func (x *containerCall) serviceFiles() []string {
	form := x.Form.Services
	here := x.path(catalog.CommandWord{Text: ".", Exact: true})
	words := x.All(catalog.ContainerFlagFile)
	variables := ""
	if w, given := x.Last(catalog.ContainerFlagVariables); given {
		if variables = x.path(w); variables == "" {
			x.lacking(model.ReasonConfiguration, x.at, "the file of the values of its variables: it is no path of the checkout that is known")
		}
	} else if here != "" && len(words) == 0 {
		variables = path.Join(here, form.Variables)
	}
	x.fills(variables)
	if len(words) == 0 {
		if v, set := x.inserted(form.Files); set {
			if shellline.Varies(v) {
				read := "the files of services: " + form.Files + " names them, and its value is not known"
				if _, own := x.env[form.Files]; !own {
					read = x.lacks("the files of services", "$"+form.Files)
				}
				x.lacking(model.ReasonUnexpandedMacro, x.at, read)
				return nil
			}
			for f := range strings.SplitSeq(v, ":") {
				words = append(words, catalog.CommandWord{Text: f, Exact: true})
			}
		}
	}
	var out []string
	for _, w := range words {
		p := x.path(w)
		if p == "" {
			if text, known := x.text(w); known && x.c.Dir == "" && !path.IsAbs(text) {
				x.lacking(model.ReasonUnexpandedMacro, x.at, "the file of services "+text+": the directory it runs in is not known")
			} else if known {
				x.lacking(model.ReasonOutsideCode, x.at, "the file of services "+text+": it is no path of the checkout")
			} else {
				x.lacking(model.ReasonUnexpandedMacro, x.at, x.lacks("a file of services", w.Text))
			}
			continue
		}
		source := x.held(p)
		if source == "" {
			x.lacking(model.ReasonGeneratedCodeAbsent, x.at, "the file of services "+p+": the checkout does not hold it")
			continue
		}
		out = append(out, source)
	}
	if len(words) == 0 {
		out = x.looks(here)
	}
	if len(out) == 0 {
		return nil
	}
	if _, given := x.Last(catalog.ContainerFlagVariables); !given {
		variables = "" // none where the project's directory is not known
		if dir := x.project(out); dir != "" {
			variables = path.Join(dir, form.Variables)
		}
		x.fills(variables)
	}
	for _, p := range out {
		x.uses = append(x.uses, containerFile{p, model.ContainerFileUseCompose})
	}
	if x.valued != "" {
		x.uses = append(x.uses, containerFile{x.valued, model.ContainerFileUseInserted})
	}
	return out
}

// fills has the values of the file at path p stand for the variables the files of services name, where there is such a file.
func (x *containerCall) fills(p string) {
	if p != "" && p == x.valued {
		return
	}
	x.values, x.valued = nil, ""
	if p == "" {
		return
	}
	if source := x.held(p); source != "" {
		x.values, x.valued = x.files.sets[source], source
	}
}

// project is the directory the paths of the files files are read from.
func (x *containerCall) project(files []string) string {
	if w, given := x.Last(catalog.ContainerFlagProject); given {
		p := x.path(w)
		if p == "" {
			x.lacking(model.ReasonUnexpandedMacro, x.at, "the directory the paths of the files are read from")
		}
		return p
	}
	return path.Dir(files[0])
}

// looks are the files of services found from directory here of the checkout, where the call names none.
func (x *containerCall) looks(here string) []string {
	form := x.Form.Services
	if here == "" {
		x.lacking(model.ReasonUnexpandedMacro, x.at, "the files of services: the directory it runs in is not known")
		return nil
	}
	for d := range upwards(here) {
		in := func(names []string) (out []string) {
			for _, name := range names {
				if source := x.held(path.Join(d, name)); source != "" {
					out = append(out, source)
				}
			}
			return out
		}
		found := in(form.Names)
		if len(found) == 0 {
			continue
		}
		over := in(form.Overrides)
		if older := in(form.Older); len(older) > 0 && older[0] != found[0] {
			x.lacking(model.ReasonConfiguration, x.at, "the files of services: version 1 of "+x.Tool+" takes "+older[0]+", a later one "+found[0])
			return nil
		}
		if len(form.Older) > 0 && len(over) > 1 {
			x.lacking(model.ReasonConfiguration, x.at, "the files of services: version 1 of "+x.Tool+" takes no two of "+strings.Join(over, ", "))
			return nil
		}
		return append(found[:1:1], over[:min(len(over), 1)]...)
	}
	x.lacking(model.ReasonConfiguration, x.at, "the files of services: "+here+" holds none, and no directory above it")
	return nil
}

// profiles are those the call asks for. sure says that they are all.
func (x *containerCall) profiles() (asked map[string]bool, sure bool) {
	asked, sure = map[string]bool{}, true
	ask := func(text string, known bool) {
		sure = sure && known
		if known {
			asked[text] = true
		}
	}
	for _, w := range x.All(catalog.ContainerFlagProfile) {
		ask(x.text(w))
	}
	if v, set := x.inserted(x.Form.Services.Profiles); set && v != "" {
		for p := range strings.SplitSeq(v, ",") {
			ask(strings.TrimSpace(p), !shellline.Varies(p))
		}
	}
	return asked, sure
}

// laid are the services of files, each file laid over those before it, by name and in the order they are first stated in.
func (x *containerCall) laid(files []string) (all map[string]*service, names []string) {
	all = map[string]*service{}
	if len(files) == 0 {
		return all, nil
	}
	home := x.project(files)
	for i, p := range files {
		of, read := x.files.services[p]
		if !read {
			x.lacking(model.ReasonNotBuilt, x.at, "the services of "+p+": the index reads none there")
		}
		for _, w := range x.files.taken[p] {
			x.lacking(model.ReasonNotBuilt, w.at, "the services this takes from another file: they are not followed")
		}
		for _, sc := range of {
			s := all[sc.name]
			if s == nil {
				s = &service{of: sc, sc: sc}
				if home != path.Dir(p) {
					s.sc = sc.copied()
					s.sc.home = home
				}
				all[sc.name], names = s, append(names, sc.name)
				continue
			}
			if s.sc == s.of {
				s.sc = s.sc.copied()
				s.sc.home = home
			}
			s.sc.lay(sc, strconv.Itoa(i))
		}
	}
	for _, name := range names {
		s := all[name]
		for _, w := range s.sc.taken {
			g := containerGap{model.ContainerFactProgram, startGap{model.ReasonNotBuilt, w.at, "what " + name + " takes from another service: it is not followed"}}
			if len(s.open) == 0 || s.open[len(s.open)-1].at != g.at {
				s.open = append(s.open, g)
			}
		}
		image, stated := s.sc.said[model.KeyRunImage]
		s.image = image.text
		if !stated || image.exact {
			continue
		}
		text, by, known := fill(image.text, "", x.inserted)
		if !known {
			s.open = append(s.open, containerGap{model.ContainerFactImage, startGap{model.ReasonUnexpandedMacro, image.at, x.lacks("the image", image.text)}})
			continue
		}
		for _, v := range by {
			s.open = append(s.open, containerGap{model.ContainerFactImage, startGap{model.ReasonConfiguration, image.at, "whether the image is " + text + ": the machine may set " + v}})
		}
		s.sc = s.sc.copied()
		s.sc.said[model.KeyRunImage] = startWord{text: text, exact: true, at: image.at}
	}
	return all, names
}

// copied is a copy of the scope that may be changed.
func (sc *startScope) copied() *startScope {
	c := *sc
	c.said, c.env = maps.Clone(sc.said), maps.Clone(sc.env)
	c.mounts = startMounts{items: slices.Clone(sc.mounts.items), by: maps.Clone(sc.mounts.by)}
	c.ports = startPorts{items: slices.Clone(sc.ports.items), by: maps.Clone(sc.ports.by)}
	c.imports, c.needs, c.profiles, c.taken = slices.Clip(sc.imports), slices.Clip(sc.needs), slices.Clip(sc.profiles), slices.Clip(sc.taken)
	return &c
}

// lay lays over the service what a later file states of it (docs.docker.com/reference/compose-file/merge): a command, an entrypoint and a
// single value take the place of the one before, variables and mounts of the one of their name or their path, and lists grow. by tells the
// items of that file from the ones there.
func (sc *startScope) lay(o *startScope, by string) {
	if o.entry.stated {
		sc.entry = o.entry
	}
	if o.command.stated {
		sc.command = o.command
	}
	if o.searched != nil {
		sc.searched = o.searched
	}
	if sc.said == nil {
		sc.said = map[model.KeyRole]startWord{}
	}
	maps.Copy(sc.said, o.said)
	for name, v := range o.env {
		sc.sets(name, v)
	}
	if sc.mounts.by == nil {
		sc.mounts.by = map[string]*startMount{}
	}
	for _, item := range o.mounts.items {
		m := o.mounts.by[item]
		if i := slices.IndexFunc(sc.mounts.items, func(old string) bool { return sc.mounts.by[old].target.text == m.target.text }); i >= 0 {
			sc.mounts.by[sc.mounts.items[i]] = m
			continue
		}
		key := by + " " + item
		sc.mounts.by[key], sc.mounts.items = m, append(sc.mounts.items, key)
	}
	if sc.ports.by == nil {
		sc.ports.by = map[string]*startPort{}
	}
	for _, item := range o.ports.items {
		key := by + " " + item
		sc.ports.by[key], sc.ports.items = o.ports.by[item], append(sc.ports.items, key)
	}
	sc.imports, sc.needs = append(sc.imports, o.imports...), append(sc.needs, o.needs...)
	sc.profiles, sc.taken = append(sc.profiles, o.profiles...), append(sc.taken, o.taken...)
}
