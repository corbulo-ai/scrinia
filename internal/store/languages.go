package store

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// LanguageTable is one row per language and format of the run that published the generation, sorted by id: the
// name the language package declares (lang.Language Name).
type LanguageTable struct {
	ID   []model.LanguageID
	Name []model.StrIx
	// Effects is, per language, the effect labels its catalogue's rules state at all (catalog.Catalog.Labels), one bit
	// per model.LabelKind: a label without its bit is never seen in that language's code ("not seen", not "absent").
	// Empty in a generation written before it was recorded.
	Effects []uint64
	// UnruledOpen is, per language, whether a call of its code into library code no catalogue rule describes may
	// have any effect (lang.UnruledCallsOpen): an effect question is open at such a call. Empty in a generation
	// written before it was recorded (no language's then). 1: open; 0: not.
	UnruledOpen []uint8
	// Events is, per language, the concurrency event kinds its catalogue's rules and its own constructs state at all
	// (catalog.Catalog.Events, lang.OwnEvents), one bit per model.EventKind: a language with none models no
	// synchronisation. Empty in a generation written before it was recorded.
	Events []uint64
	// BlockingIO is, per language, whether its library calls return when their work is done (lang.BlockingIO): the
	// memgraph load labels its waiting calls LabelBlocking. Empty in a generation written before it was recorded. 1: they block.
	BlockingIO []uint8
	// Format is, per id, whether it is a data format (lang.Format: its files are documents, a .env file, a SQL schema)
	// rather than a language: a format's unit publishes data entries and no code, so its absence is no part of an
	// answer over code. Empty in a generation written before it was recorded (then no id is known to be a format).
	// 1: a format; 0: a language.
	Format []uint8
	// Unset is, per language, what a field no write of an object's making sets holds (lang.UnsetFields), a
	// UnsetField. Empty in a generation written before it was recorded (then it is not stated for any).
	Unset []uint8
	// Profile is, per language, what it does where languages differ (lang.Language Profile): the rows its package
	// states, the others not stated. A format's row states none. Empty in a generation written before it was
	// recorded.
	Profile ProfileRows
}

// DialectTable is one row per dialect a language of the run declares a profile for (lang.Dialects: C and C++ of
// the one C/C++ language), by language id, then in the language's own order. A file its path or its content states
// a dialect for (CensusFile.Dialect, FileRows.Dialect) names its row (FileTable.Dialect), and its profile is the
// dialect's; every other file's is its language's.
type DialectTable struct {
	Lang    []model.LanguageID
	Name    []model.StrIx
	Profile ProfileRows
}

// LanguageName is a language's or format's id, the name its package declares, the effect labels its catalogue
// states and whether its unruled library calls leave effects open (lang.UnruledCallsOpen).
type LanguageName struct {
	ID          model.LanguageID
	Name        string
	Effects     []model.LabelKind
	UnruledOpen bool
	Events      []model.EventKind
	BlockingIO  bool
	// Format: the id is a data format's (lang.Format), not a language's.
	Format bool
	Unset  UnsetField
	// Profile is what the language does where languages differ (lang.Language Profile); Dialects its dialects
	// that state a profile of their own (lang.Dialects), in the language's order.
	Profile  model.Profile
	Dialects []DialectName
}

// DialectName is a dialect of a language: the name its package declares and its profile.
type DialectName struct {
	Name    string
	Profile model.Profile
}

// dialectKey names a dialect among the run's: its language and its name.
type dialectKey struct {
	lang model.LanguageID
	name string
}

// languageTable writes into m's language table every language and format of the run (langs), sorted by id. A
// unit row's language that langs does not name, a language named twice and an empty name are refused: the generation
// never holds a unit it cannot name the language of. (A file row of no language or format names no id the table
// holds.)
func languageTable(langs []LanguageName, m *ManifestRecord, mi *model.Interner) error {
	names := map[model.LanguageID]string{}
	effects := map[model.LanguageID]uint64{}
	unruled := map[model.LanguageID]bool{}
	events := map[model.LanguageID]uint64{}
	blockingIO := map[model.LanguageID]bool{}
	format := map[model.LanguageID]bool{}
	unset := map[model.LanguageID]UnsetField{}
	profile := map[model.LanguageID]model.Profile{}
	for _, l := range langs {
		profile[l.ID] = l.Profile
		blockingIO[l.ID] = l.BlockingIO
		format[l.ID] = l.Format
		unset[l.ID] = l.Unset
		unruled[l.ID] = l.UnruledOpen
		for _, k := range l.Events {
			if !k.Valid() {
				return fmt.Errorf("language %s states event kind %d, which no bit holds", l.Name, k)
			}
			events[l.ID] |= 1 << k
		}
		for _, k := range l.Effects {
			if !k.Valid() {
				return fmt.Errorf("language %s states effect label %d, which no bit holds", l.Name, k)
			}
			effects[l.ID] |= 1 << k
		}
		if l.Name == "" {
			return fmt.Errorf("language %d has no name", l.ID)
		}
		if n, ok := names[l.ID]; ok {
			return fmt.Errorf("language %d is named twice (%s, %s)", l.ID, n, l.Name)
		}
		names[l.ID] = l.Name
	}
	for _, l := range m.Units.Lang {
		if _, ok := names[model.LanguageID(l)]; !ok {
			return fmt.Errorf("the generation has a unit of language %d, which no language or format of the run names", l)
		}
	}
	ids := make([]model.LanguageID, 0, len(names))
	for id := range names {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		m.Languages.ID = append(m.Languages.ID, id)
		m.Languages.Name = append(m.Languages.Name, mi.Intern(names[id]))
		m.Languages.Effects = append(m.Languages.Effects, effects[id])
		var open uint8
		if unruled[id] {
			open = 1
		}
		m.Languages.UnruledOpen = append(m.Languages.UnruledOpen, open)
		m.Languages.Events = append(m.Languages.Events, events[id])
		var bio uint8
		if blockingIO[id] {
			bio = 1
		}
		m.Languages.BlockingIO = append(m.Languages.BlockingIO, bio)
		var f uint8
		if format[id] {
			f = 1
		}
		m.Languages.Format = append(m.Languages.Format, f)
		m.Languages.Unset = append(m.Languages.Unset, uint8(unset[id]))
		m.Languages.Profile.add(profile[id])
	}
	return nil
}

// dialectTable writes into m's dialect table every dialect the run's languages declare, by language id and then in
// the language's order, and returns each one's row. A dialect without a name and one a language declares twice are
// refused: a file names its dialect by that name (CensusFile.Dialect).
func dialectTable(langs []LanguageName, m *ManifestRecord, mi *model.Interner) (map[dialectKey]uint32, error) {
	sorted := slices.Clone(langs)
	slices.SortStableFunc(sorted, func(a, b LanguageName) int { return cmp.Compare(a.ID, b.ID) })
	rows := map[dialectKey]uint32{}
	for _, l := range sorted {
		for _, d := range l.Dialects {
			if d.Name == "" {
				return nil, fmt.Errorf("language %s declares a dialect without a name", l.Name)
			}
			k := dialectKey{lang: l.ID, name: d.Name}
			if _, ok := rows[k]; ok {
				return nil, fmt.Errorf("language %s declares dialect %s twice", l.Name, d.Name)
			}
			row, err := u32(len(m.Dialects.Lang), "dialects")
			if err != nil {
				return nil, err
			}
			rows[k] = row
			m.Dialects.Lang, m.Dialects.Name = append(m.Dialects.Lang, l.ID), append(m.Dialects.Name, mi.Intern(d.Name))
			m.Dialects.Profile.add(d.Profile)
		}
	}
	return rows, nil
}
