package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/corbulo-ai/scrinia/verification"
)

// ownNames are what -name gives: by a name that the document of a rule has, those to put in its place.
type ownNames []ownName

type ownName struct {
	old string
	new []string
}

// String and Set make them a flag that may be given more than once.
func (n *ownNames) String() string { return "" }

func (n *ownNames) Set(text string) error {
	old, given, ok := strings.Cut(text, "=")
	is := ownName{old: strings.TrimSpace(old)}
	for name := range strings.SplitSeq(given, ",") {
		if name = strings.TrimSpace(name); name != "" {
			is.new = append(is.new, name)
		}
	}
	if !ok || is.old == "" || len(is.new) == 0 {
		return fmt.Errorf("%q: want OLD=NEW or OLD=NEW,NEW", text)
	}
	if slices.ContainsFunc(*n, func(x ownName) bool { return x.old == is.old }) {
		return fmt.Errorf("%s is given twice: put all its names after one =", is.old)
	}
	*n = append(*n, is)
	return nil
}

// nameArguments are the arguments of a document that name functions, fields, types or folders of a repository, target's among them.
var nameArguments = []string{"callee", "calls", "notCalls", "named", "name", "field", "owner", "of", "implements", "in"}

// valueArguments are those of a value. Only a rule that has no names is about one, a port or a text of an example, and can be given another.
var valueArguments = []string{"value", "literal"}

// nameIn is one name in a document, or several that an argument of one text gives with "|".
type nameIn struct {
	at    *ast.Value
	list  bool // it stands in a list
	texts []string
}

// namesIn are the names in the document, in the order they stand there.
func namesIn(document string) ([]nameIn, error) {
	doc, err := parser.ParseQuery(&ast.Source{Input: document})
	if err != nil {
		return nil, fmt.Errorf("the document of the rule: %w", err)
	}
	if out := stringsOf(doc, nameArguments); len(out) > 0 {
		return out, nil
	}
	return stringsOf(doc, valueArguments), nil
}

// stringsOf are the texts that the document gives as one of arguments, in the order they stand there.
func stringsOf(doc *ast.QueryDocument, arguments []string) []nameIn {
	var out []nameIn
	add := func(v *ast.Value, list bool) {
		if v.Kind == ast.StringValue && v.Raw != "" {
			out = append(out, nameIn{v, list, strings.Split(v.Raw, "|")})
		}
	}
	var within func(name string, v *ast.Value)
	within = func(name string, v *ast.Value) {
		switch {
		case v.Kind == ast.ObjectValue: // target, before
			for _, c := range v.Children {
				within(c.Name, c.Value)
			}
		case !slices.Contains(arguments, name):
		case v.Kind == ast.ListValue:
			for _, c := range v.Children {
				add(c.Value, true)
			}
		default:
			add(v, false)
		}
	}
	var fields func(ast.SelectionSet)
	fields = func(set ast.SelectionSet) {
		for _, s := range set {
			switch s := s.(type) {
			case *ast.Field:
				for _, a := range s.Arguments {
					within(a.Name, a.Value)
				}
				fields(s.SelectionSet)
			case *ast.InlineFragment:
				fields(s.SelectionSet)
			}
		}
	}
	for _, o := range doc.Operations {
		fields(o.SelectionSet)
	}
	for _, f := range doc.Fragments {
		fields(f.SelectionSet)
	}
	slices.SortStableFunc(out, func(a, b nameIn) int { return a.at.Position.Start - b.at.Position.Start })
	return out
}

// eachName are the names of the document, each once.
func eachName(in []nameIn) []string {
	var out []string
	for _, n := range in {
		for _, text := range n.texts {
			if !slices.Contains(out, text) {
				out = append(out, text)
			}
		}
	}
	return out
}

// withNames is rule r with the names n in its document. A name that the document does not have is an error, with those that it has.
func withNames(r verification.RuleFile, n ownNames) (verification.RuleFile, error) {
	if len(n) == 0 {
		return r, nil
	}
	in, err := namesIn(r.Document)
	if err != nil {
		return r, err
	}
	have := eachName(in)
	for _, x := range n {
		if !slices.Contains(have, x.old) {
			return r, fmt.Errorf("-name %s: rule %d has no such name; it has %s", x.old, r.Number, strings.Join(have, ", "))
		}
	}
	document := []rune(r.Document)           // the parser counts places in characters
	for _, is := range slices.Backward(in) { // from the end, so that the places before stay
		var texts []string
		changed := false
		for _, text := range is.texts {
			i := slices.IndexFunc(n, func(x ownName) bool { return x.old == text })
			if i < 0 {
				texts = append(texts, text)
				continue
			}
			changed, texts = true, append(texts, n[i].new...)
		}
		if !changed {
			continue
		}
		if !is.list && len(is.texts) == 1 && len(texts) > 1 {
			return r, fmt.Errorf("-name %s: it stands where one name goes, and %d are given: run the rule once for each", is.texts[0], len(texts))
		}
		start, end := is.at.Position.Start, is.at.Position.End
		if old := strconv.Quote(is.at.Raw); start < 0 || end > len(document) || string(document[start:end]) != old {
			return r, fmt.Errorf("-name: %s is not where the document of rule %d has it", old, r.Number)
		}
		written := []string{strings.Join(texts, "|")}
		if is.list {
			written = texts
		}
		for i, text := range written {
			written[i] = strconv.Quote(text)
		}
		document = slices.Concat(document[:start], []rune(strings.Join(written, ", ")), document[end:])
	}
	r.Document = string(document)
	return r, nil
}

// foreign says of a rule whose names are of an example that it has to be given the repository's own.
func foreign(r verification.RuleFile) (string, error) {
	in, err := namesIn(r.Document)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("its names are of an example, so it may find nothing here. Put yours in with -name 'OLD=NEW,NEW' before the command, where OLD is one of: %s\nwhat they stand for: %s\n",
		strings.Join(eachName(in), ", "), r.Names), nil
}

// namesFit refuses -name with anything but one rule that has the names.
func namesFit(command string, n ownNames) error {
	if len(n) == 0 {
		return nil
	}
	row := command
	if of, is := proves(command); is {
		row = of
	} else if of, is := models(command); is {
		row = of
	}
	if !ofRules(row) || row == allRules {
		return errors.New("-name goes with one rule: rule <number>, prove rule <number> or model rule <number>")
	}
	all, err := verification.RuleFiles()
	if err != nil {
		return err
	}
	r, err := ruleNamed(all, row)
	if err != nil {
		return err
	}
	_, err = withNames(r, n)
	return err
}
