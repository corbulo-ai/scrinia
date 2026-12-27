package lang

import (
	"crypto/sha256"
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// DataKind is what a node of a data file's key tree holds.
type DataKind uint8

// Data node kinds.
const (
	DataInvalid DataKind = iota
	DataMap              // members, each with its key
	DataList             // elements
	DataScalar           // a value as text
	DataNull             // an explicit empty value
	DataBare             // a map member's key written with no value and no separator (an environment file's line of a name alone)
)

// Quote is how a scalar was written.
type Quote uint8

// Quotes.
const (
	QuoteNone   Quote = iota
	QuoteSingle       // single-quoted: literal text, no reference is expanded
	QuoteDouble       // double-quoted
)

// DataNode is one node of a data document's key tree: what a format reads its syntax into. What a
// key means to a tool is not here: the catalogue's document-kind rules say it, applied by the pipeline.
type DataNode struct {
	Kind    DataKind
	Key     string      // a map member's key; "" for a list element and a document root
	Members []*DataNode // a map's members in file order, a list's elements
	Text    string      // a scalar's text, decoded
	Quote   Quote
	Plain   bool       // a YAML scalar with neither quotes, a block's mark nor a tag: a tool may read a number or a truth value
	Site    model.Site // the member or element as written (key through value)
	// Commented marks an assignment written inside a comment: documentation, never a value.
	Commented bool
}

// Member returns the member of a map node named key.
func (n *DataNode) Member(key string) (*DataNode, bool) {
	if n == nil || n.Kind != DataMap {
		return nil, false
	}
	for _, m := range n.Members {
		if m.Key == key {
			return m, true
		}
	}
	return nil, false
}

// DataDoc is one document of a data file.
type DataDoc struct {
	Root *DataNode
	Site model.Site
}

// DataFile is a data file as its format read it: its documents, in file order.
type DataFile struct {
	Docs []DataDoc
	// Skipped are the places the tool the file is for reads nothing from and goes on after: what is meant there is in no
	// document.
	Skipped []model.Site
}

// ClassifyData is the classification of every data file: configuration; or a copy of a dependency's when it is
// below a dependency tree a package manager writes (node_modules, bower_components, vendor: its keys are stored with
// that class and readers filter by class); or test data below a testdata tree.
func ClassifyData(p string) Classification {
	c := Classification{Class: model.CodeClassConfig, Role: RoleData}
	for _, seg := range strings.Split(path.Dir(p), "/") {
		switch seg {
		case "node_modules", "bower_components", "vendor":
			c.Class = model.CodeClassVendored
			return c
		case "testdata":
			c.Class = model.CodeClassTest
		}
	}
	return c
}

// FormatBase is the part of Format every format shares: its identity, version and classification.
type FormatBase struct {
	FormatID   model.LanguageID
	FormatName string
	Ver        [32]byte
}

// NewFormatBase is a format's base: its version is the format package's code version (code, codeversion: its
// closure holds this package), so a change of any code the format runs re-reads its files and a comment edit does
// not (TR4).
func NewFormatBase(id model.LanguageID, name string, code [32]byte) FormatBase {
	h := sha256.New()
	h.Write([]byte(name + "\n"))
	h.Write(code[:])
	b := FormatBase{FormatID: id, FormatName: name}
	copy(b.Ver[:], h.Sum(nil))
	return b
}

// ID is the format's identity.
func (f *FormatBase) ID() model.LanguageID { return f.FormatID }

// Name is the format's name.
func (f *FormatBase) Name() string { return f.FormatName }

// Version is the format's version.
func (f *FormatBase) Version() [32]byte { return f.Ver }

// Classify classifies a data file (ClassifyData).
func (f *FormatBase) Classify(p string, _ []byte, _ Tree) (Classification, error) {
	return ClassifyData(p), nil
}
