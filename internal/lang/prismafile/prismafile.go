// Package prismafile is the format of Prisma's schema files (*.prisma): the tables that the models of a database's client are kept in. Each model
// is told as the statement that makes its table, in the generic schema steps (sqlfile.Steps), at the model's own lines. A table that a migration
// of the checkout makes is that one's: these say that it is made where there is none.
package prismafile

import (
	"path"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/prismaschema"
	"github.com/corbulo-ai/scrinia/internal/lang/sqlfile"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/sqlread"
)

// ID is the format's identity.
const ID model.LanguageID = 74

// Format is the schema file format.
type Format struct{ lang.FormatBase }

// New returns the format.
func New() (*Format, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return nil, err
	}
	return &Format{lang.NewFormatBase(ID, "prisma schema", code)}, nil
}

// Claims reports a schema file.
func (*Format) Claims(p string) bool { return path.Ext(p) == prismaschema.Ext }

// Read reads no key tree: the file's facts are its schema steps (Schema).
func (*Format) Read(lang.File, []byte) (*lang.DataFile, error) { return &lang.DataFile{}, nil }

// Schema adds the steps that make the tables of the file's models. A relation names a model that may stand in another file of the schema: then
// its table is the one of the model's own name, as the file alone says it.
func (*Format) Schema(_ lang.File, content []byte, b *model.FileBuilder) error {
	s := prismaschema.Read(string(content))
	n := uint32(0)
	for _, m := range s.Models {
		for _, text := range s.Statements(m) {
			for _, step := range sqlfile.Steps(sqlread.ReadOne(text)) {
				step.Statement, step.Site = n, model.Site{Start: uint32(m.Start), End: uint32(m.End)}
				b.AddSchemaStep(step)
			}
			n++
		}
	}
	return nil
}
