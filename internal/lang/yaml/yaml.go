// Package yaml is the format of YAML files (.yml, .yaml): each document of a file is one key tree, as a YAML 1.2
// reader composes it, with aliases and merge keys resolved. It reads the syntax; what a
// document is to a tool (a compose file, a Kubernetes manifest, a CI workflow) is the catalogue's document-kind rules.
package yaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// ID is the format's identity.
const ID model.LanguageID = 66

// Format is the YAML format.
type Format struct{ lang.FormatBase }

// New returns the format.
func New() (*Format, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return nil, err
	}
	return &Format{lang.NewFormatBase(ID, "yaml", code)}, nil
}

// Claims reports a YAML file by its extension.
func (*Format) Claims(p string) bool {
	e := path.Ext(p)
	return e == ".yml" || e == ".yaml"
}

// Classify classifies a claimed file: a template of a Helm chart (below the templates directory of a directory
// holding Chart.yaml, with a template action in it) is no YAML until Helm renders it, so it is none of the format's
// (IgnoredNotLanguage: the file table says the file is not read).
func (f *Format) Classify(p string, content []byte, t lang.Tree) (lang.Classification, error) {
	c, err := f.FormatBase.Classify(p, content, t)
	if err != nil {
		return c, err
	}
	if chartTemplate(p, t) && bytes.Contains(content, []byte("{{")) {
		c.Ignored, c.KnownForm = lang.IgnoredNotLanguage, true
	}
	return c, nil
}

// chartTemplate reports a path below the templates directory of a Helm chart.
func chartTemplate(p string, t lang.Tree) bool {
	segs := strings.Split(p, "/")
	for i, s := range segs[:len(segs)-1] {
		if s == "templates" && t.Exists(path.Join(path.Join(segs[:i]...), "Chart.yaml")) {
			return true
		}
	}
	return false
}

// Read reads the file's documents. An empty document states nothing and is left out.
func (f *Format) Read(file lang.File, content []byte) (*lang.DataFile, error) {
	docs, err := Parse(content)
	if err != nil {
		return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "%s: %v", file.Path, err)
	}
	return &lang.DataFile{Docs: docs}, nil
}

// Parse reads the documents of a YAML file. Every scalar is its text as YAML decodes it, with no quote style: quotes
// are YAML's own, and no tool reading the document sees them. An alias is the anchored node's content, at the place
// that content is written; a merge key (<<) gives the mapping the merged members it does not state itself. A key
// stated twice in one mapping, a key that is no scalar, an alias inside its own anchor and aliases that expand to
// more nodes than the file has bytes are errors, with the line.
func Parse(content []byte) ([]lang.DataDoc, error) {
	r := &reader{src: content, lines: []int{0}, left: len(content), open: map[*yaml.Node]bool{}}
	for i, c := range content {
		if c == '\n' {
			r.lines = append(r.lines, i+1)
		}
	}
	dec := yaml.NewDecoder(bytes.NewReader(content))
	var out []lang.DataDoc
	for {
		var n yaml.Node
		err := dec.Decode(&n)
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, parseError(err)
		}
		if n.Kind != yaml.DocumentNode || len(n.Content) == 0 {
			continue
		}
		root, err := r.node(n.Content[0])
		if err != nil {
			return nil, err
		}
		if root.Kind == lang.DataNull {
			continue
		}
		out = append(out, lang.DataDoc{Root: root, Site: root.Site})
	}
}

// parseError is the parser's error without the file's text: a failure's message is stored, and a value that is no valid
// YAML may be a secret (a password starting with * reads as an alias). The parser quotes text in this error alone.
func parseError(err error) error {
	msg := strings.TrimPrefix(err.Error(), "yaml: ")
	if strings.HasPrefix(msg, "unknown anchor ") {
		msg = "an alias names an anchor the document does not define"
	}
	return errors.New(msg)
}

// reader turns the nodes of one file into key trees.
type reader struct {
	src   []byte
	lines []int               // the byte each line starts at
	left  int                 // the nodes that may still be made: one per byte of the file, which a file without aliases never reaches, so the tree stays linear in the file
	open  map[*yaml.Node]bool // the anchored nodes being expanded
}

func (r *reader) node(n *yaml.Node) (*lang.DataNode, error) {
	r.left--
	if r.left < 0 {
		return nil, fmt.Errorf("line %d: the file's aliases expand to more nodes than it has bytes", n.Line)
	}
	switch n.Kind {
	case yaml.AliasNode:
		if r.open[n.Alias] {
			return nil, fmt.Errorf("line %d: an alias is inside its own anchor", n.Line)
		}
		return r.node(n.Alias)
	case yaml.MappingNode:
		r.open[n] = true
		defer delete(r.open, n)
		return r.mapping(n)
	case yaml.SequenceNode:
		r.open[n] = true
		defer delete(r.open, n)
		out := &lang.DataNode{Kind: lang.DataList, Site: r.at(n)}
		for _, c := range n.Content {
			m, err := r.node(c)
			if err != nil {
				return nil, err
			}
			out.Members = append(out.Members, m)
			out.Site.End = max(out.Site.End, r.end(c))
		}
		return out, nil
	case yaml.ScalarNode:
		out := &lang.DataNode{Kind: lang.DataScalar, Text: n.Value, Plain: n.Style == 0, Site: r.at(n)}
		if n.Tag == "!!null" {
			out.Kind, out.Text = lang.DataNull, ""
		}
		return out, nil
	case yaml.DocumentNode:
	}
	return nil, fmt.Errorf("line %d: a node of unknown kind %d", n.Line, n.Kind)
}

// mapping reads a mapping: its own members in file order, then those its merge keys give that it does not state.
func (r *reader) mapping(n *yaml.Node) (*lang.DataNode, error) {
	out := &lang.DataNode{Kind: lang.DataMap, Site: r.at(n)}
	stated := map[string]bool{}
	var merges []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		out.Site.End = max(out.Site.End, r.end(v))
		if k.Kind == yaml.AliasNode {
			k = k.Alias
		}
		if k.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("line %d: a mapping key that is no scalar", k.Line)
		}
		if k.Tag == "!!merge" {
			merges = append(merges, v)
			continue
		}
		if stated[k.Value] {
			return nil, fmt.Errorf("line %d: the key %s is stated twice in one mapping", k.Line, k.Value)
		}
		stated[k.Value] = true
		m, err := r.node(v)
		if err != nil {
			return nil, err
		}
		m.Key = k.Value
		m.Site = model.Site{Start: r.at(k).Start, End: max(r.at(k).End, r.end(v))}
		out.Members = append(out.Members, m)
	}
	for _, v := range merges {
		if err := r.merge(out, stated, v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// merge adds to out the members of the mapping, or of each mapping of the list, v names; the first statement of a key wins.
func (r *reader) merge(out *lang.DataNode, stated map[string]bool, v *yaml.Node) error {
	from, err := r.node(v)
	if err != nil {
		return err
	}
	maps := []*lang.DataNode{from}
	if from.Kind == lang.DataList {
		maps = from.Members
	}
	for _, m := range maps {
		if m.Kind != lang.DataMap {
			return fmt.Errorf("line %d: a merge key whose value is no mapping", v.Line)
		}
		for _, x := range m.Members {
			if !stated[x.Key] {
				stated[x.Key] = true
				out.Members = append(out.Members, x)
			}
		}
	}
	return nil
}

// at is where a node is written: a scalar's text on its first line, any other node's first byte.
func (r *reader) at(n *yaml.Node) model.Site {
	start := r.offset(n)
	end := start
	if n.Kind == yaml.ScalarNode {
		end = r.scalarEnd(n, start)
	}
	return model.Site{Start: uint32(start), End: uint32(end)}
}

// end is the byte past a node as written: an alias's own name, a scalar's text, a collection's last member.
func (r *reader) end(n *yaml.Node) uint32 {
	switch n.Kind {
	case yaml.AliasNode:
		return uint32(min(r.offset(n)+1+len(n.Value), len(r.src)))
	case yaml.MappingNode, yaml.SequenceNode:
		if len(n.Content) > 0 {
			return r.end(n.Content[len(n.Content)-1])
		}
	case yaml.ScalarNode, yaml.DocumentNode:
	}
	return r.at(n).End
}

// offset is the byte of a node's line and column (the column counts characters).
func (r *reader) offset(n *yaml.Node) int {
	if n.Line < 1 || n.Line > len(r.lines) {
		return len(r.src)
	}
	at := r.lines[n.Line-1]
	for c := 1; c < n.Column && at < len(r.src) && r.src[at] != '\n'; c++ {
		_, w := utf8.DecodeRune(r.src[at:])
		at += w
	}
	return at
}

// scalarEnd is the byte past a scalar starting at start: past its text or its closing quote where it is written on
// one line, the end of its first line otherwise.
func (r *reader) scalarEnd(n *yaml.Node, start int) int {
	line := r.src[start:]
	if i := bytes.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	line = bytes.TrimRight(line, " \t\r")
	switch {
	case n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 && len(line) > 0:
		for i := 1; i < len(line); i++ {
			switch {
			case line[0] == '"' && line[i] == '\\', line[0] == '\'' && line[i] == '\'' && i+1 < len(line) && line[i+1] == '\'':
				i++
			case line[i] == line[0]:
				return start + i + 1
			}
		}
	case bytes.HasPrefix(line, []byte(n.Value)):
		return start + len(n.Value)
	}
	return start + len(line)
}
