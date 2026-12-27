package link

import (
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/featureset"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// featureSet is what one program is built from, with the features that are on. row is its set in the record, NoIndex until a build with it
// is stored.
type featureSet struct {
	rows []featureset.Row
	row  uint32
}

// store puts the set into record r, once, and returns which it is there.
func (s *featureSet) store(r *model.StartRecord, in *model.Interner) uint32 {
	if s == nil {
		return model.NoIndex
	}
	t := &r.Features
	if s.row != model.NoIndex {
		return s.row
	}
	s.row = 0
	if n := len(t.Set); n > 0 {
		s.row = t.Set[n-1] + 1
	}
	bit := map[bool]uint8{true: 1}
	for _, x := range s.rows {
		feature := model.NoStr
		if x.Feature != "" {
			feature = in.Intern(x.Feature)
		}
		t.Set, t.Module, t.Host = append(t.Set, s.row), append(t.Module, x.Module), append(t.Host, bit[x.Host])
		t.Feature, t.Open = append(t.Feature, feature), append(t.Open, bit[x.State != featureset.On])
	}
	return s.row
}

// build is the build ask asks for, nil where a feature it names is in no module it is asked of. Each is worked out once.
func (x *startModules) build(ask featureset.Ask) *featureset.Build {
	key := fmt.Sprintf("%v", ask)
	b, ok := x.asked[key]
	if !ok {
		if b, ok = x.links.Of(ask, func(m uint32) string { return x.name[m] }); !ok {
			b = nil
		}
		x.asked[key] = b
	}
	return b
}

// set is what a program of module is built from in b, one for all whose rows are equal; nil for no b.
func (x *startModules) set(b *featureset.Build, module uint32, example bool) *featureSet {
	if b == nil {
		return nil
	}
	of := setOf{b, module, example}
	if s, ok := x.setsOf[of]; ok {
		return s
	}
	rows := b.Parts([]uint32{module}, example)
	key := fmt.Sprintf("%v", rows)
	s := x.sets[key]
	if s == nil {
		s = &featureSet{rows: rows, row: model.NoIndex}
		x.sets[key] = s
	}
	x.setsOf[of] = s
	return s
}

// setOf names what the programs, or the examples, of a module are built from.
type setOf struct {
	build   *featureset.Build
	module  uint32
	example bool
}

// features are what call c turns on in modules, those it builds; module is the one whose manifest is the nearest, root the root it is built
// with. whole is false where that is not all, or not known to be: gap is told why.
func (r *scripter) features(c *catalog.BuildCall, module, root uint32, modules []uint32, gap func(model.Reason, string)) (b *featureset.Build, whole bool) {
	f, m := c.Form, r.files.modules
	if f.SetsSetting == "" {
		return nil, false
	}
	const which = "which features are on: "
	how := m.settings[m.manifest[root]][f.SetsSetting]
	if len(how) == 0 {
		gap(model.ReasonConfiguration, which+"what the workspace says of how they are worked out was not read")
		return nil, false
	}
	ask := featureset.Ask{Modules: modules, Current: model.NoIndex, All: c.EveryFeature, Bare: c.Bare, Examples: c.Shown || len(c.Examples) > 0, Joined: how[0] == f.OneSet}
	if module != root || slices.Contains(m.built[root], module) || len(m.roots[module]) == 0 {
		ask.Current = module
	}
	whole = true
	for _, w := range c.Features {
		text, argument, ok := r.word(w)
		if !ok {
			gap(model.ReasonUnexpandedMacro, which+w.Text+" is not known")
			whole = false
			continue
		}
		if argument {
			given := text
			if given == "" {
				given = "none"
			}
			gap(model.ReasonUnexpandedMacro, which+given+" is what "+w.Text+" is unless who builds gives another")
		}
		ask.Features = append(ask.Features, strings.FieldsFunc(text, func(c rune) bool { return c == ',' || c == ' ' })...)
	}
	if b = m.build(ask); b == nil {
		gap(model.ReasonConfiguration, which+"no package the command builds is known to have one of "+strings.Join(ask.Features, ", "))
	}
	return b, whole && b != nil
}

// notOn is a feature program p of module asks for that b, as features returns it, is not known to turn on; "" for none.
func notOn(b *featureset.Build, p *madeOf, module uint32) string {
	for _, f := range p.features {
		if b == nil || b.Has(module, f) != featureset.On {
			return f
		}
	}
	return ""
}
