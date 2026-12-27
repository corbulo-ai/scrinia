// Package dockerfile is the format of container build files (Dockerfile, Containerfile): the environment variables and
// build arguments each stage of the build states. It reads the instructions as BuildKit does; what ENV
// and ARG are to a process is the catalogue's document-kind rule (catalog/docker).
package dockerfile

import (
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// ID is the format's identity.
const ID model.LanguageID = 67

// Format is the dockerfile format.
type Format struct{ lang.FormatBase }

// New returns the format.
func New() (*Format, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return nil, err
	}
	return &Format{lang.NewFormatBase(ID, "dockerfile", code)}, nil
}

// buildFiles are the base names of a build file; <name>.<anything> and <name>-<anything> are too.
var buildFiles = []string{"Dockerfile", "Containerfile"}

// otherSuffixes are the endings of a file named after a build file that is none: the list of files its build ignores
// (Dockerfile.dockerignore), and a template of one, which is a build file only once it is rendered.
var otherSuffixes = []string{".dockerignore", ".containerignore", ".j2", ".jinja", ".jinja2", ".tmpl", ".tpl", ".template", ".erb", ".mustache", ".in", ".md"}

// Claims reports a container build file: Dockerfile, Dockerfile.<name>, Dockerfile-<name>, <name>.Dockerfile, and Containerfile likewise;
// the build tools also read a file named dockerfile.
func (*Format) Claims(p string) bool {
	base := path.Base(p)
	if slices.ContainsFunc(otherSuffixes, func(s string) bool { return strings.HasSuffix(base, s) }) {
		return false
	}
	for _, n := range buildFiles {
		if base == n || strings.HasPrefix(base, n+".") || strings.HasPrefix(base, n+"-") || strings.EqualFold(path.Ext(base), "."+n) {
			return true
		}
	}
	return base == "dockerfile"
}

// Classify classifies a claimed file by its content as well as its name: a file named after a build file whose first
// line starts no instruction (docker's contrib/syntax/nano/Dockerfile.nanorc, an editor's syntax file) is none of the
// format's (IgnoredNotLanguage). A file named Dockerfile or Containerfile is one whatever it holds, and Read reports
// its errors.
func (f *Format) Classify(p string, content []byte, t lang.Tree) (lang.Classification, error) {
	c, err := f.FormatBase.Classify(p, content, t)
	if err != nil {
		return c, err
	}
	if !slices.Contains(buildFiles, path.Base(p)) && !startsInstruction(content) {
		c.Ignored = lang.IgnoredNotLanguage
	}
	return c, nil
}

// Read reads the file's instructions: one document (Parse).
func (f *Format) Read(file lang.File, content []byte) (*lang.DataFile, error) {
	root, err := Parse(content)
	if err != nil {
		return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "%s: %v", file.Path, err)
	}
	return &lang.DataFile{Docs: []lang.DataDoc{{Root: root, Site: root.Site}}}, nil
}
