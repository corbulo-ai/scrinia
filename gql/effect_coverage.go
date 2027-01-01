package gql

import (
	"context"
	"fmt"
	"regexp"
	"slices"
)

// languageCoverage is a language's effect coverage: the effects its catalogue labels at all, and whether the
// generation recorded them (a generation written before they were stored did not).
type languageCoverage struct {
	effects  []string
	recorded bool
	// events are the synchronisation event kinds its catalogue and own constructs state at all; eventsRecorded whether
	// the generation recorded them
	events         []string
	eventsRecorded bool
	// code: whether the language's files hold any function (no: a data format, which no effect or event question
	// looks at)
	code bool
}

// effectCoverage is the effect coverage of the languages of the files w selects, by language (the held
// languageEffects attribute of a file of each).
func (e *Engine) effectCoverage(ctx context.Context, w when) (map[string]languageCoverage, error) {
	f, err := findStep([]string{"file"}, w)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{f})
	if err != nil {
		return nil, err
	}
	out := map[string]languageCoverage{}
	for _, n := range wrap(s).results() {
		l := attr(n, "language")
		if l == "" {
			continue
		}
		if _, ok := out[l]; ok {
			continue
		}
		effects, events := attrs(n, "languageEffects"), attrs(n, "languageEvents")
		slices.Sort(effects)
		slices.Sort(events)
		out[l] = languageCoverage{effects: effects, recorded: attr(n, "languageEffectsRecorded") == "yes",
			events: events, eventsRecorded: attr(n, "languageEventsRecorded") == "yes", code: attr(n, "languageHoldsCode") == "yes"}
	}
	return out, nil
}

// overviewCoverage is Overview.effectCoverage: each language of the repository's files with the effects its
// catalogue labels at all.
func (e *Engine) overviewCoverage(ctx context.Context) ([]*obj, error) {
	cov, err := e.effectCoverage(ctx, when{})
	if err != nil {
		return nil, err
	}
	langs := make([]string, 0, len(cov))
	for l := range cov {
		langs = append(langs, l)
	}
	slices.Sort(langs)
	out := make([]*obj, 0, len(langs))
	for _, l := range langs {
		o := newObj("EffectCoverage")
		o.vals["language"], o.vals["effects"], o.vals["recorded"] = l, orEmpty(cov[l].effects), cov[l].recorded
		o.vals["events"], o.vals["eventsRecorded"] = orEmpty(cov[l].events), cov[l].eventsRecorded
		out = append(out, o)
	}
	return out, nil
}

// profileRows are the rows of the language profile: each field of LanguageProfile with the held attribute of a
// file that states it (memgraph held_language_profile.go).
var profileRows = []struct{ field, attr string }{
	{"wholeNumbers", "languageProfileWholeNumbers"},
	{"nothing", "languageProfileNothing"},
	{"typeExcludesNothing", "languageProfileTypeExcludesNothing"},
	{"missingRead", "languageProfileMissingRead"},
	{"failure", "languageProfileFailure"},
	{"truth", "languageProfileTruth"},
	{"operatorRunsCode", "languageProfileOperatorRunsCode"},
	{"turns", "languageProfileTurns"},
	{"release", "languageProfileRelease"},
	{"aliasing", "languageProfileAliasing"},
	{"omittedParameter", "languageProfileOmittedParameter"},
	{"withoutResult", "languageProfileWithoutResult"},
	{"characterWidth", "languageProfileCharacterWidth"},
	{"variableAddress", "languageProfileVariableAddress"},
	{"subtypes", "languageProfileSubtypes"},
}

// overviewProfile is Overview.languageProfile: one row per profile the repository's files of code follow (the held
// languageProfileName of a file of each), by name. A file that carries none (no language claims it, or a data
// format does) gives no row.
func (e *Engine) overviewProfile(ctx context.Context) ([]*obj, error) {
	f, err := findStep([]string{"file"}, when{})
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{f})
	if err != nil {
		return nil, err
	}
	rows := map[string]*obj{}
	var names []string
	for _, n := range wrap(s).results() {
		name := attr(n, "languageProfileName")
		if name == "" || rows[name] != nil {
			continue
		}
		o := newObj("LanguageProfile")
		o.vals["language"], o.vals["recorded"] = name, attr(n, "languageProfileRecorded") == "yes"
		for _, r := range profileRows {
			o.vals[r.field] = nil
			if v := attr(n, r.attr); v != "" {
				o.vals[r.field] = v
			}
		}
		rows[name] = o
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]*obj, 0, len(names))
	for _, name := range names {
		out = append(out, rows[name])
	}
	return out, nil
}

// effectGaps are the gaps of an operations answer asking for effects: one per language of the files in its scope
// (path prefix in, language) whose catalogue labels none of an effect asked (not_modelled, LanguageStatesNone) or
// whose coverage the generation did not record (NotBuilt). Such an answer never reads "0, complete" where the
// language's code is not looked at for the effect.
func (e *Engine) effectGaps(ctx context.Context, effects []string, in, language string) ([]*obj, error) {
	w := when{}
	if in != "" {
		names(w, nameOf("path", "^"+regexp.QuoteMeta(in)))
	}
	if language != "" {
		w["language"] = []string{language}
	}
	cov, err := e.effectCoverage(ctx, w)
	if err != nil {
		return nil, err
	}
	langs := make([]string, 0, len(cov))
	for l := range cov {
		langs = append(langs, l)
	}
	slices.Sort(langs)
	var out []*obj
	for _, l := range langs {
		c := cov[l]
		if !c.code {
			continue // a data format's files hold no operation
		}
		for _, x := range effects {
			if c.recorded && slices.Contains(c.effects, x) {
				continue
			}
			g := newObj("Gap")
			g.vals["kind"], g.vals["place"], g.vals["at"] = "not_modelled", nil, l
			if c.recorded {
				g.vals["reason"] = "LanguageStatesNone"
				g.vals["read"] = fmt.Sprintf("%s's catalogue labels no %s: its operations are not looked at for it (not seen, not absent)", l, x)
			} else {
				g.vals["reason"] = "NotBuilt"
				g.vals["read"] = fmt.Sprintf("the generation does not record which effects %s's catalogue labels", l)
			}
			out = append(out, g)
		}
	}
	return out, nil
}
