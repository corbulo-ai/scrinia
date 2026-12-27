// Package recipes holds a tested GraphQL document for each question people ask of code, with how to read its answer and
// what goes wrong with it. A reader finds the one nearest to its question by words, and changes the names in it.
package recipes

import (
	"embed"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"unicode"
)

//go:embed recipe/*.graphql
var files embed.FS

// Recipe is one question and the document that asks it.
type Recipe struct {
	Name     string
	Question string
	Text     string // the file: the question and its notes as comments, then the document
	words    []string
}

const extension = ".graphql"

// All are the recipes by name.
var All = sync.OnceValues(func() ([]Recipe, error) {
	names, err := fs.Glob(files, "recipe/*"+extension)
	if err != nil {
		return nil, fmt.Errorf("listing the recipes: %w", err)
	}
	all := make([]Recipe, 0, len(names))
	for _, name := range names {
		b, err := files.ReadFile(name)
		if err != nil {
			return nil, fmt.Errorf("reading a recipe: %w", err)
		}
		r := Recipe{Name: strings.TrimSuffix(strings.TrimPrefix(name, "recipe/"), extension)}
		var shown []string
		for i, line := range strings.Split(string(b), "\n") {
			if i == 0 {
				r.Question = strings.TrimPrefix(line, "# ")
			}
			if words, ok := strings.CutPrefix(line, "# words: "); ok {
				r.words = stems(words)
				continue
			}
			shown = append(shown, line)
		}
		r.Text = strings.Join(shown, "\n")
		if !strings.HasPrefix(string(b), "# ") || len(r.words) == 0 {
			return nil, fmt.Errorf("recipe %s begins with no question, or states no words", r.Name)
		}
		all = append(all, r)
	}
	return all, nil
})

// Find are the recipes that share a word with text, the nearest first. The name of a recipe finds that one alone.
func Find(text string) ([]Recipe, error) {
	all, err := All()
	if err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(all, func(r Recipe) bool { return r.Name == strings.TrimSpace(text) }); i >= 0 {
		return all[i : i+1], nil
	}
	points := map[string]int{}
	for _, w := range stems(text) {
		weight := map[string]int{}
		for _, r := range all {
			switch {
			case slices.Contains(stems(r.Name+" "+r.Question), w):
				weight[r.Name] = 3
			case slices.Contains(r.words, w):
				weight[r.Name] = 2
			}
		}
		for name, n := range weight { // a word of many recipes tells little of which is meant
			points[name] += n * len(all) / len(weight)
		}
	}
	var found []Recipe
	for _, r := range all {
		if points[r.Name] > 0 {
			found = append(found, r)
		}
	}
	slices.SortStableFunc(found, func(a, b Recipe) int { return points[b.Name] - points[a.Name] })
	return found, nil
}

// common are the words of a question that say nothing of what it is about.
var common = strings.Fields("a an and any are at be by can code could do does each every find for from function functions get gets has have how if in is it its of on one or place places that the there this through to two use uses using was what when where which who whose will with")

// stems are the words of text without the endings that tell one from many or a doing from a deed, each once.
func stems(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if slices.Contains(common, w) {
			continue
		}
		for _, end := range []string{"ing", "ers", "er", "es", "ed", "s", "e"} {
			if s, ok := strings.CutSuffix(w, end); ok && len(s) >= 3 {
				w = s
				break
			}
		}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}
