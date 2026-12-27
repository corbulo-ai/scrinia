// Package makefile is the format of make's files (Makefile, GNUmakefile, *.mk): the variables a file sets and, per
// target, what it needs and the lines its recipe runs, all as written. It expands nothing: what a
// variable is depends on who runs the target.
package makefile

import (
	"path"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// ID is the format's identity.
const ID model.LanguageID = 68

// Format is the makefile format.
type Format struct{ lang.FormatBase }

// New returns the format.
func New() (*Format, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return nil, err
	}
	return &Format{lang.NewFormatBase(ID, "makefile", code)}, nil
}

// Claims reports a file make looks for by name, or one written to be included in another (*.mk).
func (*Format) Claims(p string) bool {
	switch base := path.Base(p); base {
	case "GNUmakefile", "makefile", "Makefile":
		return true
	default:
		return path.Ext(base) == ".mk"
	}
}

// Read reads the file's variables and rules: one document (Parse).
func (f *Format) Read(file lang.File, content []byte) (*lang.DataFile, error) {
	root, err := Parse(content)
	if err != nil {
		return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "%s: %v", file.Path, err)
	}
	return &lang.DataFile{Docs: []lang.DataDoc{{Root: root, Site: root.Site}}}, nil
}
