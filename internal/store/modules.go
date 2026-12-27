package store

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// moduleRow is one module row of a language's portion, its strings resolved, for the merge.
type moduleRow struct {
	kind                                                    model.ModuleKind
	ecosystem, name, version, manifest, location, integrity string
	langVersion, toolchain                                  string
	flags                                                   model.ModuleFlag
	compl                                                   model.Completeness
	reason                                                  model.Reason
}

// identity is the row's identity: a repository module by (ecosystem, manifest path), a dependency by
// (ecosystem, name, version, location).
func (r *moduleRow) identity() [5]string {
	if r.kind == model.ModuleRepository {
		return [5]string{"r", r.ecosystem, r.manifest}
	}
	return [5]string{"d", r.ecosystem, r.name, r.version, r.location}
}

func (r *moduleRow) less(o *moduleRow) bool {
	a, b := r.identity(), o.identity()
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// optStr is s's index in the manifest's strings, NoStr for "".
func optStr(mi *model.Interner, s string) model.StrIx {
	if s == "" {
		return model.NoStr
	}
	return mi.Intern(s)
}

// optAt is the string of ix in pool, "" for NoStr.
func optAt(pool *model.Strings, ix model.StrIx) string {
	if ix == model.NoStr {
		return ""
	}
	return pool.At(ix)
}

// mergeModules merges the languages' module portions into the generation's module and requirement tables: the module rows sorted by identity, one row per identity — a dependency several modules select is
// stored once; its lock hash is the one every lock entry states (two different hashes of one version fail the
// generation: the checkout's lockfiles contradict each other), and it is graph-only when a lock entry states its
// module file's hash and none states its code's — and the requirement rows sorted by requiring module, site and target.
// The build rows follow (mergeBuilds), then the script and output rows (mergeScripts).
func mergeModules(portions []*model.ModuleFacts, mi *model.Interner, gen *ManifestRecord) (*moduleIndex, error) {
	mods, reqs := &gen.Modules, &gen.Requirements
	var rows []*moduleRow
	byID := map[[5]string]*moduleRow{}
	remap := make([][]*moduleRow, len(portions))
	for pi, p := range portions {
		m := &p.Modules
		n := len(m.Kind)
		if len(m.Ecosystem) != n || len(m.Name) != n || len(m.Version) != n || len(m.Manifest) != n || len(m.Location) != n ||
			len(m.Integrity) != n || len(m.Flags) != n || len(m.Compl) != n || len(m.Reason) != n || len(m.LangVersion) != n ||
			len(m.Toolchain) != n {
			return nil, corrupt("module portion %d: its module columns differ in length", pi)
		}
		remap[pi] = make([]*moduleRow, n)
		for i := range m.Kind {
			r := &moduleRow{kind: m.Kind[i], ecosystem: optAt(&p.Strings, m.Ecosystem[i]), name: optAt(&p.Strings, m.Name[i]),
				version: optAt(&p.Strings, m.Version[i]), manifest: optAt(&p.Strings, m.Manifest[i]), location: optAt(&p.Strings, m.Location[i]),
				integrity: optAt(&p.Strings, m.Integrity[i]), flags: m.Flags[i], compl: m.Compl[i], reason: m.Reason[i],
				langVersion: optAt(&p.Strings, m.LangVersion[i]), toolchain: optAt(&p.Strings, m.Toolchain[i])}
			if r.kind != model.ModuleRepository && (r.flags&model.ModuleLangRecorded != 0 || r.langVersion != "" || r.toolchain != "") {
				return nil, corrupt("module portion %d row %d: a dependency row states a language version", pi, i)
			}
			if !r.kind.Valid() || r.ecosystem == "" {
				return nil, corrupt("module portion %d row %d: no kind or no ecosystem", pi, i)
			}
			old, ok := byID[r.identity()]
			if !ok {
				byID[r.identity()] = r
				rows = append(rows, r)
				remap[pi][i] = r
				continue
			}
			if r.kind == model.ModuleRepository {
				return nil, fmt.Errorf("two module rows for the manifest %s (%s)", r.manifest, r.ecosystem)
			}
			if old.integrity != "" && r.integrity != "" && old.integrity != r.integrity {
				return nil, fmt.Errorf("the lockfiles state two hashes of %s %s %s: %s and %s", r.ecosystem, r.name, r.version, old.integrity, r.integrity)
			}
			if old.integrity == "" {
				old.integrity = r.integrity
			}
			old.flags |= r.flags & model.ModuleGraphOnly
			if old.integrity != "" {
				old.flags &^= model.ModuleGraphOnly
			}
			remap[pi][i] = old
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].less(rows[j]) })
	rowOf := make(map[*moduleRow]uint32, len(rows))
	idx := &moduleIndex{repo: map[string]uint32{}, dep: map[[4]string]uint32{}}
	for i, r := range rows {
		ix, err := u32(i, "modules")
		if err != nil {
			return nil, err
		}
		rowOf[r] = ix
		if r.kind == model.ModuleRepository {
			idx.repo[r.manifest] = ix
		} else {
			idx.dep[[4]string{r.ecosystem, r.name, r.version, r.location}] = ix
		}
		mods.Kind, mods.Ecosystem, mods.Name = append(mods.Kind, r.kind), append(mods.Ecosystem, optStr(mi, r.ecosystem)), append(mods.Name, optStr(mi, r.name))
		mods.Version, mods.Manifest, mods.Location = append(mods.Version, optStr(mi, r.version)), append(mods.Manifest, optStr(mi, r.manifest)), append(mods.Location, optStr(mi, r.location))
		mods.Integrity, mods.Flags = append(mods.Integrity, optStr(mi, r.integrity)), append(mods.Flags, r.flags)
		mods.Compl, mods.Reason = append(mods.Compl, r.compl), append(mods.Reason, r.reason)
		mods.LangVersion, mods.Toolchain = append(mods.LangVersion, optStr(mi, r.langVersion)), append(mods.Toolchain, optStr(mi, r.toolchain))
	}
	type reqRow struct {
		from, to                                         uint32
		asName, requested, revision, registry, groupName string
		siteFile, replaceFile, lockFile                  string
		siteLine, replaceLine, lockLine                  uint32
		form                                             model.RequireForm
		source                                           model.RequireSource
		groups                                           model.RequireGroup
		relation                                         model.RequireRelation
		compl                                            model.Completeness
		reason                                           model.Reason
	}
	var rr []reqRow
	for pi, p := range portions {
		q := &p.Requirements
		n := len(q.From)
		if len(q.To) != n || len(q.AsName) != n || len(q.Requested) != n || len(q.Form) != n || len(q.Revision) != n || len(q.Source) != n ||
			len(q.Registry) != n || len(q.Groups) != n || len(q.GroupName) != n || len(q.Relation) != n || len(q.SiteFile) != n ||
			len(q.SiteLine) != n || len(q.ReplaceFile) != n || len(q.ReplaceLine) != n || len(q.LockFile) != n || len(q.LockLine) != n ||
			len(q.Compl) != n || len(q.Reason) != n {
			return nil, corrupt("module portion %d: its requirement columns differ in length", pi)
		}
		for i := range q.From {
			if int(q.From[i]) >= len(remap[pi]) || int(q.To[i]) >= len(remap[pi]) {
				return nil, corrupt("module portion %d requirement %d names a module row outside the portion", pi, i)
			}
			from, to := remap[pi][q.From[i]], remap[pi][q.To[i]]
			if from.kind != model.ModuleRepository {
				return nil, corrupt("module portion %d requirement %d: a dependency row requires", pi, i)
			}
			s := &p.Strings
			rr = append(rr, reqRow{from: rowOf[from], to: rowOf[to], asName: optAt(s, q.AsName[i]), requested: optAt(s, q.Requested[i]),
				revision: optAt(s, q.Revision[i]), registry: optAt(s, q.Registry[i]), groupName: optAt(s, q.GroupName[i]),
				siteFile: optAt(s, q.SiteFile[i]), replaceFile: optAt(s, q.ReplaceFile[i]), lockFile: optAt(s, q.LockFile[i]),
				siteLine: q.SiteLine[i], replaceLine: q.ReplaceLine[i], lockLine: q.LockLine[i], form: q.Form[i], source: q.Source[i],
				groups: q.Groups[i], relation: q.Relation[i], compl: q.Compl[i], reason: q.Reason[i]})
		}
	}
	sort.SliceStable(rr, func(i, j int) bool {
		a, b := &rr[i], &rr[j]
		switch {
		case a.from != b.from:
			return a.from < b.from
		case a.siteFile != b.siteFile:
			return a.siteFile < b.siteFile
		case a.siteLine != b.siteLine:
			return a.siteLine < b.siteLine
		}
		return a.to < b.to
	})
	for _, r := range rr {
		reqs.From, reqs.To, reqs.AsName = append(reqs.From, r.from), append(reqs.To, r.to), append(reqs.AsName, optStr(mi, r.asName))
		reqs.Requested, reqs.Form, reqs.Revision = append(reqs.Requested, optStr(mi, r.requested)), append(reqs.Form, r.form), append(reqs.Revision, optStr(mi, r.revision))
		reqs.Source, reqs.Registry, reqs.Groups = append(reqs.Source, r.source), append(reqs.Registry, optStr(mi, r.registry)), append(reqs.Groups, r.groups)
		reqs.GroupName, reqs.Relation = append(reqs.GroupName, optStr(mi, r.groupName)), append(reqs.Relation, r.relation)
		reqs.SiteFile, reqs.SiteLine = append(reqs.SiteFile, optStr(mi, r.siteFile)), append(reqs.SiteLine, r.siteLine)
		reqs.ReplaceFile, reqs.ReplaceLine = append(reqs.ReplaceFile, optStr(mi, r.replaceFile)), append(reqs.ReplaceLine, r.replaceLine)
		reqs.LockFile, reqs.LockLine = append(reqs.LockFile, optStr(mi, r.lockFile)), append(reqs.LockLine, r.lockLine)
		reqs.Compl, reqs.Reason = append(reqs.Compl, r.compl), append(reqs.Reason, r.reason)
	}
	moduleOf := func(pi int, row uint32) (uint32, bool) {
		if int(row) >= len(remap[pi]) || remap[pi][row].kind != model.ModuleRepository {
			return 0, false
		}
		return rowOf[remap[pi][row]], true
	}
	if err := mergeBuilds(portions, moduleOf, mi, gen); err != nil {
		return nil, err
	}
	if err := mergePackages(portions, moduleOf, mi, gen); err != nil {
		return nil, err
	}
	if err := mergePrograms(portions, moduleOf, mi, gen); err != nil {
		return nil, err
	}
	if err := mergeFeatures(portions, moduleOf, mi, gen); err != nil {
		return nil, err
	}
	if err := mergeAddresses(portions, moduleOf, mi, gen); err != nil {
		return nil, err
	}
	if err := mergeScripts(portions, moduleOf, mi, gen); err != nil {
		return nil, err
	}
	return idx, nil
}

// mergeScripts merges the languages' script rows, sorted by module and name, their output rows, sorted by configuration,
// directory and extensions, and the rows of their package managers' settings, sorted by file and name. moduleOf is the generation's row of a portion's repository module.
func mergeScripts(portions []*model.ModuleFacts, moduleOf func(portion int, row uint32) (uint32, bool), mi *model.Interner, gen *ManifestRecord) error {
	type script struct {
		module, line uint32
		name, text   string
	}
	var scripts []script
	var outputs [][5]string
	type setting struct {
		file, name, value string
		line              uint32
	}
	var settings []setting
	for pi, p := range portions {
		s, o, c, str := &p.Scripts, &p.Outputs, &p.Settings, &p.Strings
		if n := len(s.Module); len(s.Name) != n || len(s.Text) != n || len(s.Line) != n {
			return corrupt("module portion %d: its script columns differ in length", pi)
		}
		if n := len(o.Config); len(o.Dir) != n || len(o.Source) != n || len(o.Ext) != n || len(o.SourceExt) != n {
			return corrupt("module portion %d: its output columns differ in length", pi)
		}
		if n := len(c.File); len(c.Name) != n || len(c.Value) != n || len(c.Line) != n {
			return corrupt("module portion %d: its setting columns differ in length", pi)
		}
		for i := range c.File {
			settings = append(settings, setting{file: optAt(str, c.File[i]), name: optAt(str, c.Name[i]), value: optAt(str, c.Value[i]), line: c.Line[i]})
		}
		for i := range s.Module {
			m, ok := moduleOf(pi, s.Module[i])
			if !ok {
				return corrupt("module portion %d script %d names no repository module of the portion", pi, i)
			}
			scripts = append(scripts, script{module: m, line: s.Line[i], name: optAt(str, s.Name[i]), text: optAt(str, s.Text[i])})
		}
		for i := range o.Config {
			outputs = append(outputs, [5]string{optAt(str, o.Config[i]), optAt(str, o.Dir[i]), optAt(str, o.Source[i]), optAt(str, o.Ext[i]), optAt(str, o.SourceExt[i])})
		}
	}
	slices.SortFunc(scripts, func(a, b script) int { return cmp.Or(cmp.Compare(a.module, b.module), strings.Compare(a.name, b.name)) })
	slices.SortFunc(outputs, func(a, b [5]string) int { return slices.Compare(a[:], b[:]) })
	slices.SortFunc(settings, func(a, b setting) int {
		return cmp.Or(strings.Compare(a.file, b.file), strings.Compare(a.name, b.name), cmp.Compare(a.line, b.line), strings.Compare(a.value, b.value))
	})
	s, o, c := &gen.Scripts, &gen.Outputs, &gen.Settings
	for _, r := range settings {
		c.File, c.Name = append(c.File, optStr(mi, r.file)), append(c.Name, optStr(mi, r.name))
		c.Value, c.Line = append(c.Value, optStr(mi, r.value)), append(c.Line, r.line)
	}
	for _, r := range scripts {
		s.Module, s.Name = append(s.Module, r.module), append(s.Name, optStr(mi, r.name))
		s.Text, s.Line = append(s.Text, optStr(mi, r.text)), append(s.Line, r.line)
	}
	for _, r := range outputs {
		o.Config, o.Dir, o.Source = append(o.Config, optStr(mi, r[0])), append(o.Dir, optStr(mi, r[1])), append(o.Source, optStr(mi, r[2]))
		o.Ext, o.SourceExt = append(o.Ext, optStr(mi, r[3])), append(o.SourceExt, optStr(mi, r[4]))
	}
	return nil
}

// mergeBuilds merges the languages' build settings and compiled files into the generation's, each module's rows in
// the order its language states them (by configuration). moduleOf is the generation's row of a portion's repository
// module.
func mergeBuilds(portions []*model.ModuleFacts, moduleOf func(portion int, row uint32) (uint32, bool), mi *model.Interner, gen *ManifestRecord) error {
	type at struct {
		module uint32
		pi, i  int
	}
	var settings, files []at
	add := func(to *[]at, what string, pi int, modules []uint32, columns ...int) error {
		for _, n := range columns {
			if n != len(modules) {
				return corrupt("module portion %d: its %s columns differ in length", pi, what)
			}
		}
		for i, r := range modules {
			m, ok := moduleOf(pi, r)
			if !ok {
				return corrupt("module portion %d %s row %d names no repository module of the portion", pi, what, i)
			}
			*to = append(*to, at{m, pi, i})
		}
		return nil
	}
	for pi, p := range portions {
		b, c := &p.Build, &p.Compiled
		if err := add(&settings, "build setting", pi, b.Module, len(b.Profile), len(b.Additional), len(b.Setting), len(b.Value),
			len(b.Default), len(b.File), len(b.Line), len(b.Compl), len(b.Reason)); err != nil {
			return err
		}
		if err := add(&files, "compiled file", pi, c.Module, len(c.Profile), len(c.File), len(c.Additional), len(c.Version),
			len(c.Target), len(c.As), len(c.Compl), len(c.Reason)); err != nil {
			return err
		}
	}
	byModule := func(rows []at) {
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].module < rows[j].module })
	}
	byModule(settings)
	byModule(files)
	for _, r := range settings {
		from, to, s := &portions[r.pi].Build, &gen.Build, &portions[r.pi].Strings
		str := func(x model.StrIx) model.StrIx { return optStr(mi, optAt(s, x)) }
		if !from.Setting[r.i].Valid() {
			return corrupt("module portion %d build setting %d is none the model has", r.pi, r.i)
		}
		to.Module, to.Profile, to.Additional = append(to.Module, r.module), append(to.Profile, str(from.Profile[r.i])), append(to.Additional, str(from.Additional[r.i]))
		to.Setting, to.Value, to.Default = append(to.Setting, from.Setting[r.i]), append(to.Value, str(from.Value[r.i])), append(to.Default, from.Default[r.i])
		to.File, to.Line = append(to.File, str(from.File[r.i])), append(to.Line, from.Line[r.i])
		to.Compl, to.Reason = append(to.Compl, from.Compl[r.i]), append(to.Reason, from.Reason[r.i])
	}
	for _, r := range files {
		from, to, s := &portions[r.pi].Compiled, &gen.Compiled, &portions[r.pi].Strings
		str := func(x model.StrIx) model.StrIx { return optStr(mi, optAt(s, x)) }
		to.Module, to.Profile, to.File = append(to.Module, r.module), append(to.Profile, str(from.Profile[r.i])), append(to.File, str(from.File[r.i]))
		to.Additional, to.Version = append(to.Additional, str(from.Additional[r.i])), append(to.Version, str(from.Version[r.i]))
		to.Target, to.As = append(to.Target, str(from.Target[r.i])), append(to.As, str(from.As[r.i]))
		to.Compl, to.Reason = append(to.Compl, from.Compl[r.i]), append(to.Reason, from.Reason[r.i])
	}
	return nil
}

// mergePackages merges the languages' rows of how packages are built into the generation's, each package's in the order
// its language states them. moduleOf is the generation's row of a portion's repository module.
func mergePackages(portions []*model.ModuleFacts, moduleOf func(portion int, row uint32) (uint32, bool), mi *model.Interner, gen *ManifestRecord) error {
	type at struct {
		module, root uint32
		pi, i        int
	}
	var rows []at
	for pi, p := range portions {
		t := &p.Packages
		n := len(t.Module)
		for _, c := range []int{len(t.Root), len(t.Profile), len(t.Unit), len(t.Host), len(t.Overflow), len(t.Default), len(t.File), len(t.Line), len(t.Compl), len(t.Reason)} {
			if c != n {
				return corrupt("module portion %d: its package build columns differ in length", pi)
			}
		}
		for i := range t.Module {
			module, ok := moduleOf(pi, t.Module[i])
			root, rootOK := moduleOf(pi, t.Root[i])
			if !ok || !rootOK {
				return corrupt("module portion %d package build %d names no repository module of the portion", pi, i)
			}
			rows = append(rows, at{module, root, pi, i})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].module < rows[j].module })
	for _, r := range rows {
		from, to, s := &portions[r.pi].Packages, &gen.Packages, &portions[r.pi].Strings
		to.Module, to.Root = append(to.Module, r.module), append(to.Root, r.root)
		to.Profile, to.Host = append(to.Profile, optStr(mi, optAt(s, from.Profile[r.i]))), append(to.Host, from.Host[r.i])
		to.Unit = append(to.Unit, optStr(mi, optAt(s, from.Unit[r.i])))
		to.Overflow, to.Default = append(to.Overflow, from.Overflow[r.i]), append(to.Default, from.Default[r.i])
		to.File, to.Line = append(to.File, optStr(mi, optAt(s, from.File[r.i]))), append(to.Line, from.Line[r.i])
		to.Compl, to.Reason = append(to.Compl, from.Compl[r.i]), append(to.Reason, from.Reason[r.i])
	}
	return nil
}

// mergeFeatures merges the languages' rows of what turns features on, sorted by module and otherwise in the order written.
// moduleOf is the generation's row of a repository module of a portion.
func mergeFeatures(portions []*model.ModuleFacts, moduleOf func(portion int, row uint32) (uint32, bool), mi *model.Interner, gen *ManifestRecord) error {
	type at struct {
		module, to uint32
		pi, i      int
	}
	var rows []at
	for pi, p := range portions {
		t := &p.Features
		n := len(t.Module)
		for _, c := range []int{len(t.Feature), len(t.With), len(t.To), len(t.On), len(t.Unit), len(t.As), len(t.Host), len(t.Tests), len(t.Line), len(t.Compl), len(t.Reason)} {
			if c != n {
				return corrupt("module portion %d: its feature columns differ in length", pi)
			}
		}
		for i := range t.Module {
			module, ok := moduleOf(pi, t.Module[i])
			if !ok {
				return corrupt("module portion %d feature row %d names no repository module of the portion", pi, i)
			}
			to := model.NoIndex
			if t.To[i] != model.NoIndex {
				if to, ok = moduleOf(pi, t.To[i]); !ok {
					return corrupt("module portion %d feature row %d turns something on in no repository module of the portion", pi, i)
				}
			}
			rows = append(rows, at{module, to, pi, i})
		}
	}
	slices.SortStableFunc(rows, func(a, b at) int { return cmp.Compare(a.module, b.module) })
	for _, r := range rows {
		from, to, s := &portions[r.pi].Features, &gen.Features, &portions[r.pi].Strings
		str := func(x model.StrIx) model.StrIx { return optStr(mi, optAt(s, x)) }
		to.Module, to.To = append(to.Module, r.module), append(to.To, r.to)
		to.Feature, to.With, to.On = append(to.Feature, str(from.Feature[r.i])), append(to.With, str(from.With[r.i])), append(to.On, str(from.On[r.i]))
		to.Unit, to.As = append(to.Unit, str(from.Unit[r.i])), append(to.As, str(from.As[r.i]))
		to.Host, to.Tests, to.Line = append(to.Host, from.Host[r.i]), append(to.Tests, from.Tests[r.i]), append(to.Line, from.Line[r.i])
		to.Compl, to.Reason = append(to.Compl, from.Compl[r.i]), append(to.Reason, from.Reason[r.i])
	}
	return nil
}

// mergeAddresses merges the languages' rows of the addresses programs declare, sorted by module, file and line. moduleOf is the
// generation's row of a portion's repository module.
func mergeAddresses(portions []*model.ModuleFacts, moduleOf func(portion int, row uint32) (uint32, bool), mi *model.Interner, gen *ManifestRecord) error {
	type at struct {
		module, root, line uint32
		file               string
		pi, i              int
	}
	var rows []at
	for pi, p := range portions {
		t := &p.Addresses
		n := len(t.Module)
		for _, c := range []int{len(t.Root), len(t.Name), len(t.Profile), len(t.Address), len(t.When), len(t.Default), len(t.File), len(t.Line), len(t.Compl), len(t.Reason)} {
			if c != n {
				return corrupt("module portion %d: its address columns differ in length", pi)
			}
		}
		for i := range t.Module {
			module, ok := moduleOf(pi, t.Module[i])
			if !ok {
				return corrupt("module portion %d address %d names no repository module of the portion", pi, i)
			}
			root := model.NoIndex
			if t.Root[i] != model.NoIndex {
				if root, ok = moduleOf(pi, t.Root[i]); !ok {
					return corrupt("module portion %d address %d names a root that is no repository module of the portion", pi, i)
				}
			}
			rows = append(rows, at{module, root, t.Line[i], optAt(&p.Strings, t.File[i]), pi, i})
		}
	}
	slices.SortStableFunc(rows, func(a, b at) int {
		return cmp.Or(cmp.Compare(a.module, b.module), strings.Compare(a.file, b.file), cmp.Compare(a.line, b.line))
	})
	for _, r := range rows {
		from, to, s := &portions[r.pi].Addresses, &gen.Addresses, &portions[r.pi].Strings
		str := func(x model.StrIx) model.StrIx { return optStr(mi, optAt(s, x)) }
		to.Module, to.Root = append(to.Module, r.module), append(to.Root, r.root)
		to.Name, to.Profile = append(to.Name, str(from.Name[r.i])), append(to.Profile, str(from.Profile[r.i]))
		to.Address, to.When = append(to.Address, str(from.Address[r.i])), append(to.When, str(from.When[r.i]))
		to.Default = append(to.Default, from.Default[r.i])
		to.File, to.Line = append(to.File, str(from.File[r.i])), append(to.Line, r.line)
		to.Compl, to.Reason = append(to.Compl, from.Compl[r.i]), append(to.Reason, from.Reason[r.i])
	}
	return nil
}

// mergePrograms merges the languages' rows of the programs modules make, sorted by module, whether they are examples, and
// name. moduleOf is the generation's row of a portion's repository module.
func mergePrograms(portions []*model.ModuleFacts, moduleOf func(portion int, row uint32) (uint32, bool), mi *model.Interner, gen *ManifestRecord) error {
	type at struct {
		module, example uint32
		name            string
		pi, i           int
	}
	var rows []at
	for pi, p := range portions {
		t := &p.Programs
		n := len(t.Module)
		for _, c := range []int{len(t.Name), len(t.File), len(t.Line), len(t.Features), len(t.Example), len(t.Compl), len(t.Reason)} {
			if c != n {
				return corrupt("module portion %d: its program columns differ in length", pi)
			}
		}
		for i := range t.Module {
			module, ok := moduleOf(pi, t.Module[i])
			if !ok {
				return corrupt("module portion %d program %d names no repository module of the portion", pi, i)
			}
			rows = append(rows, at{module, uint32(t.Example[i]), optAt(&p.Strings, t.Name[i]), pi, i})
		}
	}
	slices.SortStableFunc(rows, func(a, b at) int {
		return cmp.Or(cmp.Compare(a.module, b.module), cmp.Compare(a.example, b.example), strings.Compare(a.name, b.name))
	})
	for _, r := range rows {
		from, to, s := &portions[r.pi].Programs, &gen.Programs, &portions[r.pi].Strings
		to.Module, to.Name = append(to.Module, r.module), append(to.Name, optStr(mi, r.name))
		to.File, to.Line = append(to.File, optStr(mi, optAt(s, from.File[r.i]))), append(to.Line, from.Line[r.i])
		to.Features, to.Example = append(to.Features, optStr(mi, optAt(s, from.Features[r.i]))), append(to.Example, from.Example[r.i])
		to.Compl, to.Reason = append(to.Compl, from.Compl[r.i]), append(to.Reason, from.Reason[r.i])
	}
	return nil
}

// moduleIndex finds a merged module row: a repository module by its manifest, a dependency by (ecosystem, name,
// version, location).
type moduleIndex struct {
	repo map[string]uint32
	dep  map[[4]string]uint32
}

// unitModule is the row of the repository module whose manifest is manifest ("" for none: NoIndex); a manifest no
// module row has is a corrupt unit record.
func (x *moduleIndex) unitModule(manifest string) (uint32, error) {
	if manifest == "" {
		return model.NoIndex, nil
	}
	r, ok := x.repo[manifest]
	if !ok {
		return 0, corrupt("a unit names the module manifest %s, which no module portion holds", manifest)
	}
	return r, nil
}

// external is the module row external import i of a unit record belongs to (NoIndex for none).
func (x *moduleIndex) external(u Unit, i int) (uint32, error) {
	e := &u.Rec.External
	opt := u.optStr
	switch e.DepKind[i] {
	case model.ModuleInvalid:
		return model.NoIndex, nil
	case model.ModuleRepository:
		return x.unitModule(opt(e.DepManifest[i]))
	case model.ModuleDependency:
		k := [4]string{opt(e.DepEcosystem[i]), opt(e.DepName[i]), opt(e.DepVersion[i]), opt(e.DepLocation[i])}
		r, ok := x.dep[k]
		if !ok {
			return 0, corrupt("an external import names the dependency %v, which no module portion holds", k)
		}
		return r, nil
	}
	return 0, corrupt("an external import has module kind %d", e.DepKind[i])
}
