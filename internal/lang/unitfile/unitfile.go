// Package unitfile is the format of the files a service manager starts programs by: a service (NAME.service), what changes
// one (NAME.service.d/*.conf) and the timer that starts one (NAME.timer). Each is sections of settings, a name and a value.
package unitfile

import (
	"cmp"
	"path"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// ID is the format's identity.
const ID model.LanguageID = 69

// Format is the unit file format.
type Format struct{ lang.FormatBase }

// New returns the format.
func New() (*Format, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return nil, err
	}
	return &Format{lang.NewFormatBase(ID, "unitfile", code)}, nil
}

// Claims reports a file that states a service, a change of one or a timer.
func (*Format) Claims(p string) bool { return unitOf(p) != "" }

// Read reads the file's sections: one document (Parse). Of a service that is not started for want of a command it skips the
// header of its section, where the command is missing.
func (f *Format) Read(file lang.File, content []byte) (*lang.DataFile, error) {
	root, skipped, err := Parse(file.Path, content)
	if err != nil {
		return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "%s: %v", file.Path, err)
	}
	if at, ok := withoutCommand(root); ok && path.Ext(file.Path) == ".service" {
		skipped = append(skipped, at)
		slices.SortFunc(skipped, func(a, b model.Site) int { return cmp.Compare(a.Start, b.Start) })
	}
	return &lang.DataFile{Docs: []lang.DataDoc{{Root: root, Site: root.Site}}, Skipped: skipped}, nil
}
