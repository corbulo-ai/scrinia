package golang

import (
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// generatedNames are file-name forms generators use; without the generated header they are only a hint (S1-7).
var generatedNames = []string{".pb.go", ".pb.gw.go", "_gen.go", ".gen.go", "_generated.go"}

// Classify classifies a claimed file by the Go toolchain's rules (S1-7): ignored directories and files, the module
// vendor tree, _test.go, the generated-code header, and build constraints requiring the tools or ignore tag.
// A mock is test code under any name (header.Mock): product code never makes one, and what it answers says nothing of what
// the interface it stands in for gives. Path conventions of older classifiers become hints.
func (l *Language) Classify(p string, content []byte, tree lang.Tree) (lang.Classification, error) {
	c := lang.Classification{Class: model.CodeClassSource, Role: lang.RoleSource}
	base := path.Base(p)
	if ignoredByGo(p) {
		c.Ignored = lang.IgnoredByToolRule
	}
	vendored, foreignVendor := vendorTree(p, tree)
	if foreignVendor {
		c.Hints |= model.HintForeignVendor
	}
	switch {
	case manifests[base] || strings.HasSuffix(p, "vendor/modules.txt"):
		c.Class, c.Role = model.CodeClassConfig, lang.RoleManifest
		return c, nil
	case foreignExts[path.Ext(base)]:
		c.Role = lang.RoleForeign
		if vendored {
			c.Class = model.CodeClassVendored
		}
		return c, nil
	}
	h := readHeader(p, content, l.env())
	tooling := false
	for _, t := range toolingTags {
		// Undecided (a constraint that does not parse, a fuse trip) is not tooling: such a file is in no
		// configuration, recorded Uncovered with the reason by cover, so nothing of it is indexed under a guess.
		req, _ := requiresTag(h.Facts.Expr, t)
		tooling = tooling || req
	}
	switch {
	case vendored:
		c.Class = model.CodeClassVendored
	case strings.HasSuffix(base, "_test.go"), h.Mock:
		c.Class = model.CodeClassTest
	case h.Generated:
		c.Class = model.CodeClassGenerated
	case tooling:
		c.Class = model.CodeClassTooling
	}
	if !h.Generated && generatedName(base) {
		c.Hints |= model.HintGeneratedName
	}
	return c, nil
}

func generatedName(base string) bool {
	lower := strings.ToLower(base)
	for _, s := range generatedNames {
		if strings.HasSuffix(lower, s) {
			return true
		}
	}
	return strings.HasPrefix(lower, "zz_generated")
}

// ignoredByGo reports whether the go command ignores a path: a directory or file name starting with "_" or ".",
// or a directory named testdata.
func ignoredByGo(p string) bool {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") {
			return true
		}
		if i < len(parts)-1 && part == "testdata" {
			return true
		}
	}
	return false
}

// vendorTree reports whether p lies in a module's vendor tree (a vendor directory beside a go.mod, with
// vendor/modules.txt: the go command's vendor mode), or else under some other directory named vendor (a hint).
func vendorTree(p string, tree lang.Tree) (vendored, foreign bool) {
	parts := strings.Split(p, "/")
	for i := 0; i < len(parts)-1; i++ {
		if parts[i] != "vendor" {
			continue
		}
		root := strings.Join(parts[:i], "/")
		mod, list := path.Join(root, "go.mod"), path.Join(root, "vendor", "modules.txt")
		if tree.Exists(mod) && tree.Exists(list) {
			return true, false
		}
		foreign = true
	}
	return false, foreign
}
