package verification

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// RuleFile is a rule of the map as a GraphQL document: a file of the folder rules, whose first lines say what it is.
type RuleFile struct {
	Number int      `json:"rule"`
	Text   string   `json:"text"`
	Kind   RuleKind `json:"kind"`
	// Document is the whole file: its first lines are comments of GraphQL.
	Document string `json:"-"`
	// Names says which names of the document are of an example, and what they stand for there: a repository has to put its own in. "" where
	// the rule runs as it is.
	Names string `json:"names,omitempty"`
	// CallRoles is whether the document asks what the calls of libraries are to security, of which a graph needs a table.
	CallRoles bool `json:"callRoles,omitempty"`
}

// Needs are what a run of the rule needs first; none: it runs as it is.
func (r RuleFile) Needs() []string {
	var out []string
	if r.Names != "" {
		out = append(out, "names")
	}
	if r.CallRoles {
		out = append(out, "call roles")
	}
	return out
}

// RuleKind says what answers a rule.
type RuleKind string

// What answers a rule.
const (
	ByProof RuleKind = "proof"    // models of the rows, which are run
	ByGraph RuleKind = "graph"    // the answer of the graph alone
	BuiltIn RuleKind = "built in" // models too, which are made wherever it applies (package bindings), so that it has no file
)

// ruleFolder has a file for each rule, called by its number.
const ruleFolder = "rules"

//go:embed rules/*.graphql
var ruleFiles embed.FS

// RuleFiles are all rules, by their numbers.
var RuleFiles = sync.OnceValues(func() ([]RuleFile, error) { return readRuleFiles(ruleFiles) })

func readRuleFiles(files fs.FS) ([]RuleFile, error) {
	entries, err := fs.ReadDir(files, ruleFolder)
	if err != nil {
		return nil, fmt.Errorf("verification: finding the rules: %w", err)
	}
	var out []RuleFile
	for _, e := range entries {
		name := path.Join(ruleFolder, e.Name())
		text, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, fmt.Errorf("verification: reading the rules: %w", err)
		}
		r, err := parseRuleFile(string(text))
		if err != nil {
			return nil, fmt.Errorf("verification: %s: %w", name, err)
		}
		if is := strconv.Itoa(r.Number) + ".graphql"; e.Name() != is {
			return nil, fmt.Errorf("verification: %s says that it is rule %d, which is %s", name, r.Number, is)
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b RuleFile) int { return a.Number - b.Number })
	return out, nil
}

// MapRule is a rule of the map, whether it has a file or not.
type MapRule struct {
	RuleFile
	// Category is the group of the map that asks it, and Targets are the kinds there that do: both are empty for one that is asked of
	// the whole program.
	Category string   `json:"category,omitempty"`
	Targets  []string `json:"targets,omitempty"`
}

// MapRules are all rules of the map, by their numbers: the number of a rule is that of its line in the sentences of the kinds. One
// without a file is built in.
func MapRules() ([]MapRule, error) {
	files, err := RuleFiles()
	if err != nil {
		return nil, err
	}
	kinds, err := kindsIn(kindFiles)
	if err != nil {
		return nil, err
	}
	return mapRules(kinds, files)
}

func mapRules(kinds *kindSet, files []RuleFile) ([]MapRule, error) {
	out := make([]MapRule, len(kinds.sentences))
	for i, text := range kinds.sentences {
		out[i].RuleFile = RuleFile{Number: i + 1, Text: text, Kind: BuiltIn}
		for _, g := range kinds.groups {
			for _, k := range g.kinds {
				if slices.Contains(k.Sentences, text) {
					out[i].Category, out[i].Targets = g.name, append(out[i].Targets, k.Name)
				}
			}
		}
	}
	for _, r := range files {
		if r.Number > len(out) || out[r.Number-1].Text != r.Text {
			return nil, fmt.Errorf("verification: the file of rule %d says %q, which is not the sentence of that number", r.Number, r.Text)
		}
		out[r.Number-1].RuleFile = r
	}
	for _, r := range out {
		if r.Kind == BuiltIn && len(r.Targets) == 0 {
			return nil, fmt.Errorf("verification: rule %d has no file and no kind asks it, so nothing runs it", r.Number)
		}
	}
	return out, nil
}

// parseRuleFile reads the first two lines, "# rule <number>: <text>" and "# kind: <kind>"; after the kind may stand why it is that. Of the
// others it reads "# names:", which begins with "none" where the rule needs none of the repository's.
func parseRuleFile(text string) (RuleFile, error) {
	r := RuleFile{Document: text}
	first, rest, _ := strings.Cut(text, "\n")
	second, _, _ := strings.Cut(rest, "\n")
	of, isRule := strings.CutPrefix(first, "# rule ")
	number, says, hasText := strings.Cut(of, ":")
	r.Text = strings.TrimSpace(says)
	var err error
	if r.Number, err = strconv.Atoi(number); !isRule || !hasText || err != nil || r.Number < 1 || r.Text == "" {
		return RuleFile{}, fmt.Errorf("the first line is %q, want \"# rule <number>: <text>\"", first)
	}
	kind, isKind := strings.CutPrefix(second, "# kind:")
	if words := strings.Fields(kind); isKind && len(words) > 0 {
		r.Kind = RuleKind(words[0])
	}
	if r.Kind != ByProof && r.Kind != ByGraph {
		return RuleFile{}, fmt.Errorf("the second line is %q, want \"# kind: %s\" or \"# kind: %s\"", second, ByProof, ByGraph)
	}
	header, isNames := "", false
	for line := range strings.Lines(text) {
		note, isNote := strings.CutPrefix(line, "#")
		if !isNote {
			r.CallRoles = r.CallRoles || strings.Contains(line, "callRole:") || strings.Contains(line, "callRoles")
		} else if says, is := strings.CutPrefix(note, " names:"); is {
			header, isNames = strings.TrimSpace(says), true
		}
	}
	if isNames && header != "none" && !strings.HasPrefix(header, "none ") && !strings.HasPrefix(header, "none;") {
		r.Names = header
	}
	return r, nil
}
