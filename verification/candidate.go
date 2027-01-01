package verification

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// KindMap is the list of what is to be checked in one application: per kind its candidates. It says nothing of whether
// one is right.
type KindMap struct {
	// First are the places to begin with, over all kinds, where the whole map is read.
	First     []*FirstPlace   `json:"first,omitempty"`
	Languages []LanguageRead  `json:"languages"` // of the application, those the graph reads: first that with the most functions
	Groups    []*GroupOfKinds `json:"groups"`
	Searched  []Searched      `json:"searched,omitempty"` // what is asked and has no kind, in the whole map
	// OrderNotFinished are the questions of who reaches what that took too long: every kind is then in its own order alone.
	OrderNotFinished []string `json:"orderNotFinished,omitempty"`
	// NobodyKnown is that the graph finds nobody who comes in from outside, so the order cannot tell who does.
	NobodyKnown bool `json:"nobodyKnown,omitempty"`
	whole       bool // every kind is read, so it is known where a function is shown
}

// Reading is how a map is read.
type Reading struct {
	// ListTime is the most time one list may take; 0: any. A list that takes longer is named as not finished, and the
	// others go on.
	ListTime time.Duration
	// Order is what puts the candidates of a kind in order.
	Order Ordering
	// Write is given the text of the map in pieces, in its order, each as soon as it and those before it are ready; nil: nobody
	// is.
	Write func(text string) error
}

// Ordering is one of the orders of the candidates of a kind.
type Ordering string

// The values of Ordering. The places to begin with, over all kinds, are by who comes to them and what falls in each.
const (
	ByKind         Ordering = ""           // the kind's own
	ByReach        Ordering = "reach"      // who comes to them and what falls, then the kind's own
	ByReachAndWays Ordering = "reach-ways" // the same, with a point for a function of the tenth with the most ways through it
)

func (r Reading) write(text string) error {
	if r.Write == nil {
		return nil
	}
	return r.Write(text)
}

// inTime runs read, for as long as a list may take. late is that it was stopped for that.
func (r Reading) inTime(ctx context.Context, read func(ctx context.Context) error) (late bool, err error) {
	if r.ListTime == 0 {
		return false, read(ctx)
	}
	within, cancel := context.WithTimeout(ctx, r.ListTime)
	defer cancel()
	err = read(within)
	if err != nil && within.Err() != nil && ctx.Err() == nil {
		return true, nil
	}
	return false, err
}

// LanguageRead is a language of the application, and what the graph shows nothing of there: the names of the kinds that it
// does not look for, or not wholly, and of those that it looks for and finds no candidate of. What it is asked nothing about
// in any language is in neither, nor is a kind whose candidates have no language. A kind alone has neither: it says so itself.
type LanguageRead struct {
	Language
	NotLookedFor []string `json:"notLookedFor,omitempty"`
	NotFound     []string `json:"notFound,omitempty"`
}

// GroupOfKinds are the kinds of one group.
type GroupOfKinds struct {
	Name  string      `json:"name"`
	Kinds []*KindRead `json:"kinds"`
}

// KindRead is one kind with its candidates.
type KindRead struct {
	Name       string       `json:"name"`
	Title      string       `json:"title"`
	Asked      []string     `json:"asked"`
	Languages  []string     `json:"languages,omitempty"` // those it is about, where that is not any
	Order      string       `json:"order,omitempty"`     // which candidates come first, in the front and behind it; by ByReach, of two of which First says the same
	Candidates []*Candidate `json:"candidates"`
	// NotLookedFor are the languages in which the graph does not look for all the kind asks, NotFound the others without a
	// candidate, both in the order of the map's languages. Neither says that there is none.
	NotLookedFor []NotLooked `json:"notLookedFor"`
	NotFound     []string    `json:"notFound"`
	Search       []string    `json:"search"`
	LeftOut      []Count     `json:"leftOut"`               // by reason
	NotFinished  []string    `json:"notFinished,omitempty"` // the lists that took too long: nothing of them is here
	Lists        []List      `json:"lists"`

	// Refused is no part of the map, as RowMap's.
	Refused Refusals `json:"-"`

	found   map[string]bool // the languages with a candidate
	rest    bool            // a candidate of it that is shown before is no candidate here
	of      string          // what was asked for: a name, a place or a reason to be behind; "" for the whole kind
	byReach bool            // it stands in the order of ByReach or ByReachAndWays
	limit   time.Duration   // that the lists of NotFinished had
}

// NotLooked is what the graph does not look for in a language.
type NotLooked struct {
	Language string   `json:"language"`
	What     []string `json:"what"`
}

// Candidate is one thing to check: what it is, where it is, and what the graph does not know of it.
type Candidate struct {
	Name      string       `json:"name"`
	Place     string       `json:"place"`            // "" where the graph has none
	At        []string     `json:"at,omitempty"`     // the other places of the code it was found by
	Behind    string       `json:"behind,omitempty"` // why it comes after the front of the kind
	Unknown   []string     `json:"unknown,omitempty"`
	Reached   Reached      `json:"reached,omitempty"` // whether anything reaches its functions; "" where it has none
	Functions []FunctionAt `json:"functions,omitempty"`
	First     *First       `json:"first,omitempty"`  // why it stands where it does; nil for one candidate alone
	Handed    any          `json:"handed,omitempty"` // of one candidate alone: the graph's answer

	languages []string
	standing  standing
	elsewhere bool   // its place is where it is used, for its own is not known
	ownWays   bool   // of a Behind with ways of its own
	atUse     bool   // its place is that of its first use, and it is one by its name
	out       string // why it is left out, "" where one of its rows is not
	// ranks are what each By of the kind's order says of it.
	ranks []rank
	rows  []FoundRow // those it was found by, where the kind keeps them
	// behind is the place in the kind's Behind of the reason at each of its rows, the last of these; their number for the
	// front. throughout is where a reason that holds only throughout does at every row.
	behind     int
	throughout []bool
}

// Reached is whether an entry of the program reaches a candidate's functions.
type Reached string

// The values of Reached.
const (
	ReachedYes     Reached = "yes"
	ReachedNo      Reached = "no"
	ReachedByTests Reached = "only by tests"
	ReachedUnknown Reached = "not known"
)

// FunctionAt is a function that belongs to a candidate. ShownAt is the kind and the candidate before this one that it is
// shown at.
type FunctionAt struct {
	Name    string `json:"name"`
	Place   string `json:"place"`
	ShownAt string `json:"shownAt,omitempty"`
}

const (
	ofMember   = "of" // the field of a member that is the row it is in
	nullMember = ""   // no field of the graph: it marks an object that is null, and holds what the graph refused of it
)

const lookedOperation = "looked" // of the document beside, and the name that its Ask is given for

//go:embed kinds.graphql
var lookedDocument string

// ReadKinds lists the candidates of every kind in the application asker's Asks answer of. asker is given the name of the
// kind its Ask is for, "" for the files and lookedOperation for what the graph looks for.
func ReadKinds(ctx context.Context, lim *capacity.Limits, how Reading, asker func(kind string) (Ask, error)) (*KindMap, error) {
	all, err := kindsIn(kindFiles)
	if err != nil {
		return nil, err
	}
	return readKinds(ctx, lim, how, all, asker)
}

// ReadKind lists the candidates of one kind: all where of is "", those that are behind for the reason of, or the one with
// the name or the place of, and then with what is handed over for it. It reads that kind alone, so it does not say where
// else a function is shown.
func ReadKind(ctx context.Context, lim *capacity.Limits, how Reading, name, of string, asker func(kind string) (Ask, error)) (*KindMap, error) {
	all, err := kindsIn(kindFiles)
	if err != nil {
		return nil, err
	}
	return readKind(ctx, lim, how, all, name, of, asker)
}

func kindsIn(files fs.FS) (*kindSet, error) {
	files, err := fs.Sub(files, "kinds")
	if err != nil {
		return nil, fmt.Errorf("verification: the kinds: %w", err)
	}
	return loadKinds(files)
}

func readKinds(ctx context.Context, lim *capacity.Limits, how Reading, all *kindSet, asker func(kind string) (Ask, error)) (*KindMap, error) {
	out := &KindMap{Searched: all.searched, whole: true}
	var kinds []*Kind
	var groups []*GroupOfKinds
	var groupOf []*GroupOfKinds // of each of kinds
	for _, g := range all.groups {
		group := &GroupOfKinds{Name: g.name}
		groups = append(groups, group)
		for _, k := range g.kinds {
			kinds, groupOf = append(kinds, k), append(groupOf, group)
		}
	}
	first := map[FunctionAt]string{}
	read, err := readEach(ctx, lim, how, all, kinds, asker, func(m *KindMap) error {
		out.Languages, out.OrderNotFinished, out.NobodyKnown = m.Languages, m.OrderNotFinished, m.NobodyKnown
		return how.write(out.head() + atEnd)
	}, func(i int, k *KindRead) error {
		k.showOnce(first)
		groupOf[i].Kinds = append(groupOf[i].Kinds, k)
		return how.write(out.ofKind(groupOf[i].Name, k))
	})
	if err != nil {
		return nil, err
	}
	out.Groups, out.Languages, out.First = groups, byLanguage(out.Languages, read), all.firstPlaces(read)
	return out, how.write(out.tail())
}

// byLanguage says of each language which of the kinds the graph shows nothing of there.
func byLanguage(languages []LanguageRead, kinds []*KindRead) []LanguageRead {
	out := make([]LanguageRead, len(languages))
	for i, l := range languages {
		out[i].Language = l.Language
		for _, k := range kinds {
			switch {
			case len(k.Lists) == 0:
			case k.notLooked(l.Name) != nil:
				out[i].NotLookedFor = append(out[i].NotLookedFor, k.Name)
			case slices.Contains(k.NotFound, l.Name):
				out[i].NotFound = append(out[i].NotFound, k.Name)
			}
		}
	}
	return out
}

// notLooked is what of the kind the graph does not look for in the language, none where it looks for all.
func (r *KindRead) notLooked(language string) []string {
	if i := slices.IndexFunc(r.NotLookedFor, func(n NotLooked) bool { return n.Language == language }); i >= 0 {
		return r.NotLookedFor[i].What
	}
	return nil
}

func readKind(ctx context.Context, lim *capacity.Limits, how Reading, all *kindSet, name, of string, asker func(kind string) (Ask, error)) (*KindMap, error) {
	var names []string
	for _, g := range all.groups {
		for _, k := range g.kinds {
			names = append(names, k.Name)
			if k.Name != name {
				continue
			}
			m := &KindMap{}
			read, err := k.readAlone(ctx, lim, how, all, of, asker, m)
			if err != nil {
				return nil, fmt.Errorf("verification: kind %s: %w", name, err)
			}
			m.Groups = []*GroupOfKinds{{Name: g.name, Kinds: []*KindRead{read}}}
			return m, how.write(m.Text())
		}
	}
	return nil, fmt.Errorf("verification: there is no kind %q; there are %s", name, strings.Join(names, ", "))
}

// readAlone reads the kind; with of only its candidate of that name or place, or those behind for the reason of. m gets what
// is said beside the kind.
func (k *Kind) readAlone(ctx context.Context, lim *capacity.Limits, how Reading, all *kindSet, of string, asker func(kind string) (Ask, error), m *KindMap) (*KindRead, error) {
	if of != "" && !k.isBehind(of) {
		return k.readCandidate(ctx, lim, all.code, of, asker)
	}
	read, err := readEach(ctx, lim, how, all, []*Kind{k}, asker, func(of *KindMap) error { *m = *of; return nil }, func(int, *KindRead) error { return nil })
	if err != nil {
		return nil, err
	}
	if of != "" {
		read[0].keep(of, func(c *Candidate) bool { return c.Behind == of })
	}
	return read[0], nil
}

// isBehind is whether a candidate of the kind may come behind for the reason.
func (k *Kind) isBehind(reason string) bool {
	return reason == OnlyTests || slices.ContainsFunc(k.Behind, func(b Behind) bool { return b.Text == reason })
}

// keep leaves in r the candidates that are it.
func (r *KindRead) keep(of string, is func(c *Candidate) bool) {
	r.Candidates = slices.DeleteFunc(r.Candidates, func(c *Candidate) bool { return !is(c) })
	r.of = of
}

// readCandidate reads the candidate of the kind that has the name or the place of, with what is handed over for it. The
// lists are asked only in the folder that has every place of what is handed over; the candidate has all its rows there.
// Where it is not in that folder, they are asked in the whole application.
func (k *Kind) readCandidate(ctx context.Context, lim *capacity.Limits, code codeClasses, of string, asker func(kind string) (Ask, error)) (*KindRead, error) {
	ask, err := asker(k.Name)
	if err != nil {
		return nil, err
	}
	s, err := readShared(ctx, ask, code)
	if err != nil {
		return nil, err
	}
	near, err := k.folderAbout(ctx, lim, ask, s, of, asker)
	if err != nil {
		return nil, err
	}
	for _, folder := range slices.Compact([]string{near, s.folder}) {
		read, err := readLists(ctx, lim, Reading{}, []*Kind{k}, &shared{code: code, files: s.files, folder: folder}, asker, noneReady)
		if err != nil {
			return nil, err
		}
		read[0].keep(of, func(c *Candidate) bool { return c.Name == of || c.Place == of })
		if len(read[0].Candidates) > 0 {
			return read[0], k.handOver(ctx, ask, read[0])
		}
	}
	return nil, fmt.Errorf("it has no candidate with the name or the place %q", of)
}

// folderAbout is the innermost folder with every place of the application's own code that is handed over for of. Where the
// document asks the candidate itself (candidateAlias) it finds one by its place; else the lists tell its name, asked in its
// file.
func (k *Kind) folderAbout(ctx context.Context, lim *capacity.Limits, ask Ask, s *shared, of string, asker func(kind string) (Ask, error)) (string, error) {
	file := pathOf(of)
	about, in, candidates := filesOf{}, s.folder, []*Candidate{{Name: of}}
	if s.files[file] != nil {
		about[file], in, candidates = s.files[file], file, []*Candidate{{Place: of}}
		if !strings.Contains(k.Document, candidateAlias+":") {
			read, err := readLists(ctx, lim, Reading{}, []*Kind{k}, &shared{code: s.code, files: s.files, folder: file}, asker, noneReady)
			if err != nil {
				return "", err
			}
			read[0].keep(of, func(c *Candidate) bool { return c.Place == of && !c.ownWays })
			candidates = read[0].Candidates
		}
	}
	if len(candidates) == 0 {
		return s.folder, nil
	}
	for _, c := range candidates {
		data, _, err := k.askAbout(ctx, ask, c, in)
		if err != nil {
			return "", err
		}
		if c.Place != "" {
			if err := c.only(data); err != nil {
				return "", fmt.Errorf("%s: %w", handedOver, err)
			}
		}
		if err := s.filesIn(data, about); err != nil {
			return "", fmt.Errorf("%s: %w", handedOver, err)
		}
	}
	folder, err := s.code.folderOf(about)
	if folder == "." { // no place of the application's own code, or in files of its root
		folder = s.folder
	}
	return folder, err
}

// readEach reads what the graph looks for in which language, who reaches what, and then the kinds. begin is given what is
// known before the first of them, and ready each kind, in their order, as soon as it and those before it are read.
func readEach(ctx context.Context, lim *capacity.Limits, how Reading, all *kindSet, kinds []*Kind, asker func(kind string) (Ask, error),
	begin func(m *KindMap) error, ready func(i int, k *KindRead) error) ([]*KindRead, error) {
	ask, err := asker("")
	if err != nil {
		return nil, fmt.Errorf("verification: %w", err)
	}
	s, err := readShared(ctx, ask, all.code)
	if err != nil {
		return nil, fmt.Errorf("verification: %w", err)
	}
	if ask, err = asker(lookedOperation); err != nil {
		return nil, fmt.Errorf("verification: %w", err)
	}
	looked, err := readLooked(ctx, ask)
	if err != nil {
		return nil, fmt.Errorf("verification: %w", err)
	}
	m := &KindMap{}
	for _, l := range looked.languages {
		m.Languages = append(m.Languages, LanguageRead{Language: l})
	}
	var by *reached
	if all.reach != nil {
		if by, m.OrderNotFinished, err = readReached(ctx, lim, how, all.reach, s.folder, asker); err != nil {
			return nil, fmt.Errorf("verification: %w", err)
		}
	}
	m.NobodyKnown = by != nil && !by.outsiders()
	if err := begin(m); err != nil {
		return nil, err
	}
	return readLists(ctx, lim, how, kinds, s, asker, func(i int, r *KindRead) error {
		r.NotLookedFor = kinds[i].notLookedFor(looked)
		if by != nil {
			r.inOrder(by, how.Order)
		}
		isFound := func(l Language) bool { return r.found[l.Name] }
		if len(r.Candidates) == 0 || slices.ContainsFunc(looked.languages, isFound) { // else it is written in none of them, as a workflow or a table of a schema: none lacks it
			for _, l := range looked.languages {
				if len(r.NotFinished) == 0 && kinds[i].isAbout(l.Name) && !isFound(l) && r.notLooked(l.Name) == nil {
					r.NotFound = append(r.NotFound, l.Name)
				}
			}
		}
		return ready(i, r)
	})
}

// inOrder says of each candidate why it is to be read early or late, and puts them in the order. By ByReach those come
// first that the most speaks for, and of two that are equal the kind's own order stays.
func (r *KindRead) inOrder(by *reached, order Ordering) {
	for _, c := range r.Candidates {
		first := by.first(c)
		c.First = &first
	}
	if order != ByKind {
		r.Candidates, r.byReach = r.mostFirst(), true
	}
}

// mostFirst are the candidates by what speaks for them.
func (r *KindRead) mostFirst() []*Candidate {
	out := slices.Clone(r.Candidates)
	slices.SortStableFunc(out, func(a, b *Candidate) int {
		return cmp.Or(min(1, len(a.Behind))-min(1, len(b.Behind)), a.behind-b.behind, b.First.Points-a.First.Points)
	})
	return out
}

func noneReady(int, *KindRead) error { return nil }

// readLists reads the kinds, each list of theirs by itself, and gives each kind to ready, in their order, when its lists and
// those before them are read.
func readLists(ctx context.Context, lim *capacity.Limits, how Reading, kinds []*Kind, s *shared, asker func(kind string) (Ask, error), ready func(i int, k *KindRead) error) ([]*KindRead, error) {
	type listOf struct {
		kind *Kind
		list string
	}
	var lists []listOf
	var names []string
	for _, k := range kinds {
		for _, l := range k.Lists {
			lists, names = append(lists, listOf{k, l}), append(names, k.Name)
		}
	}
	out := make([]*KindRead, 0, len(kinds))
	var parts []*candidates // of the kind that is next
	// next ends the kinds whose lists are all read.
	next := func() error {
		for len(out) < len(kinds) && len(parts) == len(kinds[len(out)].Lists) {
			k := kinds[len(out)]
			r := k.read(parts)
			parts, r.limit = nil, how.ListTime
			if err := r.nameAll(ctx, s, asker); err != nil {
				return fmt.Errorf("the names of %s: %w", k.Name, err)
			}
			out = append(out, r)
			if err := ready(len(out)-1, r); err != nil {
				return err
			}
		}
		return nil
	}
	if err := next(); err != nil {
		return nil, err
	}
	err := atOnceEach(ctx, lim, "candidates of", names, asker, func(ctx context.Context, i int, ask Ask) (read *candidates, err error) {
		late, err := how.inTime(ctx, func(ctx context.Context) error {
			read, err = lists[i].kind.readCandidates(ctx, ask, s, lists[i].list)
			return err
		})
		if late {
			read = &candidates{late: true, list: List{Name: lists[i].list, Gaps: []any{GapsOf{Reason: "not finished in " + how.ListTime.String(), Count: 1}}}}
		}
		return read, err
	}, func(_ int, read *candidates) error {
		parts = append(parts, read)
		return next()
	})
	return out, err
}

// shared is what every kind is read beside.
type shared struct {
	code   codeClasses
	files  filesOf
	folder string // that all code of the application is in, "." for the root
}

func readShared(ctx context.Context, ask Ask, code codeClasses) (*shared, error) {
	files, err := readFiles(ctx, ask)
	if err != nil {
		return nil, err
	}
	folder, err := code.folderOf(files)
	return &shared{code: code, files: files, folder: folder}, err
}

// filesIn adds to about the files of the application that hold a place of v.
func (s *shared) filesIn(v any, about filesOf) error {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			if err := s.filesIn(e, about); err != nil {
				return err
			}
		}
	case map[string]any:
		at, err := partly[located](v)
		if err != nil && !errors.As(err, &refused{}) {
			return err
		}
		if path := pathOf(at.Place.or("")); s.files[path] != nil {
			about[path] = s.files[path]
		}
		for _, e := range v {
			if err := s.filesIn(e, about); err != nil {
				return err
			}
		}
	}
	return nil
}

// folderOf is the innermost folder with all code of the application in it. A question asked there alone is spared the
// declarations of the libraries, which stand in folders beside it. A file of settings has no candidate that has a place.
func (c codeClasses) folderOf(files filesOf) (string, error) {
	folder, first := "", true
	for path, f := range files {
		of, err := typed[sourceFile](f)
		if err != nil {
			return "", fmt.Errorf("the graph's files: %w", err)
		}
		if slices.Contains(c.Apart, of.Class.or("")) {
			continue
		}
		in := path[:strings.LastIndexByte(path, '/')+1]
		if first {
			folder, first = in, false
		}
		for !strings.HasPrefix(in, folder) {
			folder = folder[:strings.LastIndexByte(folder[:len(folder)-1], '/')+1]
		}
	}
	return cmp.Or(folder, "."), nil
}

// looked is what the graph looks for, by language.
type looked struct {
	languages []Language // of the application
	coverage  []coverage
}

// Language is a language as the graph names it, with how many functions the application has in it.
type Language struct {
	Name      string `json:"name"`
	Functions int    `json:"functions"`
}

func languagesOf(data map[string]any) ([]Language, error) {
	rows, _, err := values(data, "overview.languages")
	if err != nil {
		return nil, err
	}
	out := make([]Language, len(rows))
	for i, row := range rows {
		of, _ := row.(map[string]any)
		language, err := typed[group](of)
		if err != nil {
			return nil, fmt.Errorf("the graph's functions by language: %w", err)
		}
		if language.Key.value == nil || language.Count.value == nil {
			return nil, fmt.Errorf("the graph's functions by language: %v is no language and its count", row)
		}
		out[i] = Language{Name: *language.Key.value, Functions: int(*language.Count.value)}
	}
	return out, nil
}

func readLooked(ctx context.Context, ask Ask) (looked, error) {
	var out looked
	data, _, err := (&Row{Document: lookedDocument}).ask(ctx, ask, lookedOperation, nil)
	if err != nil {
		return out, err
	}
	if out.languages, err = languagesOf(data); err != nil {
		return out, err
	}
	slices.SortStableFunc(out.languages, func(a, b Language) int { return b.Functions - a.Functions })
	rows, _, err := values(data, "overview.effectCoverage")
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		of, _ := row.(map[string]any)
		c, err := typed[coverage](of)
		if err != nil {
			return out, fmt.Errorf("what the graph looks for: %w", err)
		}
		out.coverage = append(out.coverage, c)
	}
	return out, nil
}

// isAbout is whether there may be a candidate of the kind in the language.
func (k *Kind) isAbout(language string) bool {
	return len(k.Languages) == 0 || slices.Contains(k.Languages, language)
}

// notLookedFor are the languages of the application in which the graph does not look for all that the kind asks. Where the
// graph does not record what it looks for, all of it counts as not looked for.
func (k *Kind) notLookedFor(s looked) []NotLooked {
	out := []NotLooked{}
	for _, l := range s.languages {
		if !k.isAbout(l.Name) {
			continue
		}
		at := slices.IndexFunc(s.coverage, func(c coverage) bool { return is(c.Language, l.Name) })
		missing := func(asked []string, looked func(coverage) (member[[]any], bool)) []string {
			if at < 0 {
				return asked
			}
			has, recorded := looked(s.coverage[at])
			return slices.DeleteFunc(slices.Clone(asked), func(what string) bool { return recorded && slices.Contains(has.or(nil), any(what)) })
		}
		what := slices.Concat(
			missing(k.Effects, func(c coverage) (member[[]any], bool) { return c.Effects, is(c.Recorded, true) }),
			missing(k.Events, func(c coverage) (member[[]any], bool) { return c.Events, is(c.EventsRecorded, true) }))
		slices.Sort(what)
		what = slices.Compact(what) // taking a lock is an effect and an event
		if len(what) > 0 {
			out = append(out, NotLooked{Language: l.Name, What: what})
		}
	}
	return out
}

// asks is the kind as what is asked of the graph a list at a time.
func (k *Kind) asks() *Row {
	return &Row{Lists: k.Lists, Ways: k.Ways, Document: k.Document, given: given{Effects: k.Effects, Events: k.Events}}
}

// readCandidates reads one list of the kind.
func (k *Kind) readCandidates(ctx context.Context, ask Ask, s *shared, name string) (*candidates, error) {
	out := &candidates{kind: k, code: s.code, files: s.files, folder: s.folder, at: map[string]*Candidate{}}
	row := k.asks()
	row.given.In = s.folder
	list, err := row.readList(ctx, ask, name, func(p map[string]any) error { return out.addEach(name, p) })
	if err != nil {
		return nil, err
	}
	if list.Gaps, err = gapsByReason(list.Gaps); err != nil {
		return nil, err
	}
	for _, reason := range out.unread {
		list.Complete, list.Gaps = false, append(list.Gaps, GapsOf{Reason: reason, Count: 1})
	}
	out.list = list
	return out, nil
}

// GapsOf are the gaps of a list that have one reason: how many, and the files that they are in, which are to be searched.
type GapsOf struct {
	Kind   string   `json:"kind,omitempty"`
	Reason string   `json:"reason"`
	Count  int      `json:"count"`
	Files  []string `json:"files,omitempty"`
}

// gapsByReason says each reason of the gaps once, those with the most first. One list may lack a target at every other
// call of a program, and several lists of a kind lack the same.
func gapsByReason(gaps []any) ([]any, error) {
	type gap struct {
		Kind   member[string] `json:"kind"`
		Reason member[string] `json:"reason"`
		Place  member[string] `json:"place"`
	}
	type why struct{ kind, reason string }
	of := map[why]*GapsOf{}
	files := map[why]map[string]bool{}
	for _, v := range gaps {
		object, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("a gap is %v", v)
		}
		g, err := partly[gap](object)
		if err != nil {
			return nil, fmt.Errorf("a gap: %w", err)
		}
		w := why{g.Kind.or(""), g.Reason.or("")}
		if of[w] == nil {
			of[w], files[w] = &GapsOf{Kind: w.kind, Reason: w.reason}, map[string]bool{}
		}
		of[w].Count++
		if file := pathOf(g.Place.or("")); file != "" {
			files[w][file] = true
		}
	}
	all := make([]GapsOf, 0, len(of))
	for w, o := range of {
		o.Files = slices.Sorted(maps.Keys(files[w]))
		all = append(all, *o)
	}
	slices.SortFunc(all, func(a, b GapsOf) int {
		return cmp.Or(b.Count-a.Count, strings.Compare(a.Kind, b.Kind), strings.Compare(a.Reason, b.Reason))
	})
	out := make([]any, len(all))
	for i, o := range all {
		out[i] = o
	}
	return out, nil
}

// read is the kind of what its lists hold, in their order.
func (k *Kind) read(lists []*candidates) *KindRead {
	out := &KindRead{Name: k.Name, Title: k.Title, Asked: k.Sentences, Languages: k.Languages, Order: k.Order.Text, Search: k.Search,
		Candidates: []*Candidate{}, NotFound: []string{}, LeftOut: []Count{}, Lists: []List{}, // JSON has [] for none, never null
		NotLookedFor: []NotLooked{}, found: map[string]bool{}, rest: k.Rest}
	all := &candidates{at: map[string]*Candidate{}}
	for _, l := range lists {
		for _, id := range l.order {
			all.meet(id, l.at[id])
		}
		out.Lists = append(out.Lists, l.list)
		if l.late {
			out.NotFinished = append(out.NotFinished, l.list.Name)
		}
		out.Refused.add(l.list.refused)
	}
	for _, id := range all.order {
		c := all.at[id]
		if c.out != "" {
			out.LeftOut = counted(out.LeftOut, c.out)
			continue
		}
		c.Reached = c.standing.of(len(c.Functions))
		if at := slices.Index(c.throughout, true); at >= 0 && c.behind == len(k.Behind) {
			c.behind = at
		}
		switch {
		case c.behind < len(k.Behind):
			c.Behind = k.Behind[c.behind].Text
		case c.standing.onlyTests():
			c.behind, c.Behind = len(k.Behind)+1, OnlyTests
		}
		out.Candidates = append(out.Candidates, c)
		for _, l := range c.languages {
			out.found[l] = true
		}
	}
	slices.SortStableFunc(out.Candidates, func(a, b *Candidate) int {
		front := func(c *Candidate) int { return min(1, len(c.Behind)) }
		return cmp.Or(front(a)-front(b), a.behind-b.behind, k.Order.compare(a, b), byPlace(a.Place, b.Place))
	})
	return out
}

// rank is what a By says of a candidate: those that it counts, or its number.
type rank struct {
	counted map[string]bool
	number  int
}

func (r rank) of() int { return max(len(r.counted), r.number) }

// rank is what the row p of list has of by.
func (k *Kind) rank(by By, list string, p map[string]any) (rank, error) {
	var out rank
	if by.Number != "" {
		vs, _, err := values(p, by.Number)
		for _, v := range vs {
			n, isNumber := v.(float64)
			if v != nil && !isNumber {
				return out, fmt.Errorf("%s: %v is no number", by.Number, v)
			}
			out.number = max(out.number, int(n))
		}
		return out, err
	}
	members, err := k.Counts[by.Count].of(list, p)
	if err != nil {
		return out, err
	}
	out.counted, err = distinct(members, by.Distinct)
	return out, err
}

// compare is below 0 where a comes before b.
func (o Order) compare(a, b *Candidate) int {
	for i := range o.By {
		if more := b.ranks[i].of() - a.ranks[i].of(); more != 0 {
			return more
		}
	}
	return 0
}

func pathAndLine(place string) (file string, line int) {
	file = pathOf(place)
	line, err := strconv.Atoi(strings.TrimPrefix(place[len(file):], ":"))
	if err != nil {
		return place, 0 // a place without a line
	}
	return file, line
}

// of is what the functions of a candidate say of whether anything reaches them.
func (s standing) of(functions int) Reached {
	switch reason := s.reason(); {
	case s.reached:
		return ReachedYes
	case functions == 0:
		return ""
	case reason == NotReached:
		return ReachedNo
	case reason == OnlyTests:
		return ReachedByTests
	}
	return ReachedUnknown
}

// candidates are those of one kind, each once.
type candidates struct {
	kind  *Kind
	code  codeClasses
	files filesOf
	at    map[string]*Candidate
	order []string // the ids, as first met

	folder string // that the list is asked in
	list   List
	unread []string // what the graph refused where candidates would be
	late   bool     // it took too long, and nothing of it is here
}

// meet adds what one row, or one list, says of the candidate id.
func (s *candidates) meet(id string, c *Candidate) {
	have := s.at[id]
	switch {
	case have == nil:
		s.at[id], s.order = c, append(s.order, id)
	case have.out != "" && c.out == "": // what was left out was not it, but one row of it
		s.at[id] = c
	case c.out == "":
		have.merge(c)
	}
}

// addEach reads the row p of list, or each member of it that is a candidate.
func (s *candidates) addEach(list string, p map[string]any) error {
	each := s.kind.waysOf(list).Each
	if each == "" {
		return s.add(list, p)
	}
	members, err := objectsAt(p, each)
	if r := (refused{}); errors.As(err, &r) {
		s.unread = append(s.unread, r.Error())
		return nil
	}
	if err != nil {
		return fmt.Errorf("the list %s: %w", list, err)
	}
	for _, member := range members {
		if err := s.add(list, member); err != nil {
			return err
		}
	}
	return nil
}

// add reads the row p of list.
func (s *candidates) add(list string, p map[string]any) error {
	k, ways := s.kind, s.kind.waysOf(list)
	for _, x := range k.Excluded {
		if holds, err := unlessRefused(x.holds(k, list, p)); err != nil || holds {
			return err
		}
	}
	behind, throughout := len(k.Behind), make([]bool, len(k.Behind))
	for i, b := range k.Behind {
		if behind < len(k.Behind) && !b.Throughout {
			continue // the first that holds
		}
		holds, err := unlessRefused(b.holds(k, list, p))
		if err == nil && holds {
			holds, err = unlessRefused(knownUpTo(p, cmp.Or(k.Counts[b.Count].Members[list], b.Field)))
		}
		if err != nil {
			return err
		}
		switch {
		case holds && b.Throughout:
			throughout[i] = true
		case holds:
			behind = i
		}
	}
	own := behind < len(k.Behind) && k.Behind[behind].own()
	if own {
		ways = k.Behind[behind].KindWays
	}
	known, missing := answered(p)
	is, err := ways.candidate(known, s.code, s.files)
	if err != nil {
		return err
	}
	id := is.id()
	if own {
		id = k.Behind[behind].Text + " " + id
	} else if is.out == "" {
		for _, c := range k.Unknown {
			holds, err := unlessRefused(c.holds(list, p))
			if err != nil {
				return err
			}
			if holds {
				is.Unknown = append(is.Unknown, c.Text)
				missing = slices.DeleteFunc(missing, func(r refused) bool { return besides(strings.TrimPrefix(ways.Each+"."+c.Field, "."), r.way()) })
			}
		}
		for _, r := range missing {
			if text := "the graph did not answer " + r.way() + ": " + r.message; !slices.Contains(is.Unknown, text) {
				is.Unknown = append(is.Unknown, text)
			}
		}
	}
	is.behind, is.throughout, is.ownWays = behind, throughout, own
	if is.rows, err = k.row(list, s.folder, p); err != nil {
		return err
	}
	for _, by := range k.Order.By {
		rank, err := k.rank(by, list, p)
		if err != nil && !errors.As(err, &refused{}) {
			return err
		}
		is.ranks = append(is.ranks, rank)
	}
	s.meet(id, is)
	return nil
}

// unlessRefused is whether a fact holds; one that the graph refused to answer is unknown and does not.
func unlessRefused(holds bool, err error) (bool, error) {
	if r := (refused{}); errors.As(err, &r) {
		return false, nil
	}
	return holds, err
}

// knownUpTo is whether every object on the way to field is known. Where one is null, nothing is known of field, which is
// no reason to come behind. Of several with commas between them (Tally) that is so of each.
func knownUpTo(p map[string]any, field string) (bool, error) {
	if one, others, several := strings.Cut(field, ","); several {
		known, err := knownUpTo(p, strings.TrimSpace(one))
		if err != nil || !known {
			return false, err
		}
		return knownUpTo(p, strings.TrimSpace(others))
	}
	for of, _, more := cutLast(field); more; of, _, more = cutLast(of) {
		vs, _, err := values(p, of)
		if err != nil || slices.Contains(vs, nil) {
			return false, err
		}
	}
	return true, nil
}

// besides is whether the refused member is of the object that has field: where that is not known, it is no news that a
// member beside it is not.
func besides(field, refused string) bool {
	of, _, inObject := cutLast(field)
	return inObject && strings.HasPrefix(refused, of+".")
}

// answered is the object p with null for each member that the graph refused to answer, and what it refused. p stays as
// it is.
func answered(p map[string]any) (map[string]any, []refused) {
	var missing []refused
	var known func(v any) any
	known = func(v any) any {
		switch v := v.(type) {
		case refused:
			missing = append(missing, v)
			return nil
		case []any:
			out := make([]any, len(v))
			for i, e := range v {
				out[i] = known(e)
			}
			return out
		case map[string]any:
			out := make(map[string]any, len(v))
			for _, name := range slices.Sorted(maps.Keys(v)) {
				out[name] = known(v[name])
			}
			return out
		}
		return v
	}
	out, _ := known(p).(map[string]any)
	return out, missing
}

// merge adds what another row of the candidate says.
func (c *Candidate) merge(o *Candidate) {
	if len(o.Name) > len(c.Name) {
		c.Name = o.Name // the name with its type
	}
	if o.Place != c.Place && !slices.Contains(c.At, o.Place) {
		c.At = append(c.At, o.Place)
	}
	c.At, c.rows = append(c.At, without(o.At, c.At)...), append(c.rows, o.rows...)
	c.Unknown = append(c.Unknown, without(o.Unknown, c.Unknown)...)
	c.languages = append(c.languages, without(o.languages, c.languages)...)
	for _, f := range o.Functions {
		if !slices.Contains(c.Functions, f) {
			c.Functions = append(c.Functions, f)
		}
	}
	c.standing, c.behind = c.standing.with(o.standing), max(c.behind, o.behind)
	for i, of := range o.ranks {
		all := rank{counted: map[string]bool{}, number: max(c.ranks[i].number, of.number)}
		maps.Copy(all.counted, c.ranks[i].counted)
		maps.Copy(all.counted, of.counted)
		c.ranks[i] = all
	}
	for i, holds := range o.throughout {
		c.throughout[i] = c.throughout[i] && holds
	}
}

// id is what makes c one candidate, whichever lists hold it: where it is, and the last part of its name, for the graph
// gives a field here with its type and there without. What has no place is one by its name, and what is met where it is
// used, its own place not known, is one in a file.
func (c *Candidate) id() string {
	at := c.Place
	switch {
	case at == "" || c.atUse:
		return c.Name
	case c.elsewhere:
		at = pathOf(at)
	}
	return at + " " + lastPart(c.Name)
}

func lastPart(name string) string {
	_, last, _ := cutLast(name)
	return last
}

func cutLast(name string) (before, last string, cut bool) {
	i := strings.LastIndexByte(name, '.')
	return name[:max(i, 0)], name[i+1:], i >= 0
}

// candidate is what the row p says of its candidate, by these ways.
func (w KindWays) candidate(p map[string]any, code codeClasses, files filesOf) (*Candidate, error) {
	c := &Candidate{}
	names, _, err := values(p, w.Named)
	if err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(names, func(v any) bool { return v != nil }); i >= 0 {
		c.Name = fmt.Sprint(names[i])
	}
	if err := w.placed(c, p); err != nil {
		return nil, err
	}
	owners, _, err := w.functionsOf(p)
	if err != nil {
		return nil, err
	}
	if _, c.languages, err = functionsNamed(owners); err != nil {
		return nil, err
	}
	for _, f := range owners {
		if f == nil {
			continue
		}
		is, err := typed[placed](f)
		if err != nil {
			return nil, fmt.Errorf("a function of a candidate: %w", err)
		}
		in, err := typed[reach](f)
		if err != nil {
			return nil, fmt.Errorf("a function of a candidate: %w", err)
		}
		if code.reason(in.FileClass) != "" {
			continue // a test may use it too, and is not what is to be checked
		}
		at := FunctionAt{Name: is.Name.or(""), Place: is.Place.or("")}
		if !slices.Contains(c.Functions, at) {
			c.Functions = append(c.Functions, at)
		}
	}
	if (c.Name == "" || w.namedByFunction()) && len(c.Functions) > 0 {
		c.Name = c.Functions[0].Name // what the graph has no name for is called by the function it is in
	}
	if c.standing, err = w.readFunctions(p); err != nil {
		return nil, err
	}
	if c.out, err = code.reasonOf(owners); err != nil {
		return nil, err
	}
	return c, w.inFile(c, p, code, files)
}

// namedByFunction is whether a candidate is called after one of its functions: the first that is no test's.
func (w KindWays) namedByFunction() bool {
	of, name := strings.CutSuffix(w.Named, ".name")
	return name && slices.Contains(w.Functions, of)
}

// inFile says of c what its file does, where a file is known: what code it is in and of what language, whatever functions
// belong to it.
func (w KindWays) inFile(c *Candidate, p map[string]any, code codeClasses, files filesOf) error {
	if w.Place == "" && c.Place == "" && w.PlaceElse != "" {
		return w.atFirstUse(c, p, code, files)
	}
	if w.File == "" {
		return nil
	}
	if err := files.add(p, w.File); err != nil {
		return err
	}
	f, err := fileOf(p)
	if err != nil || f.Path.value == nil {
		return err
	}
	c.out = code.reason(f.Class)
	if f.Language.value != nil {
		c.languages = []string{*f.Language.value}
	}
	return nil
}

// atFirstUse gives c, which has no place of its own, the first of its PlaceElse in the application's own code, or that of
// the function it is called after. What has a place there is the application's, though only tests use it. A step of a schema
// says its place after its kind: "Create src/schema:3".
func (w KindWays) atFirstUse(c *Candidate, p map[string]any, code codeClasses, files filesOf) error {
	if w.namedByFunction() && len(c.Functions) > 0 {
		c.Place = c.Functions[0].Place
		return nil
	}
	uses, _, err := values(p, w.PlaceElse)
	if err != nil {
		return err
	}
	out := ""
	for _, v := range uses {
		at, _ := v.(string)
		if _, place, step := strings.Cut(at, " "); step && files[pathOf(at)] == nil && files[pathOf(place)] != nil {
			at = place
		}
		f, err := typed[sourceFile](files[pathOf(at)])
		if err != nil && files[pathOf(at)] != nil {
			return fmt.Errorf("the file of a use: %w", err)
		}
		if reason := code.reason(f.Class); reason != "" {
			out = cmp.Or(out, reason)
		} else if at != "" && (c.Place == "" || byPlace(at, c.Place) < 0) {
			c.Place, c.atUse = at, true
		}
	}
	switch {
	case c.Place != "":
		c.out = ""
	case len(c.Functions) == 0:
		c.out = cmp.Or(c.out, out)
	}
	return nil
}

// byPlace orders places by file and line.
func byPlace(a, b string) int {
	aFile, aLine := pathAndLine(a)
	bFile, bLine := pathAndLine(b)
	return cmp.Or(cmp.Compare(aFile, bFile), cmp.Compare(aLine, bLine))
}

// placed gives c its place, and the row's own where that is another.
func (w KindWays) placed(c *Candidate, p map[string]any) error {
	var at []string
	if w.Place != "" {
		place, err := w.placeOf(p)
		if err != nil {
			return err
		}
		c.Place = place
		own, _, err := values(p, w.Place)
		if err != nil {
			return err
		}
		c.elsewhere = !slices.ContainsFunc(own, func(v any) bool { return v != nil })
		of, err := partly[located](p)
		if err != nil {
			return err
		}
		at = append(at, of.Place.or(""))
		// The innermost that the candidate is in and that has a place: where it was found.
		for row, in := p[ofMember].(map[string]any); in; row, in = row[ofMember].(map[string]any) {
			if of, err = partly[located](row); err != nil {
				return err
			}
			if of.Place.value != nil {
				at = append(at, *of.Place.value)
				break
			}
		}
	}
	for _, place := range at {
		if place != "" && place != c.Place && !slices.Contains(c.At, place) {
			c.At = append(c.At, place)
		}
	}
	return nil
}

// reason is why code of the class is none of the application's own, "" where it is.
func (c codeClasses) reason(class member[string]) string {
	for _, out := range c.LeftOut {
		if class.value != nil && slices.Contains(out.Classes, *class.value) {
			return out.Reason
		}
	}
	return ""
}

// reasonOf is why all the functions are none of the application's own; "" where there are none, or one may be.
func (c codeClasses) reasonOf(functions []map[string]any) (string, error) {
	out := ""
	for _, f := range functions {
		if f == nil {
			return "", nil
		}
		of, err := typed[reach](f)
		if err != nil {
			return "", fmt.Errorf("a function of a candidate: %w", err)
		}
		reason := c.reason(of.FileClass)
		if reason == "" {
			return "", nil
		}
		out = cmp.Or(out, reason)
	}
	return out, nil
}

// showOnce says of each function where it is shown: at the first candidate it belongs to, in the order of the map. first are
// those of the kinds before.
func (r *KindRead) showOnce(first map[FunctionAt]string) {
	for _, c := range r.Candidates {
		here := r.Name + " " + cmp.Or(c.Place, c.Name)
		for i, f := range c.Functions {
			if at, shown := first[f]; shown && at != here {
				c.Functions[i].ShownAt = at
				continue
			}
			first[f] = here
		}
	}
}

// handOver reads what is handed over for each candidate of r.
func (k *Kind) handOver(ctx context.Context, ask Ask, r *KindRead) error {
	for _, c := range r.Candidates {
		if c.ownWays {
			continue // the library's own inside is nobody's to hand over: its callers are where it was found
		}
		data, refused, err := k.askAbout(ctx, ask, c, pathOf(c.Place))
		if err != nil {
			return err
		}
		r.Refused.add(refused)
		if err := c.only(data); err != nil {
			return fmt.Errorf("%s: %w", handedOver, err)
		}
		if err := whole(data, handedOver); err != nil {
			return err
		}
		c.Handed = data
	}
	return nil
}

// askAbout asks what is handed over for c, in a file or folder.
func (k *Kind) askAbout(ctx context.Context, ask Ask, c *Candidate, in string) (map[string]any, Refusals, error) {
	row := k.asks()
	given := row.given
	given.Name, given.In = c.Name, in
	variables, err := json.Marshal(given)
	if err != nil {
		return nil, Refusals{}, fmt.Errorf("asking %s: %w", handedOver, err)
	}
	return row.ask(ctx, ask, handedOver, variables)
}

// candidateAlias is the name under which a document asks the candidate itself where its answer may hold others too: its
// rows are cut to those at the candidate's place, and of those to the ones of its name where there are any, for the map
// may call it by another.
const candidateAlias = "candidate"

func (c *Candidate) only(data map[string]any) error {
	list, ok := data[candidateAlias].(map[string]any)
	if !ok {
		return nil
	}
	rows, _, err := values(list, listRows)
	if err != nil {
		return err
	}
	var here, kept []any
	for _, row := range rows {
		p, _ := row.(map[string]any)
		of, err := typed[placed](p)
		if err != nil {
			return err
		}
		if of.Place.or("") != c.Place {
			continue
		}
		here = append(here, row)
		if lastPart(of.Name.or("")) == lastPart(c.Name) {
			kept = append(kept, row)
		}
	}
	if len(kept) == 0 {
		kept = here
	}
	list[listRows], list[listTotal] = kept, float64(len(kept))
	return nil
}

// whole reports a list below v that the document asks fewer rows of than it has.
func whole(v any, way string) error {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			if err := whole(e, way); err != nil {
				return err
			}
		}
	case map[string]any:
		if rows, ok := v[listRows].([]any); ok {
			if err := allRows(v, len(rows)); err != nil {
				return fmt.Errorf("%s: %w", way, err)
			}
		}
		var err error
		for name, e := range v {
			err = errors.Join(err, whole(e, way+"."+name))
		}
		return err
	}
	return nil
}
