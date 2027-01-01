package registry

import (
	"io/fs"

	"github.com/corbulo-ai/scrinia/internal/derive/across"
	"github.com/corbulo-ai/scrinia/internal/lang/c"
	"github.com/corbulo-ai/scrinia/internal/lang/cfamily"
	"github.com/corbulo-ai/scrinia/internal/lang/cpp"
	"github.com/corbulo-ai/scrinia/internal/lang/dockerfile"
	"github.com/corbulo-ai/scrinia/internal/lang/dotenv"
	"github.com/corbulo-ai/scrinia/internal/lang/golang"
	"github.com/corbulo-ai/scrinia/internal/lang/java"
	"github.com/corbulo-ai/scrinia/internal/lang/jsonfile"
	"github.com/corbulo-ai/scrinia/internal/lang/makefile"
	"github.com/corbulo-ai/scrinia/internal/lang/prismafile"
	"github.com/corbulo-ai/scrinia/internal/lang/procfile"
	"github.com/corbulo-ai/scrinia/internal/lang/python"
	"github.com/corbulo-ai/scrinia/internal/lang/ruby"
	"github.com/corbulo-ai/scrinia/internal/lang/rust"
	"github.com/corbulo-ai/scrinia/internal/lang/shellscript"
	"github.com/corbulo-ai/scrinia/internal/lang/solidity"
	"github.com/corbulo-ai/scrinia/internal/lang/sqlfile"
	"github.com/corbulo-ai/scrinia/internal/lang/tomlfile"
	"github.com/corbulo-ai/scrinia/internal/lang/typescript"
	"github.com/corbulo-ai/scrinia/internal/lang/unitfile"
	"github.com/corbulo-ai/scrinia/internal/lang/yaml"
)

// CodeSources are the packages of the code the registered languages and derive across run, by path, this package's
// own included (each stage's codePackages): what a version of code that runs the registry lists of it
// (detect.codePackages; conformance TestCodePackagesCoverTheImports holds it to the imports).
func CodeSources() map[string]fs.FS {
	out := map[string]fs.FS{"internal/registry": ownSource}
	for _, p := range golang.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range typescript.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range python.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range java.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range ruby.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range rust.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range c.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range cpp.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range cfamily.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range solidity.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range dotenv.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range prismafile.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range sqlfile.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range dockerfile.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range unitfile.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range makefile.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range shellscript.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range procfile.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range yaml.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range tomlfile.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range jsonfile.CodePackages() {
		out[p.Path] = p.Source
	}
	for _, p := range across.CodePackages() {
		out[p.Path] = p.Source
	}
	return out
}
