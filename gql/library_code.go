package gql

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Of a library the graph has the declarations that the repository's code can name: types with their fields, and the signatures of what is
// called. What its functions do is in no list. A list asked of such a place, or of the inside of such a function, is therefore empty for a
// reason that is not the code's: it has a gap, and is never complete.

// howToRead is what makes a library's code askable.
const howToRead = "Index the library's checkout together with the repository to ask of its code: scrinia index -as NAME PATH LIBRARY-PATH"

// libraryPlaces begins the place of every file of a library (lang.LibraryRunPrefix).
const libraryPlaces = "@lib/"

// functionArgs are the arguments by which a list of the query names the functions it is of, by list.
var functionArgs = map[string]string{"functions": "named", "ops": "owner", "conditions": "owner", "regions": "owner", "loops": "owner"}

// withLibraryGap adds to v, the answer of field list of the query asked with args, the gap of a question that is of a library's code.
func (e *Engine) withLibraryGap(ctx context.Context, list string, args map[string]any, v any) (any, error) {
	o, ok := v.(*obj)
	if !ok || o == nil || o.vals["complete"] == nil {
		return v, nil
	}
	in := strArg(args, "in")
	if list == "at" {
		in, _, _ = splitPlace(strArg(args, "place"))
	}
	g, err := e.libraryPlaceGap(ctx, in)
	if err != nil {
		return nil, err
	}
	if total, _ := o.vals["total"].(int); g == nil && total == 0 {
		if g, err = e.libraryFunctionGap(ctx, strArg(args, functionArgs[list])); err != nil {
			return nil, err
		}
	}
	if g != nil {
		addGaps(o, []*obj{g})
	}
	return o, nil
}

// libraryPlaceGap is the gap of a list asked of the files under in, nil where none of them is a library's.
func (e *Engine) libraryPlaceGap(ctx context.Context, in string) (*obj, error) {
	if in == "" {
		return nil, nil // the repository's own code
	}
	s, err := findStep([]string{"file"}, when{"codeOrigin": []string{"Library"}, "name": nameOf("path", "^"+regexp.QuoteMeta(in))})
	if err != nil {
		return nil, err
	}
	got, err := e.rn.run(ctx, recipe{s})
	if err != nil {
		return nil, fmt.Errorf("gql: the library files under %s: %w", in, err)
	}
	if len(got.Result) == 0 {
		return nil, nil
	}
	return libraryGap(in, "this is a library's code. Of it the graph has only the declarations that the repository can name (types, fields, "+
		"signatures), and nothing of what its functions do. "+howToRead), nil
}

// libraryFunctionGap is the gap of a list asked of the functions that name names, where code of the repository calls one of that name whose
// body is not in the graph; nil where none does. It is asked where no function of the repository is found by the name.
func (e *Engine) libraryFunctionGap(ctx context.Context, name string) (*obj, error) {
	fns, own, err := e.withoutBody(ctx, name)
	if err != nil || own || name == "" {
		return nil, err
	}
	if len(fns) == 0 {
		pkg, err := e.libraryPackage(ctx, name)
		if err != nil || pkg == "" {
			return nil, err
		}
		return libraryGap(pkg, "no function that is read has this name, and a library's package has: its functions are not listed. "+howToRead), nil
	}
	return libraryGap(e.short(fns[0].Name), fmt.Sprintf("%d function%s of this name %s called here and %s no body in the graph (a library's, or a "+
		"method that is only declared): what is inside is not known. %s", len(fns), plural(len(fns)), be(len(fns)), have(len(fns)), howToRead)), nil
}

// libraryPackage is a package of a library that name, the name of a function, begins with ("server.New", "x/server.Server.Attach") or is a
// part of ("x/server"); "" where none is. What such a package has beside what is called is not in the graph.
func (e *Engine) libraryPackage(ctx context.Context, name string) (string, error) {
	text, _ := askedName(name)
	text = strings.Trim(text, "*.")
	at := strings.LastIndexByte(text, '/') + 1
	first, _, _ := strings.Cut(text[at:], ".")
	if first == "" {
		return "", nil
	}
	begins := text[:at] + first
	s, err := findStep([]string{"unit"}, when{"codeOrigin": []string{"Library"}})
	if err != nil {
		return "", err
	}
	got, err := e.rn.run(ctx, recipe{s})
	if err != nil {
		return "", fmt.Errorf("gql: the packages of libraries: %w", err)
	}
	var found []string
	for _, n := range wrap(got).results() {
		if pkg := attr(n, "package"); pkg == begins || strings.HasSuffix(pkg, "/"+begins) || at > 0 && strings.Contains(pkg, text) {
			found = append(found, pkg)
		}
	}
	if len(found) == 0 {
		return "", nil
	}
	return slices.Min(found), nil
}

// withoutBody are the functions named name that code of the repository calls and that have no body in the graph; own is whether the
// repository has one of that name.
func (e *Engine) withoutBody(ctx context.Context, name string) (fns []*query.Node, own bool, err error) {
	if name == "" {
		return nil, false, nil
	}
	named := func(repo string) ([]*query.Node, error) {
		s, err := findStep([]string{"callable"}, when{"repo": repo, "name": nameOf("callable", nameRegex(name))})
		if err != nil {
			return nil, err
		}
		got, err := e.rn.run(ctx, recipe{s})
		if err != nil {
			return nil, fmt.Errorf("gql: the functions named %s: %w", name, err)
		}
		return wrap(got).results(), nil
	}
	have, err := named("yes")
	if err != nil || len(have) > 0 {
		return nil, true, err
	}
	fns, err = named("no")
	slices.SortFunc(fns, func(a, b *query.Node) int { return strings.Compare(a.Name, b.Name) })
	return fns, false, err
}

func libraryGap(at, read string) *obj {
	g := newObj("Gap")
	g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"], g.vals["read"] = "absent", "LibraryBodyNotImported", nil, at, read
	return g
}

func be(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

func have(n int) string {
	if n == 1 {
		return "has"
	}
	return "have"
}
