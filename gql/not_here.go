package gql

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/spelling"
)

// readLanguages are the languages Scrinia reads, by the names the graph gives them.
var readLanguages = []string{"C/C++", "Go", "Java", "Python", "Ruby", "Rust", "Solidity", "TypeScript/JavaScript"}

// codeLists are the lists of the query about code that take a place. The others are about configuration, which a repository may well not
// have where it is looked for (".github/"): of those a hint says that no file is there (hinting.absentPlaces).
var codeLists = []string{"functions", "ops", "conditions", "fields", "types", "routes", "entries", "regions", "loops", "syncObjects", "files", "sourceLines"}

// onlyWhatIsHere refuses field list of the query where its language or in names what the graph does not have, and writes a language as the
// graph does. An empty list would be complete there, and read as code that has nothing of what was asked.
func (e *Engine) onlyWhatIsHere(ctx context.Context, list string, args map[string]any) error {
	if !e.cfg.RefuseAbsent {
		return nil
	}
	if asked := strArg(args, "language"); asked != "" {
		language, err := e.languageHere(ctx, asked)
		if err != nil {
			return err
		}
		args["language"] = language
	}
	in := strArg(args, "in")
	if in == "" || !slices.Contains(codeLists, list) {
		return nil
	}
	absent, err := e.absentPlace(ctx, in)
	if err != nil || absent == "" {
		return err
	}
	return refuse("%s", absent)
}

// languageHere is the language of the graph that asked names, whole or by one of its parts ("typescript"), in any case of its letters. The
// repository's files tell it, test code and generated files too; its functions, which are many more, are looked at where none does.
func (e *Engine) languageHere(ctx context.Context, asked string) (string, error) {
	named := func(language string) bool {
		return strings.EqualFold(language, asked) ||
			slices.ContainsFunc(strings.Split(language, "/"), func(part string) bool { return strings.EqualFold(part, asked) })
	}
	var here []string
	for _, of := range []struct {
		kind string
		w    when
	}{{"file", when{"codeOrigin": []string{"Repository"}}}, {"callable", production(true)}} {
		groups, _, _, err := e.grouped(ctx, []string{of.kind}, of.w, "attr:language")
		if err != nil {
			return "", fmt.Errorf("gql: the languages of the graph: %w", err)
		}
		for _, g := range groups {
			if slices.Contains(readLanguages, g.key) && !slices.Contains(here, g.key) {
				here = append(here, g.key)
			}
		}
		if i := slices.IndexFunc(here, named); i >= 0 {
			return here[i], nil
		}
	}
	slices.Sort(here)
	has := strings.Join(here, ", ")
	if has == "" {
		has = "no code that is read"
	}
	if i := slices.IndexFunc(readLanguages, named); i >= 0 {
		return "", refuse("language %q: this graph has no %s. It has %s", asked, readLanguages[i], has)
	}
	return "", refuse("language %q: this graph has %s", asked, has)
}

// absentPlace says of in that no file of the graph begins so, with the directories and files that are nearly named so; "" where one does.
func (e *Engine) absentPlace(ctx context.Context, in string) (string, error) {
	files := func(w when) ([]*query.Node, error) {
		s, err := findStep([]string{"file"}, w)
		if err != nil {
			return nil, err
		}
		got, err := e.rn.run(ctx, recipe{s})
		if err != nil {
			return nil, fmt.Errorf("gql: the files under %s: %w", in, err)
		}
		return wrap(got).results(), nil
	}
	under, err := files(when{"name": nameOf("path", "^"+regexp.QuoteMeta(in))})
	if err != nil || len(under) > 0 {
		return "", err
	}
	all, err := files(when{"codeOrigin": []string{"Repository"}})
	if err != nil {
		return "", err
	}
	paths := make([]string, len(all))
	for i, f := range all {
		paths[i] = f.File
	}
	return fmt.Sprintf("in %q: no file of this graph begins so%s", in, spelling.Text(nearPlaces(in, paths))), nil
}

var lineOfPlace = regexp.MustCompile(`:\d+$`)

// nearPlaces are the directories and files among paths that in nearly names: those it names from a directory further down ("worker/" for
// "internal/worker/"), else those of as many parts that are spelled nearly so.
func nearPlaces(in string, paths []string) []string {
	in = strings.Trim(lineOfPlace.ReplaceAllString(in, ""), "/")
	parts := strings.Count(in, "/") + 1
	seen := map[string]bool{}
	var below, spelled []spelling.Near
	for _, p := range paths {
		steps := strings.SplitAfter(p, "/")
		for i := range steps {
			at := strings.Join(steps[:i+1], "")
			if seen[at] {
				continue
			}
			seen[at] = true
			plain := strings.TrimSuffix(at, "/")
			switch {
			case plain == in, strings.HasSuffix(plain, "/"+in):
				below = append(below, spelling.Near{Name: at, D: i})
			case i+1 == parts:
				spelled = append(spelled, spelling.Near{Name: at, D: spelling.Distance(strings.ToLower(in), strings.ToLower(plain))})
			}
		}
	}
	if len(below) > 0 {
		return spelling.Nearest(below, math.MaxInt)
	}
	return spelling.Nearest(spelled, spelling.Apart(in))
}

// namedKinds are the nodes a list of the query finds by name: what they are, and the name predicate of all of them.
var namedKinds = map[string]struct {
	kind, of string
	where    when
}{
	"functions": {"callable", "callable", when{"repo": "yes"}},
	"fields":    {"decl", "variable", nil},
	"types":     {"decl", "type", nil},
}

// nearNames are the names of what the list of the query finds that name, which none of them has, is nearly: none where one has it, and
// the list is empty for another reason.
func (e *Engine) nearNames(ctx context.Context, list, name string) ([]string, error) {
	of := namedKinds[list]
	find := func(regex string) ([]*query.Node, error) {
		w := when{"name": nameOf(of.of, regex)}
		for k, v := range of.where {
			w[k] = v
		}
		s, err := findStep([]string{of.kind}, w)
		if err != nil {
			return nil, err
		}
		got, err := e.rn.run(ctx, recipe{s})
		if err != nil {
			return nil, fmt.Errorf("gql: the names near %s: %w", name, err)
		}
		return wrap(got).results(), nil
	}
	have, err := find(nameRegex(name))
	if err != nil || len(have) > 0 {
		return nil, err
	}
	all, err := find(".")
	if err != nil {
		return nil, err
	}
	text, _ := askedName(name)
	text = strings.Trim(text, "*.")
	return e.shortened(spelling.Nearest(spelledAs(text, all), spelling.Apart(text))), nil
}

// spelledAs are the names of nodes with how far each is from text: by as many of its last parts as text has.
func spelledAs(text string, nodes []*query.Node) []spelling.Near {
	parts := len(nameSeparators.Split(text, -1))
	out := make([]spelling.Near, len(nodes))
	for i, n := range nodes {
		out[i] = spelling.Near{Name: n.Name, D: spelling.Distance(strings.ToLower(text), strings.ToLower(spelling.LastParts(n.Name, parts)))}
	}
	return out
}

func (e *Engine) shortened(names []string) []string {
	for i, n := range names {
		names[i] = e.short(n)
	}
	return names
}
