package verification

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestParseRuleFile(t *testing.T) {
	const document = "{ ops { total } }\n"
	for name, c := range map[string]struct {
		text string
		want RuleFile // of number 0: refused
	}{
		"a proof":             {"# rule 7: A thing: it ends.\n# kind: proof\n# names: none\n" + document, RuleFile{Number: 7, Text: "A thing: it ends.", Kind: ByProof}},
		"the graph, and why":  {"# rule 12: T.\n# kind: graph   (it is no proof)\n" + document, RuleFile{Number: 12, Text: "T.", Kind: ByGraph}},
		"names of an example": {"# rule 7: T.\n# kind: proof\n# names: Cache.Set is of an example\n" + document, RuleFile{Number: 7, Text: "T.", Kind: ByProof, Names: "Cache.Set is of an example"}},
		"nonesuch":            {"# rule 7: T.\n# kind: proof\n# names: nonesuch is of an example\n" + document, RuleFile{Number: 7, Text: "T.", Kind: ByProof, Names: "nonesuch is of an example"}},
		"none, and why":       {"# rule 7: T.\n# kind: proof\n# names: none; the callees are of the Go library\n" + document, RuleFile{Number: 7, Text: "T.", Kind: ByProof}},
		"call roles":          {"# rule 7: T.\n# kind: proof\n# names: none\n{ ops(callRole: [Sink]) { total } }\n", RuleFile{Number: 7, Text: "T.", Kind: ByProof, CallRoles: true}},
		"no number":           {"# rule x: T.\n# kind: proof\n" + document, RuleFile{}},
		"no text":             {"# rule 7:\n# kind: proof\n" + document, RuleFile{}},
		"no kind":             {"# rule 7: T.\n# names: none\n" + document, RuleFile{}},
		"an unknown kind":     {"# rule 7: T.\n# kind: proofs\n" + document, RuleFile{}},
		"an empty kind":       {"# rule 7: T.\n# kind:\n" + document, RuleFile{}},
		"no first lines":      {document, RuleFile{}},
		"nothing":             {"", RuleFile{}},
	} {
		got, err := parseRuleFile(c.text)
		if c.want.Number > 0 {
			c.want.Document = c.text
		}
		if got != c.want || (err != nil) != (c.want.Number == 0) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

// A file whose name is another number than its first line would be run for the wrong rule.
func TestReadRuleFiles_theNameIsTheNumber(t *testing.T) {
	if got, err := readRuleFiles(fstest.MapFS{"rules/8.graphql": {Data: []byte("# rule 7: T.\n# kind: proof\n{ x }")}}); err == nil {
		t.Errorf("not refused: %+v", got)
	}
}

// Every file of the folder is a rule with its number, text and kind, in the order of the numbers.
func TestRuleFiles_areWhole(t *testing.T) {
	all, err := RuleFiles()
	if err != nil {
		t.Fatal(err)
	}
	files, err := fs.ReadDir(ruleFiles, "rules")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 || len(all) != len(files) {
		t.Errorf("%d rules of %d files", len(all), len(files))
	}
	before := 0
	for _, r := range all {
		if r.Number <= before || r.Text == "" || (r.Kind != ByProof && r.Kind != ByGraph) {
			t.Errorf("after rule %d: %d %q %q", before, r.Number, r.Text, r.Kind)
		}
		before = r.Number
	}
}
