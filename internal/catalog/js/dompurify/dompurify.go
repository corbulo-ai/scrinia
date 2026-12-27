// Package dompurify is the catalogue of DOMPurify (npm:dompurify), from dompurify 3.3.1 (dist/purify.cjs.js,
// dist/purify.cjs.d.ts): sanitize returns its argument with the markup the configuration does not allow removed.
//
// Keys: the default export is a DOMPurify (purify.cjs.d.ts:215-217, `export =`), so DOMPurify.sanitize names
// (npm:dompurify, DOMPurify, sanitize).
package dompurify

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"dompurify"}

const pkg = "npm:dompurify"

// Package is the DOMPurify catalogue package.
var Package = &c.Package{ID: 57, Name: "dompurify", Entries: entries()}

func entries() []c.Entry {
	return []c.Entry{
		// purify.cjs.js:1215-1345 sanitize(dirty, cfg): a value that is neither a string nor a Node is converted
		// with its toString (a TypeError when it has none, or it returns no string); where no DOM is supported it
		// returns dirty unchanged (1240-1242), as it does a string holding no "<" (1278-1281) and a node sanitized
		// IN_PLACE (1307-1309); otherwise it parses dirty, removes what the configuration forbids and returns the
		// serialized markup, a node or a fragment of it (1310-1344). It parses cfg into the instance's settings
		// unless setConfig was called (1244-1246), resets DOMPurify.removed (1248) and runs the hooks addHook
		// registered (913 _executeHooks, called 930-1212): code the call site does not name, so the contract is
		// Open.
		c.Rule(c.M(pkg, "DOMPurify", "sanitize"), s.Sig(2).Convert(s.R0, s.A0).Open().Throws().Entry()),
	}
}
