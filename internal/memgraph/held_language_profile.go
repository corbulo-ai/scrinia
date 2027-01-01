package memgraph

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// dialectRow is one row of the generation's dialect table (store.DialectTable): a dialect's name and its profile.
type dialectRow struct {
	name    string
	profile model.Profile
}

// profileOf is the profile the code of file node n follows and the name it is declared under: its dialect's, where
// its language says which dialect the file is written in (store.FileTable.Dialect), else its language's. ok is
// false for a file that holds no code of a language in the generation: one no unit publishes (a file no language
// claims; a language's module file, which its path names no dialect for), and a data format's file.
func (gr *Graph) profileOf(n uint32) (name string, p model.Profile, ok bool) {
	if !unitCounted(gr, n) {
		return "", model.Profile{}, false
	}
	l, claimed := gr.languageOf(n)
	if !claimed || gr.langFormat[l] {
		return "", model.Profile{}, false
	}
	name, claimed = gr.langNames[l]
	if !claimed {
		return "", model.Profile{}, false
	}
	if d := gr.g.Manifest.Files.Dialect; int(n-gr.fileBase) < len(d) && d[n-gr.fileBase] != model.NoIndex {
		row := gr.dialects[d[n-gr.fileBase]]
		return row.name, row.profile, true
	}
	return name, gr.langProfiles[l], true
}

// profileAttr is the held attribute of one row of the language profile: the value the file's profile states for
// it, none where it states none.
func profileAttr[T interface {
	~uint8
	fmt.Stringer
	Valid() bool
}](name string, vals []T, of func(model.Profile) T) *heldAttr {
	return &heldAttr{Name: name, Carriers: kinds(KindFile), Vocab: enumVocab(vals),
		Valid: func(v uint32) bool { return T(v).Valid() },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			// the zero value is "not stated": no value; any other stored number is visited, so one the model does
			// not define fails the load (Valid)
			if _, p, ok := gr.profileOf(n); ok && of(p) != 0 {
				visit(uint32(of(p)))
			}
		}}
}

// The held attributes of the language profile, on file nodes: what the language of the file's code
// does where languages differ, one attribute per row, as the language's package declared it when the generation was
// written (store.LanguageTable.Profile, store.DialectTable). A row the package states nothing for has no value: a
// rule reading it does not look at that code. languageProfileName is the name the profile is declared under (the
// language's, or the dialect's the file is compiled as); a generation written before profiles were recorded holds
// none (languageProfileRecorded no). A file no unit publishes, and a data format's, has none of them.
func init() {
	registerAttrs(
		profileAttr("languageProfileWholeNumbers", model.WholeNumbersValues(), func(p model.Profile) model.WholeNumbers { return p.WholeNumbers }),
		profileAttr("languageProfileNothing", model.NothingValues(), func(p model.Profile) model.Nothing { return p.Nothing }),
		profileAttr("languageProfileTypeExcludesNothing", model.TypeExcludesNothingValues(), func(p model.Profile) model.TypeExcludesNothing { return p.TypeExcludesNothing }),
		profileAttr("languageProfileMissingRead", model.MissingReadValues(), func(p model.Profile) model.MissingRead { return p.MissingRead }),
		profileAttr("languageProfileFailure", model.FailureTravelsValues(), func(p model.Profile) model.FailureTravels { return p.Failure }),
		profileAttr("languageProfileTruth", model.TruthValues(), func(p model.Profile) model.Truth { return p.Truth }),
		profileAttr("languageProfileOperatorRunsCode", model.OperatorRunsCodeValues(), func(p model.Profile) model.OperatorRunsCode { return p.OperatorRunsCode }),
		profileAttr("languageProfileTurns", model.TurnsValues(), func(p model.Profile) model.Turns { return p.Turns }),
		profileAttr("languageProfileRelease", model.ReleaseValues(), func(p model.Profile) model.Release { return p.Release }),
		profileAttr("languageProfileAliasing", model.AliasingValues(), func(p model.Profile) model.Aliasing { return p.Aliasing }),
		profileAttr("languageProfileOmittedParameter", model.OmittedParameterValues(), func(p model.Profile) model.OmittedParameter { return p.OmittedParameter }),
		profileAttr("languageProfileWithoutResult", model.WithoutResultValues(), func(p model.Profile) model.WithoutResult { return p.WithoutResult }),
		profileAttr("languageProfileCharacterWidth", model.CharacterWidthValues(), func(p model.Profile) model.CharacterWidth { return p.CharacterWidth }),
		profileAttr("languageProfileSubtypes", model.SubtypesValues(), func(p model.Profile) model.Subtypes { return p.Subtypes }),
		profileAttr("languageProfileVariableAddress", model.VariableAddressValues(), func(p model.Profile) model.VariableAddress { return p.VariableAddress }),
		&heldAttr{Name: "languageProfileName", Carriers: kinds(KindFile), Key: func(gr *Graph, n uint32) (string, bool) {
			name, _, ok := gr.profileOf(n)
			return name, ok
		}},
		&heldAttr{Name: "languageProfileRecorded", Carriers: kinds(KindFile), Key: func(gr *Graph, n uint32) (string, bool) {
			if _, _, ok := gr.profileOf(n); !ok {
				return "", false
			}
			if gr.langProfiles == nil {
				return "no", true
			}
			return "yes", true
		}})
}
