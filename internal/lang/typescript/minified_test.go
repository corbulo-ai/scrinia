package typescript

import (
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"

	"github.com/stretchr/testify/require"
)

// TestMinifiedBundledLine: a build that concatenates a minified library with hand-written files (Vulnogram's
// vg-editor.js: tagify.min.js, then the editor's sources) is a bundle although the file as a whole has line
// structure; a hand-written file whose one long line is a string literal (a JSFuck test case) is not.
func TestMinifiedBundledLine(t *testing.T) {
	var lib strings.Builder
	lib.WriteString(`!function(t,e){"object"==typeof exports?module.exports=e():(t=t||self).Tagify=e()}(this,(function(){"use strict";`)
	for i := 0; lib.Len() < 6000; i++ {
		lib.WriteString(`function f` + strings.Repeat("x", i%5) + `(t,e){var i=Object.keys(t);if(e){i=i.filter((function(e){return t[e]}))}return i};`)
	}
	lib.WriteString("}));")
	var hand strings.Builder
	for hand.Len() < 40000 {
		hand.WriteString("function orderKeys(obj) {\n  var keys = Object.keys(obj).sort();\n  for (var i = 0; i < keys.length; i++) {\n    obj[keys[i]] = 1;\n  }\n  return obj;\n}\n\n")
	}
	bundle := "/**\n * Tagify (v 4.9.8) - tags input component\n */\n\n" + lib.String() + "\n\n" + hand.String()
	require.False(t, compacted([]byte(bundle)), "the whole-file test reads the bundle as hand-written")
	require.True(t, minified("public/js/vg-editor.js", []byte(bundle)))

	jsfuck := "export const tests = [\n  {\n    code: '" + strings.Repeat("[][(![]+[])[+[]]+([![]]+[][[]])[+!+[]+[+[]]]", 200) + "',\n  },\n];\n" + hand.String()
	require.False(t, minified("test/security.data.ts", []byte(jsfuck)))
	require.False(t, minified("src/editor.js", []byte(hand.String())))
}

// TestMinifiedEsbuildBundle: esbuild's unminified output has line structure and hand-written-looking modules, each
// under its source path comment, so only its runtime tells it: the CommonJS wrapper it defines (aws-cdk's
// integration-test snapshot assets, asset.<hash>.bundle/index.js, each inlining its node_modules). It is library
// code, read where the repository's code uses it; a hand-written module calling a function of its own named
// __commonJS is not.
func TestMinifiedEsbuildBundle(t *testing.T) {
	bundle := `"use strict";
var __create = Object.create;
var __defProp = Object.defineProperty;
var __getOwnPropNames = Object.getOwnPropertyNames;
var __commonJS = (cb, mod) => function __require() {
  return mod || (0, cb[__getOwnPropNames(cb)[0]])((mod = { exports: {} }).exports, mod), mod.exports;
};

// ../../../node_modules/@aws-sdk/client-sso/dist-cjs/endpoint/endpointResolver.js
var require_endpointResolver = __commonJS({
  "../../../node_modules/@aws-sdk/client-sso/dist-cjs/endpoint/endpointResolver.js"(exports2) {
    "use strict";
    exports2.defaultEndpointResolver = (endpointParams, context = {}) => {
      return { url: endpointParams.Endpoint };
    };
  }
});

// index.ts
var resolver = require_endpointResolver();
exports.handler = async (event) => resolver.defaultEndpointResolver(event);
`
	c, err := (&Language{}).Classify("packages/a/test/integ.x.js.snapshot/asset.0f.bundle/index.js", []byte(bundle), nil)
	require.NoError(t, err)
	require.Equal(t, lang.Classification{Class: model.CodeClassVendored, Role: lang.RoleSource, Ignored: lang.IgnoredMinified}, c)

	hand := "import { __commonJS } from './interop';\n\nexport const load = (cb, mod) => __commonJS(cb, mod);\n"
	c, err = (&Language{}).Classify("src/interop-use.js", []byte(hand), nil)
	require.NoError(t, err)
	require.Equal(t, model.CodeClassSource, c.Class)
	require.Zero(t, c.Ignored)
}
