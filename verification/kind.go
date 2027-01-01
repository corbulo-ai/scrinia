package verification

import (
	"bytes"
	"cmp"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kind is one kind of thing that is checked in a program: the question that lists the program's candidates for it, the
// question that reads what is handed over for one of them, and what is asked of each. It is data, kinds/<name>.json and
// kinds/<name>.graphql: the code names no kind.
//
// Its document has an operation per list of its candidates, asked a page at a time (rows(after: $after)) and given the
// folder of the application, $in, and the operation "handed", which is given the $name of one candidate and the file it is
// declared in, $in. Every operation is given Effects and Events, as $effects and $events, where the kind has them. A
// field is named by its way from a row, as a Row names it. Rows of one name and place are one candidate, whichever lists
// hold them.
type Kind struct {
	Name  string `json:"-"` // of its files
	Title string `json:"title"`
	// Asked are the first words of the sentences that are asked of each candidate, each those of one sentence.
	Asked []string `json:"asked"`
	// Languages are those the kind is about; none: any. An application without them has nothing of it.
	Languages []string `json:"languages"`
	// Rest says that the kind is what is left: its candidates are functions, and one that a candidate of another kind has
	// is shown there.
	Rest bool `json:"rest"`
	// Effects and Events are what the question looks for: where the graph does not look for one in a language, the kind says so.
	Effects []string `json:"effects"`
	Events  []string `json:"events"`
	Lists   []string `json:"lists"`
	KindWays
	ByList map[string]KindWays `json:"byList"` // what a list says otherwise; it has the kind's for the rest
	// Counts are what the rules and the order count, by name.
	Counts map[string]Tally `json:"counts"`
	// Order puts the candidates in their order; without one it is that of their places.
	Order Order `json:"order"`
	// Behind are the rows at which what is asked can hardly go wrong, and why: the first text that holds. They come after
	// the others, the front of the kind; a candidate does where each of its rows does.
	Behind []Behind `json:"behind"`
	// Unknown is what the graph does not know of a candidate.
	Unknown []Condition `json:"unknown"`
	// Excluded are the rows that are nothing of this kind, and why. That the graph does not know something is no reason.
	Excluded []Rule `json:"excluded"`
	// Search says what to look for where the graph finds nothing, or does not look.
	Search []string `json:"search"`

	Document  string   `json:"-"` // "" where no question finds the places: the kind is then its text alone
	Sentences []string `json:"-"` // those of Asked, whole

	keepsRows bool // each candidate keeps the rows it was found by
}

// KindWays are the Ways of a list of candidates. File may stand beside Functions: the file says what code a candidate is
// in, and the functions which are shown with it.
type KindWays struct {
	Ways
	// File is, for what is in no function (a field, a type), the field that says the file and the line of one. The
	// candidate has the class and the language of that file.
	File  string `json:"file"`
	Named string `json:"named"` // the field that says what a candidate is called; of several values the first that is not null
	// Each says where in a row of the list its candidates stand, once: the way to an object, or to a list with one a member.
	// All else is then said from the candidate, for every list alike, and "of" is what it is in: the member of the last list
	// on the way, or the row. An object that is null is a candidate of which the graph knows nothing but that.
	Each string `json:"each"`
}

// Tally is what is counted of a row: Members has, by list of the kind, the way to a list in its rows, or "" for the row
// itself, or several such ways with commas between them. What is a member of one of its members is of the innermost, and "of" is the one that it is in, as with Each.
// Members where one of But holds do not count.
type Tally struct {
	Members map[string]string `json:"members"`
	But     []Exclusion       `json:"but"`
}

// Rule is an Exclusion, or a count in its place: it then holds at a row that has fewer than Fewer of Count, where two with
// the same values in each field of Distinct are one. A With has to hold there beside the count, as beside a fact.
type Rule struct {
	Exclusion
	Count    string   `json:"count"`
	Distinct []string `json:"distinct"`
	Fewer    int      `json:"fewer"`
}

// Order puts the candidates in the order of By, the first that tells two apart; those that none does stay in the order of
// their places. Text says it: "first those that ...".
type Order struct {
	Text string `json:"text"`
	By   []By   `json:"by"`
}

// By puts the candidates first that have the most of Count, over all their rows. Two that have
// the same values in each field of Distinct are one. In place of a count it may be a Number of the graph's, the largest
// that is there.
type By struct {
	Count    string   `json:"count"`
	Distinct []string `json:"distinct"`
	Number   string   `json:"number"`
}

// Behind is a reason to come after the front of the kind. Where it has ways of its own (the library that does the thing
// inside), its rows are candidates by these, with none of the kind's functions. One that is so Throughout says nothing of a
// row by itself: a candidate is behind for it where it holds at every row of the candidate.
type Behind struct {
	Text       string `json:"text"`
	Throughout bool   `json:"throughout"`
	Rule
	KindWays
}

// Group is a group of kinds, in the order of the map.
type Group struct {
	Name  string   `json:"name"`
	Kinds []string `json:"kinds"`
}

// Searched is what is asked of the whole program, for no question of the graph finds the places it is about: Search says
// what to look for. Asked is given as in a kind.
type Searched struct {
	Asked  string `json:"asked"`
	Search string `json:"search"`
}

// kindFiles are the kinds, groups.json with their order, searched.json with what has no kind, code.json with what is none
// of the application's own code, reach.json with what puts the candidates in order, and sentences.txt with a sentence a line.
//
//go:embed kinds
var kindFiles embed.FS

const (
	groupsFile    = "groups.json"
	searchedFile  = "searched.json"
	codeFile      = "code.json"
	sentencesFile = "sentences.txt"
	handedOver    = "handed" // the operation of a kind that reads what is handed over
)

// codeClasses are the classes of files (the graph's) that the kinds tell apart.
type codeClasses struct {
	// LeftOut are those whose code is no candidate, and why.
	LeftOut []struct {
		Reason  string   `json:"reason"`
		Classes []string `json:"classes"`
	} `json:"leftOut"`
	// Apart are those whose files may stand outside the folder that has the application's code, and hold no candidate.
	Apart []string `json:"apart"`
}

// kindSet is what a directory of kinds holds.
type kindSet struct {
	sentences []string // the rule of number n is the one before n
	groups    []kindGroup
	searched  []Searched
	code      codeClasses
	reach     *reachRules // who comes in and what falls, for the order; nil: the kinds have their own order alone
}

// kindGroup is a Group with its kinds.
type kindGroup struct {
	name  string
	kinds []*Kind
}

// loadKinds reads the kinds of a directory, in the order of its groups.
func loadKinds(files fs.FS) (*kindSet, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("verification: reading the kinds: %w", err)
	}
	set := &kindSet{}
	var groups []Group
	var sentences []string
	kinds, documents := map[string]*Kind{}, map[string]string{}
	for _, e := range entries {
		text, err := fs.ReadFile(files, e.Name())
		if err != nil {
			return nil, fmt.Errorf("verification: reading the kinds: %w", err)
		}
		ext := path.Ext(e.Name())
		name := strings.TrimSuffix(e.Name(), ext)
		switch {
		case e.Name() == groupsFile:
			err = strictly(text, &groups)
		case e.Name() == searchedFile:
			err = strictly(text, &set.searched)
		case e.Name() == reachFile:
			set.reach = &reachRules{}
			if err = strictly(text, set.reach); err == nil {
				err = set.reach.check()
			}
		case e.Name() == codeFile:
			err = strictly(text, &set.code)
		case e.Name() == sentencesFile:
			sentences = strings.Split(strings.TrimSpace(string(text)), "\n")
		case ext == ".graphql":
			documents[name] = string(text)
		case ext == ".json":
			kinds[name] = &Kind{Name: name}
			err = strictly(text, kinds[name])
		default:
			err = errors.New("no part of a kind (<name>.json, <name>.graphql)")
		}
		if err != nil {
			return nil, fmt.Errorf("verification: %s: %w", e.Name(), err)
		}
	}
	for name, document := range documents {
		if kinds[name] == nil {
			return nil, fmt.Errorf("verification: %s.graphql has no %s.json", name, name)
		}
		kinds[name].Document = document
	}
	if len(set.code.LeftOut) == 0 {
		return nil, fmt.Errorf("verification: no %s says what code is not the application's own", codeFile)
	}
	for i, s := range set.searched {
		if set.searched[i].Asked, err = sentenceOf(sentences, s.Asked); err != nil || s.Search == "" {
			return nil, errors.Join(fmt.Errorf("verification: %s: %q: it is a sentence, and says what to look for", searchedFile, s.Asked), err)
		}
	}
	set.sentences = sentences
	set.groups = make([]kindGroup, len(groups))
	out := set.groups
	for i, g := range groups {
		out[i].name = g.Name
		for _, name := range g.Kinds {
			k := kinds[name]
			if k == nil {
				return nil, fmt.Errorf("verification: %s: the group %q has the kind %q, which has no file or stands twice", groupsFile, g.Name, name)
			}
			delete(kinds, name)
			if err := errors.Join(k.check(), k.sentencesOf(sentences)); err != nil {
				return nil, fmt.Errorf("verification: %s.json: %w", name, err)
			}
			out[i].kinds = append(out[i].kinds, k)
		}
	}
	for name := range kinds {
		return nil, fmt.Errorf("verification: %s: no group has the kind %q", groupsFile, name)
	}
	return set, nil
}

// strictly decodes one JSON value. A member the code does not read is refused: it would say something nobody acts on.
func strictly(text []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("there is text after the value")
	}
	return nil
}

// sentencesOf finds the sentences that Asked names.
func (k *Kind) sentencesOf(all []string) error {
	for _, start := range k.Asked {
		s, err := sentenceOf(all, start)
		if err != nil {
			return err
		}
		k.Sentences = append(k.Sentences, s)
	}
	return nil
}

// sentenceOf is the one sentence whose first words are start.
func sentenceOf(all []string, start string) (string, error) {
	var found []string
	for _, s := range all {
		rest, ok := strings.CutPrefix(s, start)
		next, _ := utf8.DecodeRuneInString(rest)
		if ok && !unicode.IsLetter(next) && !unicode.IsDigit(next) {
			found = append(found, s)
		}
	}
	if start == "" || len(found) != 1 {
		return "", fmt.Errorf("%d sentences begin with %q, not one", len(found), start)
	}
	return found[0], nil
}

// check reports what the kind lacks.
func (k *Kind) check() error {
	switch {
	case k.Title == "" || len(k.Asked) == 0:
		return errors.New("a kind has a title and asks something")
	case len(k.Search) == 0:
		return errors.New("a kind says what to look for where the graph finds nothing")
	case k.Rest && !k.IsFunction:
		return errors.New("what is left of the code are functions")
	case (k.Document == "") != (len(k.Lists) == 0):
		return errors.New("a kind has a document where it has lists")
	case slices.Contains(k.Lists, "") || len(slices.Compact(slices.Sorted(slices.Values(k.Lists)))) != len(k.Lists):
		return errors.New("a list has no name, or stands twice")
	}
	for list, own := range k.ByList {
		if err := areLists(k.Lists, []string{list}); err != nil || reflect.DeepEqual(own, KindWays{}) {
			return fmt.Errorf("byList: %q is no list of the kind, or has no way of its own", list)
		}
	}
	for _, list := range k.Lists {
		if err := k.waysOf(list).check(); err != nil {
			return fmt.Errorf("the list %s: %w", list, err)
		}
	}
	for _, c := range k.Unknown {
		if err := c.check(k.Lists); err != nil || c.Text == "" || c.Is == IsUnpublished {
			return errors.Join(fmt.Errorf("unknown %q: it has a text and a fact the graph has a field for", c.Text), err)
		}
	}
	for name, t := range k.Counts {
		if err := t.check(k.Lists); err != nil {
			return fmt.Errorf("the count %s: %w", name, err)
		}
	}
	if o := k.Order; (o.Text == "") != (len(o.By) == 0) {
		return errors.New("the order has a text and says by what")
	}
	for _, by := range k.Order.By {
		counts := len(by.Distinct) > 0 && len(k.Counts[by.Count].Members) > 0
		if (by.Number == "" && !counts) || (by.Number != "" && (by.Count != "" || len(by.Distinct) > 0)) {
			return errors.New("the order has a count of the kind with the fields by which two are one, or a number")
		}
	}
	for _, x := range k.Excluded {
		if err := x.check(k); err != nil || x.Reason == "" {
			return errors.Join(fmt.Errorf("excluded %q: it has a reason and rests on a fact", x.Reason), err)
		}
	}
	for _, b := range k.Behind {
		if err := b.check(k); err != nil || b.Text == "" || b.Reason != "" {
			return errors.Join(fmt.Errorf("behind %q: it has a text and rests on a fact", b.Text), err)
		}
	}
	return nil
}

func (b Behind) check(k *Kind) error {
	if err := b.Rule.check(k); err != nil {
		return err
	}
	if !b.own() {
		return nil
	}
	if b.Throughout {
		return errors.New("a row that is a candidate by ways of its own is not one of a candidate's many")
	}
	return b.KindWays.check()
}

// own is whether its rows are candidates by ways of their own.
func (b Behind) own() bool { return !reflect.DeepEqual(b.KindWays, KindWays{}) }

func (t Tally) check(lists []string) error {
	if len(t.Members) == 0 {
		return errors.New("it does not say which members")
	}
	for _, x := range t.But {
		if err := x.check(lists); err != nil {
			return err
		}
	}
	return areLists(lists, slices.Collect(maps.Keys(t.Members)))
}

func (r Rule) check(k *Kind) error {
	if r.Count == "" {
		if len(r.Distinct) > 0 || r.Fewer != 0 {
			return errors.New("it says how to count and not what")
		}
		return r.Exclusion.check(k.Lists)
	}
	switch {
	case r.Field != "" || r.Is != "" || r.byValues():
		return errors.New("it rests on one thing: a fact, or a count")
	case r.Fewer < 1:
		return errors.New("there are never fewer than none")
	case len(r.Distinct) == 0:
		return errors.New("it does not say by which fields two are one")
	case len(k.Counts[r.Count].Members) == 0:
		return fmt.Errorf("the kind has no count %q", r.Count)
	}
	if r.With != nil {
		if err := r.With.check(k.Lists); err != nil {
			return err
		}
	}
	return areLists(k.Lists, r.Lists)
}

// holds reports whether r, a rule of k, holds at the row p of list.
func (r Rule) holds(k *Kind, list string, p map[string]any) (bool, error) {
	if r.Count == "" {
		return r.Exclusion.holds(list, p)
	}
	if _, counts := k.Counts[r.Count].Members[list]; !counts || !asked(r.Lists, list) {
		return false, nil
	}
	if r.With != nil {
		if with, err := r.With.holds(list, p); err != nil || !with {
			return false, err
		}
	}
	members, err := k.Counts[r.Count].of(list, p)
	if err != nil {
		return false, err
	}
	counted, err := distinct(members, r.Distinct)
	return len(counted) < r.Fewer, err
}

// of are the members of the row p of list that count, none where the count has no way for the list.
func (t Tally) of(list string, p map[string]any) ([]map[string]any, error) {
	way, counts := t.Members[list]
	if !counts {
		return nil, nil
	}
	members := []map[string]any{p}
	if way != "" {
		members = nil
		for _, one := range strings.Split(way, ",") {
			more, err := membersOf(p, strings.TrimSpace(one))
			if err != nil {
				return nil, err
			}
			members = append(members, more...)
		}
	}
	var out []map[string]any
	for _, m := range members {
		but, err := oneHolds(t.But, list, m)
		if err != nil {
			return nil, err
		}
		if !but {
			out = append(out, m)
		}
	}
	return out, nil
}

// oneHolds is whether one of xs holds at p. One that the graph refused to answer does not.
func oneHolds(xs []Exclusion, list string, p map[string]any) (bool, error) {
	for _, x := range xs {
		if holds, err := unlessRefused(x.holds(list, p)); err != nil || holds {
			return holds, err
		}
	}
	return false, nil
}

// distinct are the members by their values in the fields: those with the same are one.
func distinct(members []map[string]any, fields []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, m := range members {
		var is []any
		for _, field := range fields {
			vs, _, err := values(m, field)
			if err != nil {
				return nil, err
			}
			is = append(is, vs)
		}
		out[fmt.Sprintf("%q", is)] = true
	}
	return out, nil
}

// membersOf are the objects at the end of the way, each with the one it is in as "of": the member of the last list on the
// way, or p. That has all but what the way leads to. One that is null is none.
func membersOf(p map[string]any, way string) ([]map[string]any, error) {
	objects, err := objectsAt(p, way)
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for _, o := range objects {
		why, null := o[nullMember]
		if r, ok := why.(refused); ok {
			return nil, fmt.Errorf("%s: %w", way, r)
		}
		if !null {
			out = append(out, o)
		}
	}
	return out, nil
}

// objectsAt are the membersOf p and those that are null, or that the graph refused: an object with its "of", every other
// field of which is null.
func objectsAt(p map[string]any, way string) ([]map[string]any, error) {
	return objectsBelow(p, inside(p, nil, way), way)
}

// inside is the row p, itself in of, as a member of the next list on the way has it: without that list.
func inside(p, of map[string]any, way string) map[string]any {
	out := maps.Clone(p)
	name, rest, _ := strings.Cut(way, ".")
	if object, ok := p[name].(map[string]any); ok && rest != "" {
		out[name] = inside(object, nil, rest)
	} else {
		delete(out, name)
	}
	if of != nil {
		out[ofMember] = of
	}
	return out
}

func objectsBelow(at, of map[string]any, way string) ([]map[string]any, error) {
	name, rest, more := strings.Cut(way, ".")
	vs, _, err := values(at, name)
	if r := (refused{}); !more && errors.As(err, &r) {
		return []map[string]any{{nullMember: r, ofMember: of}}, nil
	}
	if err != nil {
		return nil, err
	}
	_, isList := at[name].([]any)
	var out []map[string]any
	for _, v := range vs {
		m, ok := v.(map[string]any)
		if _, has := m[ofMember]; (has && name != ofMember) || (!ok && v != nil) {
			return nil, fmt.Errorf("%s: %v is no object, or the document asks a field %s, the name of the row a member is in", name, v, ofMember)
		}
		switch {
		case v == nil:
			out = append(out, map[string]any{nullMember: nil, ofMember: of})
		case !more:
			out = append(out, inside(m, of, ""))
		default:
			next := of
			if isList {
				next = inside(m, of, rest)
			}
			deeper, err := objectsBelow(m, next, rest)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			out = append(out, deeper...)
		}
	}
	return out, nil
}

func (w KindWays) check() error {
	switch {
	case w.Named == "":
		return errors.New("it does not say which field is the name of a candidate")
	case len(w.Identity) > 0:
		return errors.New("a candidate is one by its name and its place, and has no other identity")
	case w.IsFunction && (len(w.Functions) > 0 || w.File != ""):
		return errors.New("a candidate is a function itself, and yet has functions or a file")
	case slices.Contains(w.Functions, ""):
		return errors.New("a field of the functions has no name")
	}
	return nil
}

// waysOf are the ways of one list: its own, and the kind's where it has none.
func (k *Kind) waysOf(list string) KindWays {
	out, own := k.KindWays, k.ByList[list]
	for _, w := range []struct{ out, own *string }{
		{&out.Named, &own.Named}, {&out.Each, &own.Each}, {&out.Place, &own.Place}, {&out.PlaceElse, &own.PlaceElse},
		{&out.Line, &own.Line}, {&out.File, &own.File},
	} {
		*w.out = cmp.Or(*w.own, *w.out)
	}
	if own.Functions != nil {
		out.Functions = own.Functions
	}
	out.IsFunction = own.IsFunction || out.IsFunction
	return out
}
