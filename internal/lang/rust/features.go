package rust

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/featureset"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What turns the features of the checkout's packages on: the [features] of each, and what its dependencies
// on other packages of the checkout ask of those.

// depPrefix starts the entry of a feature that asks for an optional dependency, and names no feature.
const depPrefix = "dep:"

// featuresOf are the features of package pk with what each enables: those of its [features], and one for each optional dependency that no
// feature names with dep:.
func featuresOf(pk *pkg) map[string][]string {
	out, named := map[string][]string{}, map[string]bool{}
	for f, enables := range pk.m.file.Features {
		out[f] = enables
		for _, e := range enables {
			if d, is := strings.CutPrefix(e, depPrefix); is {
				named[d] = true
			}
		}
	}
	for i := range pk.deps {
		if d := &pk.deps[i]; d.spec.Optional && !named[d.key] {
			if _, stated := out[d.key]; !stated {
				out[d.key] = []string{depPrefix + d.key}
			}
		}
	}
	return out
}

// features writes the rows of every package that reads.
func (b *moduleRows) features(p *plan) {
	has := map[string]map[string][]string{} // by package directory
	for _, pk := range p.pkgs {
		if pk.err == "" {
			has[pk.m.dir] = featuresOf(pk)
		}
	}
	anyOf := map[string]bool{} // packages a workspace puts in a registry's place: what is outside the checkout may ask for any
	for _, w := range p.workspaces {
		if w.root.err == "" {
			for _, dir := range p.patchedBy(w.root) {
				anyOf[dir] = true
			}
		}
	}
	for _, pk := range p.pkgs {
		if own := has[pk.m.dir]; own != nil {
			b.featuresOf(p, pk, own, has)
			if anyOf[pk.m.dir] {
				self := b.repo[pk.m.dir]
				b.feature(featureRow{module: self, to: self, why: model.ReasonOutsideCode})
			}
		}
	}
}

// featureRow is a row of FeatureLinks before it is written.
type featureRow struct {
	module, to        uint32
	feature, with, on string
	unit              string
	as                string // the name module calls to by, where it is not its own
	host, tests       bool
	line              uint32
	why               model.Reason
}

func (b *moduleRows) feature(r featureRow) {
	bit := map[bool]uint8{true: 1}
	compl := model.CompletenessExact
	if r.why != model.ReasonInvalid {
		compl = model.CompletenessOpen
	}
	t := &b.f.Features
	t.Module, t.To, t.Feature = append(t.Module, r.module), append(t.To, r.to), append(t.Feature, b.str(r.feature))
	t.With, t.On, t.Host = append(t.With, b.str(r.with)), append(t.On, b.str(r.on)), append(t.Host, bit[r.host])
	t.Unit = append(t.Unit, b.str(r.unit))
	t.As, t.Tests, t.Line = append(t.As, b.str(r.as)), append(t.Tests, bit[r.tests]), append(t.Line, r.line)
	t.Compl, t.Reason = append(t.Compl, compl), append(t.Reason, r.why)
}

// featuresOf writes the rows of package pk, whose features are own; has are those of every package.
func (b *moduleRows) featuresOf(p *plan, pk *pkg, own map[string][]string, has map[string]map[string][]string) {
	self := b.repo[pk.m.dir]
	if pk.m.procMacro() {
		b.feature(featureRow{module: self, to: self, host: true})
	}
	if pk.lib >= 0 {
		b.feature(featureRow{module: self, to: model.NoIndex, unit: p.units[pk.lib].id})
	}
	// to is the row of what dependency d does for its package, false for one that is no package of the checkout.
	to := func(d *dep, r featureRow) (featureRow, bool) {
		on := p.pkgByDir[d.path]
		if on == nil || on.m.pkg == nil || on.err != "" || d.outside || d.path == "" && d.spec.Path == "" && d.patch == nil {
			return r, false
		}
		r.module, r.to, r.host, r.tests = self, b.repo[d.path], d.group == groupBuild || on.m.procMacro(), d.group == groupDev
		if d.key != on.m.pkg.Name {
			r.as = d.key
		}
		if d.platform != "" {
			r.why = model.ReasonBuildModeDependent
		}
		return r, true
	}
	for _, f := range sortedNames(own) {
		line := keyLine(pk.m.raw, []string{"features", f})
		b.feature(featureRow{module: self, to: model.NoIndex, feature: f, line: line})
		for _, e := range own[f] {
			key, feature, two := strings.Cut(e, "/")
			if !two {
				b.feature(featureRow{module: self, to: self, feature: f, on: e, line: line})
				continue
			}
			key, weak := strings.CutSuffix(key, "?")
			optional, why := false, model.ReasonBuildModeDependent // of one for some machines alone
			for i := range pk.deps {
				d := &pk.deps[i]
				if d.key != key {
					continue
				}
				optional = optional || d.spec.Optional
				if d.spec.Optional && d.platform == "" {
					why = model.ReasonInvalid
				}
				r := featureRow{feature: f, on: feature, line: line}
				if d.spec.Optional && weak {
					r.with = depPrefix + key
				}
				if r, ok := to(d, r); ok && hasFeature(has[d.path], feature) {
					b.feature(r)
				}
			}
			if optional && !weak {
				b.feature(featureRow{module: self, to: self, feature: f, on: depPrefix + key, line: line, why: why})
				if hasFeature(own, key) {
					b.feature(featureRow{module: self, to: self, feature: f, on: key, line: line, why: why})
				}
			}
		}
	}
	for i := range pk.deps {
		d := &pk.deps[i]
		r, ok := to(d, featureRow{})
		if !ok {
			continue
		}
		if d.spec.Optional {
			r.feature = depPrefix + d.key
		}
		r.line = keyLine(pk.m.raw, []string{map[group]string{groupNormal: "dependencies", groupDev: "dev-dependencies", groupBuild: "build-dependencies"}[d.group], d.key})
		b.feature(r)
		on := slices.Clone(d.spec.Features)
		if !d.spec.Bare {
			on = append(on, model.UsualFeature)
		}
		for _, f := range on {
			if hasFeature(has[d.path], f) {
				r.on = f
				b.feature(r)
			}
		}
	}
}

func hasFeature(of map[string][]string, f string) bool {
	_, ok := of[f]
	return ok
}

// links are the rows written so far.
func (b *moduleRows) links() *featureset.Links {
	return featureset.Read(&b.f.Features, b.text)
}

// text is a string of the portion, "" for NoStr.
func (b *moduleRows) text(x model.StrIx) string {
	if x == model.NoStr {
		return ""
	}
	return b.f.Strings.At(x)
}

// root is the manifest a command in the package's directory takes its settings from: its workspace's, or its own.
func (pk *pkg) root() *manifest {
	if pk.ws != nil {
		return pk.ws
	}
	return pk.m
}

// usualFeatures tells of a feature of package pk whether a build in its directory that names none has it.
func (b *moduleRows) usualFeatures(links *featureset.Links, pk *pkg) func(feature string) featureset.State {
	version, _ := resolverOf(pk.root())
	self := b.repo[pk.m.dir]
	build, _ := links.Of(featureset.Ask{Modules: []uint32{self}, Current: self, Joined: version == firstResolver}, func(m uint32) string { return b.text(b.f.Modules.Name[m]) })
	return func(feature string) featureset.State { return build.Has(self, feature) }
}

// in is whether c holds in a build that has the features has tells (featureset.Under).
func (c *cond) in(has func(feature string) featureset.State) model.InBuild {
	if c == nil {
		return model.InBuildIn
	}
	kids := make([]model.InBuild, len(c.kids))
	for i, k := range c.kids {
		kids[i] = k.in(has)
	}
	return featureset.Under(c.op, c.atom, kids, has)
}
