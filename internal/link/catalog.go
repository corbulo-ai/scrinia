package link

import (
	"bytes"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// rules are the catalogue's rules of callee for the version of its module the unit's module requires
// (catalog.LookupAt Versions): the set whose range holds it, else the nearest set of its major line
// (Assumed), else none of the callee's versioned sets (Missing). A callee of a module the unit requires no version
// of takes its one set (the standard library: the pinned toolchain), or the set of the version its declarations were
// read at, always Assumed (no lock file: the version read is of the line the manifest names).
func (l *linker) rules(callee catalog.Callee) catalog.Rules {
	l.publishedNames(callee.Pkg)
	rs := l.cat.LookupAt(callee, l.required[callee.Pkg])
	if l.unstated[callee.Pkg] && rs.Assumed == nil {
		for _, e := range rs.Entries {
			if !e.Versions.IsZero() { // the version looked up is the one read, not one the repository states
				rs.Assumed = &catalog.AssumedSet{Read: e.Versions}
				break
			}
		}
	}
	return rs
}

// sliceVersion looks package pkg's rules up at version ver of the library slice it is read from, the one the repository
// requires (Versions), where the unit's module states none.
func (l *linker) sliceVersion(pkg, ver string) {
	if l.required[pkg] == "" || l.unstated[pkg] {
		l.required[pkg] = ver
		delete(l.unstated, pkg)
	}
}

// library applies the catalogue to a call of an external declaration: it records the lookup and labels the op
// with the labels of the callee's rules, of completeness compl: the call row's (Exact for a resolved or stubbed
// declaration, ClosedSet for one whose rule is applied at an assumed version, Open for a name of an unresolved
// package).
func (l *linker) library(f *fn, i int, callee catalog.Callee, compl model.Completeness) bool {
	if l.cat == nil {
		return false
	}
	l.looked(callee)
	es := l.rules(callee).Entries
	l.label(f, i, callee, es, compl)
	if len(es) > 0 {
		l.counts.Add(run.CountCatalogueMatched, "", 1)
	} else {
		l.demanded(f, i, callee)
	}
	return len(es) > 0
}

// dispatchedLabels labels call op i, whose row goes to a dispatch node, with the labels a contract rule (catalog.Entry.Contract)
// states of the declaration t the call names: a library's interface or overridable method, in a copy the repository holds or
// called by super from a type of the repository. The labels are Open: which member runs is the node's to say. The call's own
// symbol decides: a method of the same name another type declares, one that replaces the library's among them, has no rule.
// The lookup is one of the unit's, hit or miss.
func (l *linker) dispatchedLabels(f *fn, i int, t target) {
	if l.cat == nil || f.body.Ops.Kind[i] != model.OpCall {
		return
	}
	pkg := t.ext.path
	if t.repo {
		pkg = l.lk.unitID(t.unit).path
	}
	callee := t.callee(pkg)
	l.looked(callee)
	var es []*catalog.Entry
	for _, e := range l.rules(callee).Entries {
		if e.Contract {
			es = append(es, e)
		}
	}
	l.label(f, i, callee, es, model.CompletenessOpen)
}

// calledTypeLabels labels indirect call op i of a value whose type is a library's named function type with the labels a contract
// rule of the type states: what every value of the type does when it is called (a client's request functions). The labels are Open:
// which function the value is, is not the type's to say. The lookup is one of the unit's, hit or miss.
func (l *linker) calledTypeLabels(f *fn, i int) {
	pkg, name, ok := f.body.CalledType(model.OpIx(i))
	if l.cat == nil || !ok {
		return
	}
	callee := catalog.Fn(model.PackageImportPath(pkg), name)
	l.looked(callee)
	var es []*catalog.Entry
	for _, e := range l.rules(callee).Entries {
		if e.Contract {
			es = append(es, e)
		}
	}
	l.label(f, i, callee, es, model.CompletenessOpen)
}

// looked records the lookups callee's rules are found by: its own key and its type's rule for every member.
func (l *linker) looked(callee catalog.Callee) {
	key := catalog.Key(callee.String())
	l.lookups[key] = l.cat.Digest(key)
	if callee.Recv != "" && callee.Name != "" {
		every := catalog.EveryMemberKey(l.cat.Named(callee)) // a rule for every member of its type (catalog.EveryMember)
		l.lookups[every] = l.cat.Digest(every)
	}
}

// label labels call op i, a call of callee, with the labels of its rules es, of completeness compl.
func (l *linker) label(f *fn, i int, callee catalog.Callee, es []*catalog.Entry, compl model.Completeness) {
	seen := map[model.LabelKind]bool{} // labels are a set: two rules naming one label label the op once
	for _, e := range es {
		ref := e.RuleRef()
		for _, k := range e.LabelsAt(func(at catalog.Endpoint) (string, bool, bool) {
			slot := uint32(1) // the receiver
			if at.Kind == model.PositionArg {
				slot = 3 + uint32(at.Index)
			}
			v, passed := f.body.CallOperand(model.OpIx(i), slot)
			return f.body.VariableRead(v), passed, passed && f.body.WrittenText(v)
		}) {
			if seen[k] {
				continue
			}
			seen[k] = true
			lb := &l.out.Labels
			lb.Callable, lb.Op, lb.Kind = append(lb.Callable, f.key), append(lb.Op, uint32(i)), append(lb.Kind, k)
			lb.Framework, lb.Rule, lb.Compl = append(lb.Framework, ref.Framework), append(lb.Rule, ref.Rule), append(lb.Compl, compl)
			l.labels = append(l.labels, labelFactOf(f, i, callee, es, k))
			l.counts.Add(run.CountCatalogueLabels, k.String(), 1)
		}
	}
}

// member applies the catalogue's member rules (catalog.MemberRule) to op i of body f, a read of member s of
// a type outside the repository: the read is labelled with the rule's labels, and an environment read whose key is
// the member read (KeyIsMember: process.env.X, Vite's import.meta.env.X) names that member as its literal key. The
// lookup is recorded under the member's key and its type's every-member key (catalog.Catalog.Member), hits and
// misses. A read is Exact when its member is named exactly (the op's provenance), Open otherwise.
func (l *linker) member(f *fn, i int, s sym) {
	if l.cat == nil || s.pkg == "" || s.recv == "" || s.name == "" {
		return
	}
	if s = l.publishedMember(s); l.lk.repo[s.pkg] || s.recv == "" {
		return
	}
	m := catalog.Member{Pkg: s.pkg, Type: s.recv, Name: s.name}
	for _, k := range []catalog.Member{m, {Pkg: s.pkg, Type: s.recv}} {
		key := catalog.Key(k.String())
		l.lookups[key] = l.cat.Digest(key)
	}
	r := l.cat.Member(m)
	if r == nil {
		return
	}
	compl := f.body.Ops.Prov[i].Compl
	if compl != model.CompletenessExact {
		compl = model.CompletenessOpen
	}
	ref := r.RuleRef()
	keyed := false
	for _, w := range r.Wiring {
		keyed = keyed || w.Kind == catalog.WireConfigEnv && w.KeyIsMember
	}
	l.input(f, i, r)
	for _, k := range r.Labels {
		lb := &l.out.Labels
		lb.Callable, lb.Op, lb.Kind = append(lb.Callable, f.key), append(lb.Op, uint32(i)), append(lb.Kind, k)
		lb.Framework, lb.Rule, lb.Compl = append(lb.Framework, ref.Framework), append(lb.Rule, ref.Rule), append(lb.Compl, compl)
		lf := labelFact{lib: s.pkg, param: model.NoIndex, arg: model.NoIndex}
		if k == model.LabelEnvRead && keyed {
			lf.hasKey, lf.state, lf.text = true, model.KeyStateLiteral, s.name
		}
		l.labels = append(l.labels, lf)
		l.counts.Add(run.CountCatalogueLabels, k.String(), 1)
	}
}

// packageVar applies the catalogue's rule of a library's package variable (a member rule with no type, os.Args) to
// op i of body f, a read of variable s declared outside the repository: the read's input source (input). The lookup
// is recorded under the variable's key, hit or miss.
func (l *linker) packageVar(f *fn, i int, s sym) {
	if s.recv != "" {
		l.member(f, i, s) // a member read by its own name: import { env } from 'node:process'
		return
	}
	if l.cat == nil || s.pkg == "" || s.name == "" {
		return
	}
	if s = l.publishedMember(s); l.lk.repo[s.pkg] || s.recv != "" {
		return
	}
	m := catalog.Member{Pkg: s.pkg, Name: s.name}
	key := catalog.Key(m.String())
	l.lookups[key] = l.cat.Digest(key)
	if r := l.cat.Member(m); r != nil {
		l.input(f, i, r)
	}
}

// inputRead is a read op whose value a member rule states comes from outside the program (MemberRule.Input).
type inputRead struct {
	callable model.KeyHash
	op       uint32
	source   model.InputSource
}

// input records the input source rule r states for the read op i of body f, when it states one.
func (l *linker) input(f *fn, i int, r *catalog.MemberRule) {
	if r.Input != model.InputInvalid {
		l.inputs = append(l.inputs, inputRead{callable: f.key, op: uint32(i), source: r.Input})
	}
}

// opaqueLibrary names the callee of an opaque call of an unresolved package's member by the exact identity the call
// writes: a call row to that name (Open, MissingDependency). A callee the catalogue rules has one, so summaries can
// join its catalogue summary; so has a package-level function (the import path and the name the call writes are its
// identity whether or not its package was read), so what names the function (an advisory) finds its callers. A
// method of an unresolved package's type that no rule names has none: its receiver type is not established.
func (l *linker) opaqueLibrary(f *fn, i int) {
	b := f.body
	a := uint32(b.Ops.A[i])
	if a >= uint32(len(b.Opaques.Sym)) || b.Opaques.Sym[a] == model.NoSym {
		return
	}
	s := f.tab.sym(b.Opaques.Sym[a])
	if s.pkg == "" || s.name == "" || l.lk.repo[s.pkg] {
		return
	}
	l.opaqueLibs = append(l.opaqueLibs, opaqueLibrary{callable: f.key, op: uint32(i), pkg: s.pkg})
	ruled := l.library(f, i, catalog.Callee{Pkg: s.pkg, Recv: s.recv, Name: s.name}, model.CompletenessOpen)
	if !ruled && s.recv != "" {
		return
	}
	t := target{ext: unitID{path: s.pkg, kind: model.LinkUnitMissing}, key: externalKey(s.pkg, s.recv, s.name), recv: s.recv, name: s.name}
	l.add(edge{kind: model.EdgeKStatic, src: self(f, uint32(i)), dst: l.ref(t, 0), aux: modeAux(model.CallMode(b.Ops.Sub[i])),
		prov: open, reason: model.ReasonMissingDependency})
	if ruled {
		l.counts.Add(run.CountCatalogueOpaqueByName, "", 1)
	}
}

// tags records the struct field tags of the unit's declarations under keys a catalogue tag rule names, and the
// lookup of every tag key the unit's fields use (hits and misses).
func (l *linker) tags(parts []*partView) {
	if l.cat == nil {
		return
	}
	var files []uint32
	byFile := map[uint32]*model.FileFragment{}
	for _, pv := range parts {
		for k, fr := range pv.files {
			byFile[k], files = fr, append(files, k)
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i] < files[j] })
	for _, k := range files {
		FragmentTags(byFile[k], func(tagKey string) bool {
			key := catalog.Key("tag:" + tagKey)
			l.lookups[key] = l.cat.Digest(key)
			_, ok := l.cat.Tag(tagKey)
			return ok
		}, func(typ, field model.KeyHash, tagKey, value string) {
			rule, _ := l.cat.Tag(tagKey)
			// a name the tag binds is its value up to the first comma (the options follow); a default is the whole
			// value (envDefault:"a,b" is the value a,b)
			name := value
			if tagRole(rule) != model.TagDefault {
				name, _, _ = strings.Cut(value, ",")
			}
			ref := rule.RuleRef()
			tg := &l.out.Tags
			tg.Type, tg.Field = append(tg.Type, typ), append(tg.Field, field)
			tg.Key, tg.Value = append(tg.Key, l.in.Intern(tagKey)), append(tg.Value, l.in.Intern(name))
			tg.Framework, tg.Rule = append(tg.Framework, ref.Framework), append(tg.Rule, ref.Rule)
			tg.Role = append(tg.Role, tagRole(rule))
			l.tagFacts = append(l.tagFacts, tagFact{file: k, env: rule.Config == model.ConfigEnv &&
				(tagRole(rule) == model.TagName || tagRole(rule) == model.TagPrefix)})
			l.counts.Add(run.CountStructTags, tagKey, 1)
		})
	}
}

// tagRole is what a tag under rule says of its field: the rule's role, the field's name for a rule that states none.
func tagRole(rule *catalog.TagRule) model.TagRole {
	if rule.Role == model.TagRoleInvalid {
		return model.TagName
	}
	return rule.Role
}

// FragmentTags calls f with the struct tags of a file fragment's named struct types' own named fields, as the
// language parsed them into attributes, in declaration order: per tag whose key ruled accepts (a catalogue tag rule
// names it), the type's and the field's declaration keys, the tag key and its whole value.
func FragmentTags(fr *model.FileFragment, ruled func(tagKey string) bool, f func(typ, field model.KeyHash, tagKey, value string)) {
	d, a := &fr.Decls, &fr.Attributes
	for x, kind := range a.Kind {
		fi := a.Target[x]
		if kind != model.AttributeStructTag || fi == model.NoDecl || d.Kind[fi] != model.DeclField ||
			model.FieldKind(d.Sub[fi]) != model.FieldNamed || d.Name[fi] == model.NoStr {
			continue
		}
		ti := d.Parent[fi]
		if ti == model.NoDecl || d.Kind[ti] != model.DeclTypeDecl {
			continue
		}
		if t := d.Type[ti]; t == model.NoType || int(t) >= len(fr.Types.Kind) || fr.Types.Kind[t] != model.TypeStruct {
			continue
		}
		tagKey, value := fr.Strings.At(a.Key[x]), ""
		if a.Value[x] != model.NoStr {
			value = fr.Strings.At(a.Value[x])
		}
		if !ruled(tagKey) {
			continue
		}
		f(d.Key[ti], d.Key[fi], tagKey, value)
	}
}

// lookupRecords writes the unit's lookups, sorted by key, and counts the ones a rule is looked up by.
func (l *linker) lookupRecords() {
	keys := make([]model.KeyHash, 0, len(l.lookups))
	for k := range l.lookups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return bytes.Compare(keys[i][:], keys[j][:]) < 0 })
	for _, k := range keys {
		l.out.Lookups.Key, l.out.Lookups.Digest = append(l.out.Lookups.Key, k), append(l.out.Lookups.Digest, l.lookups[k])
	}
	l.counts.Add(run.CountCatalogueKeys, "", int64(len(keys)-len(l.namesRead)))
	l.counts.Add(run.CountPublishedNames, "", int64(len(l.namesRead)))
}

// lookupsCurrent reports whether every catalogue key a link unit recorded still names the rules it saw.
func lookupsCurrent(cat *catalog.Catalog, lk *model.OutputLookups) bool {
	if cat == nil {
		return len(lk.Key) == 0
	}
	for i, k := range lk.Key {
		if cat.Digest(k) != lk.Digest[i] {
			return false
		}
	}
	return true
}

// repositoryRuled applies, at call op i of a repository declaration t (row dst), the catalogue entries keyed on t's
// identity — its build unit's path, its receiver and name, as the catalogue keys a library (a vendored copy of a
// library is translated as repository code, class Vendored) — for what a body cannot give: the call's labels, and
// the methods its registrations call on operands (registeredMethods: entries). The call's name row then marks the
// callee ruled for derive across, which applies the entries' wiring and effect roles at the call (links.go
// Ruled). Value hops are never taken from a rule here: the indexed body states them. The lookup is one of the unit's
// (a rule added or removed redoes it), hit or miss.
func (l *linker) repositoryRuled(f *fn, i int, t target, dst model.FullRef, args []model.Operand, recv uint32) {
	if l.cat == nil {
		return
	}
	callee := t.callee(l.lk.unitID(t.unit).path)
	if !l.library(f, i, callee, model.CompletenessExact) {
		return
	}
	l.names[[2]any{dst.Unit, dst.Key}] = declName{recv: t.recv, name: t.name, overload: t.overload}
	l.tiers[[2]any{dst.Unit, dst.Key}] = model.TierKnown
	l.registeredMethods(f, i, callee, args, recv, model.CompletenessExact)
}

// ruledStubs replaces each target of ts that is a library slice's callable (ExportLibrary) the catalogue has rules of
// by the external library declaration of its identity (the rule is used, whether or
// not the slice imported its body for the fact's comparison): the call is linked as any library call, and derive
// across applies the rule's value hops, labels and roles there. A callee without a rule keeps its target (its body,
// or its stub, Open LibraryBodyNotImported).
func (l *linker) ruledStubs(ts []target, s sym) []target {
	if l.cat == nil {
		return ts
	}
	if len(ts) == 0 && l.lk.repo[s.pkg] {
		// A name of one of the run's units that no callable of it declares: a library slice's variable of a function
		// type (`var json: typeof bodyParser.json`). Ruled under its published name, the call is that library call.
		c := catalog.Callee{Pkg: s.pkg, Recv: s.recv, Name: s.catalogueName()}
		if pub := l.cat.Named(c); pub.Pkg != s.pkg && len(l.rules(c).Entries) > 0 {
			return []target{libraryTarget(pub.Pkg, sym{kind: s.kind, pkg: pub.Pkg, recv: pub.Recv, name: pub.Name})}
		}
		return ts
	}
	for n, t := range ts {
		if !t.repo {
			continue
		}
		pkg := l.lk.unitID(t.unit).path
		// a library slice's callable, or its variable of a function or callable type the call calls (@types/jest's
		// `declare var it: jest.It`, an injected global): the rules of its identity are the call's
		if l.lk.r.Exports.Flags[t.row]&model.ExportLibrary == 0 && (l.lk.r.Exports.Kind[t.row] != model.DeclVariable || !l.libraryPackage(pkg)) {
			continue
		}
		callee := t.callee(pkg)
		if len(l.rules(callee).Entries) == 0 {
			continue
		}
		_, _, ver, versioned := lang.LibraryOfRunPath(l.lk.str(l.lk.r.Units.Dir[t.unit]))
		if versioned {
			l.sliceVersion(pkg, ver)
		}
		if pub := l.cat.Named(callee); pub.Pkg != pkg {
			// The slice declares under its file's identity and the rules name the callee's published one
			// (catalog.Published), or its package identity carries its directory and the rules name its import path
			// (model.PackageID): the call is the library call of the name the rules use, as it is when the library is
			// not read from source.
			if versioned {
				l.sliceVersion(pub.Pkg, ver)
			}
			ts[n] = libraryTarget(pub.Pkg, sym{kind: s.kind, pkg: pub.Pkg, recv: pub.Recv, name: pub.Name})
			continue
		}
		ts[n] = libraryTarget(pkg, s)
	}
	return ts
}

// libraryTarget is the external library declaration of s in package pkg: a library call, linked by its identity.
func libraryTarget(pkg string, s sym) target {
	return target{ext: unitID{path: pkg, kind: model.LinkUnitLibrary}, key: externalKey(pkg, s.recv, s.catalogueName()),
		recv: s.recv, name: s.name, overload: s.overload}
}

// libraryFlags are the export flags of a library slice's declaration: ExportLibrary on every callable of a library
// unit; ExportBodyNotImported on a declaration the slice leaves open (DeclBodyNotImported): a callable whose body is
// not imported, or a variable or field whose accessors may be in such bodies.
func libraryFlags(k model.DeclKind, f model.DeclFlags, origin model.CodeOrigin) uint32 {
	var out uint32
	if origin == model.CodeOriginLibrary && k == model.DeclCallable {
		out |= model.ExportLibrary
	}
	if f&model.DeclBodyNotImported != 0 && (k == model.DeclCallable || k == model.DeclVariable || k == model.DeclField) {
		out |= model.ExportBodyNotImported
	}
	return out
}

// ruledMethod reports whether the catalogue has rules of library method s: a call of it applies them, by its
// identity, rather than dispatching over the repository's subtypes of its type (model.SymNominal) — the rule states
// what the method does, the methods it calls among it (catalog.Callback.Match).
func (l *linker) ruledMethod(s sym) bool {
	return l.cat != nil && len(l.rules(catalog.Callee{Pkg: s.pkg, Recv: s.recv, Name: s.catalogueName()}).Entries) > 0
}

// ruledLibraryMethod reports whether s names a method of a library interface of the run the catalogue has rules of:
// its call is a library call that applies the rules, as the call of the same method of a library
// outside the run is — not a dispatch over the run's implementers. A library interface of the run is one a library
// slice's unit declares, or one the run publishes under another identity (catalog.Canonical: only library code is
// published, an npm package's declarations read from the checkout's node_modules) — its member called as a method
// either way, a function-typed property included (Fastify's FastifyInstance#get: `get: RouteShorthandMethod`), which
// no method row of the interface lists and so no dispatch node would name.
func (l *linker) ruledLibraryMethod(s sym) bool {
	if l.cat == nil {
		return false
	}
	c := catalog.Callee{Pkg: s.pkg, Recv: s.recv, Name: s.catalogueName()}
	if !l.libraryPackage(s.pkg) && l.cat.Canonical(c).Pkg == s.pkg {
		return false
	}
	return len(l.rules(c).Entries) > 0
}

// dependencySlice reports whether package pkg is a dependency's library slice: a library unit of a module other than
// the standard library (whose interfaces the repository's surfaces list, as before the slice).
func (l *linker) dependencySlice(pkg string) bool {
	if !l.libraryPackage(pkg) {
		return false
	}
	u := &l.lk.r.Units
	for i := range u.Path {
		if u.Kind[i] == model.LinkUnitRepo && l.lk.str(u.Path[i]) == pkg {
			if _, mod, _, ok := lang.LibraryOfRunPath(l.lk.str(u.Dir[i])); ok {
				return mod != catalog.StandardModule
			}
		}
	}
	return false
}

// libraryPackage reports whether a unit of library slice code (a library run path, lang.LibraryOfRunPath) declares
// package pkg; the slice's version is then the one pkg's rules are looked up at.
func (l *linker) libraryPackage(pkg string) bool {
	if lib, ok := l.libPkgs[pkg]; ok {
		return lib
	}
	u := &l.lk.r.Units
	lib := false
	for i := range u.Path {
		if u.Kind[i] == model.LinkUnitRepo && l.lk.str(u.Path[i]) == pkg {
			if _, _, ver, ok := lang.LibraryOfRunPath(l.lk.str(u.Dir[i])); ok {
				lib = true
				l.sliceVersion(pkg, ver)
				break
			}
		}
	}
	l.libPkgs[pkg] = lib
	return lib
}
