package treesitter

import (
	"sync"
	"testing"

	tsjs "github.com/corbulo-ai/scrinia/internal/third_party/tree-sitter-javascript/bindings/go"
	tsrs "github.com/corbulo-ai/scrinia/internal/third_party/tree-sitter-rust/bindings/go"
	tssol "github.com/corbulo-ai/scrinia/internal/third_party/tree-sitter-solidity/bindings/go"
	tsts "github.com/corbulo-ai/scrinia/internal/third_party/tree-sitter-typescript/bindings/go"
	"github.com/stretchr/testify/require"
	tspy "github.com/tree-sitter/tree-sitter-python/bindings/go"
)

// sample is one grammar under test with a small input and its true answers, read off the grammar's node types:
// the root kind, the first named child's kind, and that child's "name" field text.
type sample struct {
	label, root, decl, name string
	src                     string
	spec                    Spec
}

var samples = []sample{
	{label: "ts", root: "program", decl: "function_declaration", name: "f",
		src:  "function f(a: number): number { return a; }\n",
		spec: Spec{Name: "ts", Version: "v0.23.2-local", Binding: tsts.LanguageTypescript, Sources: []string{tsts.TypeScriptParserFingerprint(), tsts.ScannerFingerprint()}}},
	{label: "tx", root: "program", decl: "function_declaration", name: "F",
		src:  "function F() { return <div a={1} />; }\n",
		spec: Spec{Name: "tx", Version: "v0.23.2-local", Binding: tsts.LanguageTSX, Sources: []string{tsts.TSXParserFingerprint(), tsts.ScannerFingerprint()}}},
	{label: "jv", root: "program", decl: "function_declaration", name: "g",
		src:  "function g(a) { return <b>{a}</b>; }\n",
		spec: Spec{Name: "jv", Version: "v0.25.0-local", Binding: tsjs.Language, Sources: []string{tsjs.ParserFingerprint(), tsjs.ScannerFingerprint()}}},
	{label: "rs", root: "source_file", decl: "function_item", name: "h",
		src:  "fn h(a: i32) -> i32 { a + 1 }\n",
		spec: Spec{Name: "rs", Version: "v0.24.2-local", Binding: tsrs.Language, Sources: []string{tsrs.ParserFingerprint()}}},
	{label: "py", root: "module", decl: "function_definition", name: "k",
		src:  "def k(a):\n    return a\n",
		spec: Spec{Name: "py", Version: "v0.25.0", Binding: tspy.Language, Sources: []string{"module v0.25.0"}}},
	{label: "sol", root: "source_file", decl: "contract_declaration", name: "Vault",
		src:  "contract Vault { mapping(address => uint256) public balances; }\n",
		spec: Spec{Name: "sol", Version: "v1.2.13-local", Binding: tssol.Language, Sources: []string{tssol.ParserFingerprint()}}},
}

var (
	grammarsOnce sync.Once
	grammars     map[string]*Grammar
	grammarsErr  error
)

// grammar returns the grammar of a sample, built once for the package's tests.
func grammar(t *testing.T, label string) *Grammar {
	t.Helper()
	grammarsOnce.Do(func() {
		grammars = map[string]*Grammar{}
		for _, s := range samples {
			g, err := NewGrammar(s.spec)
			if err != nil {
				grammarsErr = err
				return
			}
			grammars[s.label] = g
		}
	})
	require.NoError(t, grammarsErr)
	g, ok := grammars[label]
	require.True(t, ok, "no grammar %s", label)
	return g
}

// stream is a tree's preorder node sequence: kind, byte range and field, for comparing trees.
type streamNode struct {
	kind       Kind
	start, end uint32
	field      Field
	missing    bool
}

func stream(t *testing.T, tr *Tree) []streamNode {
	t.Helper()
	var out []streamNode
	c := tr.Walk(tr.Root())
	defer c.Close()
	for {
		n := c.Node()
		out = append(out, streamNode{kind: n.Kind(), start: n.Start(), end: n.End(), field: c.Field(), missing: n.IsMissing()})
		if c.FirstChild() {
			continue
		}
		for !c.NextSibling() {
			if !c.Parent() {
				return out
			}
		}
	}
}
