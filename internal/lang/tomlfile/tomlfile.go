// Package tomlfile is the format of the TOML files a tool keeps its lists of deployed programs in: each file is one key tree,
// with the line of every value. It claims those files alone, by the name the tool gives them: any other TOML
// file is its language's or nobody's. What a member means is the catalogue's.
package tomlfile

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// ID is the format's identity.
const ID model.LanguageID = 73

// Format is the TOML format.
type Format struct{ lang.FormatBase }

// New returns the format.
func New() (*Format, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return nil, err
	}
	return &Format{lang.NewFormatBase(ID, "toml", code)}, nil
}

// Claims reports the manifest of an Anchor workspace.
func (*Format) Claims(p string) bool { return lang.ClusterList(p) }

// Read reads the file's document.
func (*Format) Read(file lang.File, content []byte) (*lang.DataFile, error) {
	root, err := Parse(content)
	if err != nil {
		return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "%s: %v", file.Path, err)
	}
	return &lang.DataFile{Docs: []lang.DataDoc{{Root: root, Site: root.Site}}}, nil
}

// Parse reads a TOML document. The place of a value is its line.
func Parse(content []byte) (*lang.DataNode, error) {
	doc := map[string]any{}
	if _, err := toml.Decode(string(content), &doc); err != nil {
		if at := (toml.ParseError{}); errors.As(err, &at) { // its text would show the line, which may hold a key
			return nil, fmt.Errorf("line %d is no TOML", at.Position.Line)
		}
		return nil, errors.New("the file is no TOML")
	}
	end, err := lang.Offset32(len(content))
	if err != nil {
		return nil, err
	}
	r := &reader{lines: lang.ReadTOMLLines(content), whole: model.Site{End: end}}
	at := uint32(0)
	for _, l := range strings.SplitAfter(string(content), "\n") {
		r.sites = append(r.sites, model.Site{Start: at, End: at + uint32(len(strings.TrimRight(l, "\r\n")))})
		at += uint32(len(l))
	}
	return r.node("", "", doc, r.whole), nil
}

// reader makes the key tree of a decoded document.
type reader struct {
	lines *lang.TOMLLines
	sites []model.Site // of each line
	whole model.Site
}

// node is value v of key key, at the path at from the root; above is the place of what holds it, for a value whose line is not known.
func (r *reader) node(key, at string, v any, above model.Site) *lang.DataNode {
	n := &lang.DataNode{Key: key, Site: above}
	if l := r.lines.Keys[at]; l > 0 && int(l) <= len(r.sites) {
		n.Site = r.sites[l-1]
	}
	switch x := v.(type) {
	case map[string]any:
		n.Kind = lang.DataMap
		for k, m := range x {
			n.Members = append(n.Members, r.node(k, strings.TrimPrefix(at+"."+k, "."), m, n.Site))
		}
		slices.SortFunc(n.Members, func(a, b *lang.DataNode) int {
			return cmp.Or(cmp.Compare(a.Site.Start, b.Site.Start), strings.Compare(a.Key, b.Key))
		})
	case []map[string]any:
		n.Kind = lang.DataList
		for _, m := range x {
			n.Members = append(n.Members, r.node("", "", m, n.Site))
		}
	case []any:
		n.Kind = lang.DataList
		for _, m := range x {
			n.Members = append(n.Members, r.node("", "", m, n.Site))
		}
	default:
		n.Kind, n.Text = lang.DataScalar, fmt.Sprint(x)
	}
	return n
}
