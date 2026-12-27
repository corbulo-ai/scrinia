package indexer

import (
	"fmt"
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/registry"
	"github.com/corbulo-ai/scrinia/scope"
)

// dependencyProbe is the name of the file DependencyDirectory asks the languages to classify inside a directory: a
// language's dependency rule is a rule of the file's directories (Solidity's lib/ of a Foundry project, TypeScript's
// node_modules/), never of its name.
const dependencyProbe = "dependency-probe"

// DependencyDirectory reports whether dir, a directory of a checkout whose tracked files are files, is where a
// language keeps the repository's dependencies: a file in it is a copy of code written elsewhere. It asks the one
// classifier of such paths: the scope's settled vocabulary (scope.DependencyName: a directory named vendor/,
// third_party/, node_modules/, or a C and C++ vendoring directory such as contrib/, anywhere on the path; the clone
// reads no component's language, so a language's names count in every repository) and every registered language's
// own classification of a file there over the
// checkout's tree (Solidity classes lib/ of a Foundry project vendored, TypeScript node_modules/). A git submodule
// under such a directory is a dependency the languages resolve their own way (stubs, held libraries, a typed
// missing dependency); any other submodule holds the repository's own code.
func DependencyDirectory(files []string, dir string) (bool, error) {
	dir = strings.Trim(path.Clean(dir), "/")
	if dir == "" || dir == "." {
		return false, fmt.Errorf("a dependency directory of the checkout: %q names no directory", dir)
	}
	for _, seg := range strings.Split(dir, "/") {
		if scope.DependencyName(seg) {
			return true, nil
		}
	}
	langs, err := registry.Languages()
	if err != nil {
		return false, err
	}
	tree := fileTree{}
	for _, f := range files {
		tree[f] = true
	}
	probe := dir + "/" + dependencyProbe
	for _, l := range langs {
		c, err := l.Classify(probe, nil, tree)
		if err != nil {
			return false, fmt.Errorf("classifying %s as %s: %w", dir, l.Name(), err)
		}
		if c.Class == model.CodeClassVendored {
			return true, nil
		}
	}
	return false, nil
}

// fileTree is a checkout's tracked files as a lang.Tree.
type fileTree map[string]bool

func (t fileTree) Exists(p string) bool { return t[p] }
