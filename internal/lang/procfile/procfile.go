// Package procfile is the format of Procfiles (Procfile, Procfile.<name>): the process types of an application, one line
// each, a name and the command that runs it. It is no YAML: a command may hold what YAML gives a meaning.
package procfile

import (
	"path"
	"regexp"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// ID is the format's identity.
const ID model.LanguageID = 70

// Format is the Procfile format.
type Format struct{ lang.FormatBase }

// New returns the format.
func New() (*Format, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return nil, err
	}
	return &Format{lang.NewFormatBase(ID, "procfile", code)}, nil
}

// Claims reports a file of the name, or one of it for another environment (Procfile.dev).
func (*Format) Claims(p string) bool {
	base := path.Base(p)
	return base == "Procfile" || strings.HasPrefix(base, "Procfile.")
}

// Read reads the file's process types: one document (Parse).
func (*Format) Read(_ lang.File, content []byte) (*lang.DataFile, error) {
	return &lang.DataFile{Docs: []lang.DataDoc{{Root: Parse(content), Site: model.Site{End: uint32(len(content))}}}}, nil
}

// line is a process type and its command, as the tools that run the file match it.
var line = regexp.MustCompile(`^([A-Za-z0-9_-]+):\s*(\S.*)$`)

// Parse reads a Procfile into a map of its process types, in file order, each a map of its command. A line of another form
// is none of the file's, a comment among them: the tools that run it pass over it.
func Parse(content []byte) *lang.DataNode {
	root := &lang.DataNode{Kind: lang.DataMap, Site: model.Site{End: uint32(len(content))}}
	at := 0
	for _, l := range strings.SplitAfter(string(content), "\n") {
		if m := line.FindStringSubmatchIndex(strings.TrimRight(l, " \t\r\n")); m != nil {
			site := model.Site{Start: uint32(at), End: uint32(at + m[1])}
			root.Members = append(root.Members, &lang.DataNode{Kind: lang.DataMap, Key: l[m[2]:m[3]], Site: site,
				Members: []*lang.DataNode{{Kind: lang.DataScalar, Key: "command", Text: l[m[4]:m[5]], Site: site}}})
		}
		at += len(l)
	}
	return root
}
