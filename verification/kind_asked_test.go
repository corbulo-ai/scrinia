package verification

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"text/scanner"
)

// A kind may read a field only of what its document asks. The graph shows it only where it has a row of the list, which few
// programs have of every kind: here each list has a row, made of the document itself, and all that the kind says of its
// lists is read from it.
func TestKinds_theDocumentAsksWhatIsRead(t *testing.T) {
	kinds, err := kindsIn(kindFiles)
	if err != nil {
		t.Fatal(err)
	}
	types, err := fieldTypes()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range kinds.groups {
		for _, k := range g.kinds {
			for _, list := range k.Lists {
				if err := k.readsAll(list, kinds.code, types); err != nil {
					t.Errorf("%s: %s: %v", k.Name, list, err)
				}
			}
		}
	}
	broken := *kinds.groups[0].kinds[0]
	broken.Place = "nowhere"
	if err := broken.readsAll(broken.Lists[0], kinds.code, types); err == nil || !strings.Contains(err.Error(), "does not ask nowhere") {
		t.Errorf("a field that is not asked: got %v", err)
	}
}

// readsAll reads a row of list by every way and every rule of the kind, whether or not another holds before it.
func (k *Kind) readsAll(list string, code codeClasses, types schemaTypes) error {
	row, err := rowAsked(k.Document, list, types)
	if err != nil {
		return err
	}
	ways := k.waysOf(list)
	rows := []map[string]any{row}
	if ways.Each != "" {
		if rows, err = objectsAt(row, ways.Each); err != nil {
			return err
		}
	}
	for _, p := range rows {
		if _, err := ways.candidate(p, code, filesOf{}); err != nil {
			return err
		}
		if ways.Place == "" && ways.PlaceElse != "" {
			if _, _, err := values(p, ways.PlaceElse); err != nil {
				return err
			}
		}
		for _, x := range k.Excluded {
			if _, err := x.holds(k, list, p); err != nil {
				return fmt.Errorf("excluded %q: %w", x.Reason, err)
			}
		}
		for _, b := range k.Behind {
			_, err := b.holds(k, list, p)
			if err == nil && asked(b.Lists, list) {
				_, err = knownUpTo(p, cmp.Or(k.Counts[b.Count].Members[list], b.Field))
			}
			if err == nil && b.own() && asked(b.Lists, list) {
				_, err = b.candidate(p, code, filesOf{})
			}
			if err != nil {
				return fmt.Errorf("behind %q: %w", b.Text, err)
			}
		}
		for _, c := range k.Unknown {
			if _, err := c.holds(list, p); err != nil {
				return fmt.Errorf("unknown %q: %w", c.Text, err)
			}
		}
		for _, by := range k.Order.By {
			if _, err := k.rank(by, list, p); err != nil {
				return fmt.Errorf("the order: %w", err)
			}
		}
	}
	return nil
}

// rowAsked is a row of the operation as the graph would give it if every object were there, every list had one member and
// every value were null.
func rowAsked(document, operation string, types schemaTypes) (map[string]any, error) {
	d := asking{tokens: tokensOf(strings.ReplaceAll(document, "#", "//")), types: types}
	start, err := d.selection("query", operation)
	if err != nil {
		return nil, err
	}
	answer := map[string]any{}
	if _, err := d.fill(start, "Query", answer); err != nil {
		return nil, err
	}
	for _, list := range answer {
		if of, ok := list.(map[string]any); ok {
			if rows, ok := of[listRows].([]any); ok {
				return rows[0].(map[string]any), nil
			}
		}
	}
	return nil, fmt.Errorf("%s asks no list", operation)
}

// schemaTypes are the types of the schema's fields as they are written ("[Op!]!"), by the type that has the field.
type schemaTypes map[string]map[string]string

// asking is a document, and what its fields are.
type asking struct {
	tokens []string
	types  schemaTypes
}

func tokensOf(text string) []string {
	var s scanner.Scanner
	s.Init(strings.NewReader(text))
	var out []string
	for t := s.Scan(); t != scanner.EOF; t = s.Scan() {
		out = append(out, s.TokenText())
	}
	return out
}

func fieldTypes() (schemaTypes, error) {
	text, err := os.ReadFile(filepath.Join("..", "gql", "schema.graphql"))
	if err != nil {
		return nil, err
	}
	plain := string(text)
	for _, no := range []string{`(?s)""".*?"""`, `"(\\.|[^"\\\n])*"`, `#[^\n]*`, `@\w+`, `\([^()]*\)`} { // arguments may hold others: until none is left
		for was := ""; was != plain; {
			was, plain = plain, regexp.MustCompile(no).ReplaceAllString(plain, "")
		}
	}
	out := schemaTypes{}
	for _, t := range regexp.MustCompile(`(?s)(?:type|interface)\s+(\w+)[^{}]*\{(.*?)\}`).FindAllStringSubmatch(plain, -1) {
		out[t[1]] = map[string]string{}
		for _, f := range regexp.MustCompile(`(\w+)\s*:\s*([\[\]\w!]+)`).FindAllStringSubmatch(t[2], -1) {
			out[t[1]][f[1]] = f[2]
		}
	}
	return out, nil
}

// selection is where what the named query or fragment selects begins.
func (d asking) selection(kind, name string) (int, error) {
	for i := range len(d.tokens) - 1 {
		if d.tokens[i] == kind && d.tokens[i+1] == name {
			for i += 2; d.tokens[i] != "{"; i++ {
			}
			return i + 1, nil
		}
	}
	return 0, fmt.Errorf("the document has no %s %s", kind, name)
}

// fill gives into what is selected from at on of an object of the type, and says where that ends.
func (d asking) fill(at int, of string, into map[string]any) (int, error) {
	for d.tokens[at] != "}" {
		if d.tokens[at] == "." { // ...name
			start, err := d.selection("fragment", d.tokens[at+3])
			if err != nil {
				return 0, err
			}
			if _, err := d.fill(start, of, into); err != nil {
				return 0, err
			}
			at += 4
			continue
		}
		name, field := d.tokens[at], d.tokens[at]
		if at++; d.tokens[at] == ":" {
			field = d.tokens[at+1]
			at += 2
		}
		is, ok := d.types[of][field]
		if !ok {
			return 0, fmt.Errorf("the schema has no %s.%s", of, field)
		}
		if d.tokens[at] == "(" {
			for ; d.tokens[at] != ")"; at++ {
			}
			at++
		}
		switch {
		case d.tokens[at] == "{":
			object := map[string]any{}
			switch have := into[name].(type) { // two parts of the document may each ask something of it
			case map[string]any:
				object = have
			case []any:
				object = have[0].(map[string]any)
			}
			end, err := d.fill(at+1, strings.Trim(is, "[]!"), object)
			if err != nil {
				return 0, err
			}
			at, into[name] = end+1, any(object)
			if strings.HasPrefix(is, "[") {
				into[name] = []any{object}
			}
		case field == listTotal:
			into[name] = float64(1)
		case field == listComplete:
			into[name] = true
		default:
			into[name] = nil
		}
	}
	return at, nil
}
