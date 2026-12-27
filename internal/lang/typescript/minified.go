package typescript

import (
	"bytes"
	"strings"
)

// Minified or bundled code is a minifier's or a bundler's output: not the repository's hand-written source, and
// read as library code where the repository's code uses it (vendored and
// minified third-party code is library code). The rules were measured on a 300-repository corpus (428 files pass
// the content test; of the 31 outside every location and name rule none is hand-written): a minified name form, a
// bundler's runtime mark, or the content test.

// minifiedSuffixes are the minifiers' name forms.
var minifiedSuffixes = []string{".min.js", ".min.mjs", ".min.cjs", "-min.js"}

// bundlerMarks are the runtime a bundler writes into its output: webpack's module table and bootstrap, and esbuild's
// CommonJS wrapper as its unminified output defines it (each bundled CommonJS module is wrapped in __require; a
// minified bundle is the content test's). aws-cdk's integration-test snapshots hold 420 such bundles of 509 large
// snapshot files, each inlining its node_modules (@aws-sdk/client-sso, ...): 1,532 MB of the repository's 1,579 MB
// of JavaScript and TypeScript, which ran as the repository's own source.
var bundlerMarks = [][]byte{[]byte("webpackBootstrap"), []byte("__webpack_modules__"),
	[]byte("var __commonJS = (cb, mod) => function __require() {")}

// The content test's measured lines: hand-written code holds 20–45 % whitespace and has line structure;
// compacted code holds at most 8 % and at least 100 bytes per line; a code punctuation share of 5 % tells it from
// compacted data (an SVG path module, a string table). A run of 200 or more base64/hex characters is a data payload,
// left out of the measure. Below 1,024 bytes of code the three ratios are not stable: no file that small is decided
// by its content.
const (
	payloadRun       = 200
	minCodeBytes     = 1024
	maxWhitespacePct = 8
	minPunctPct      = 5
	minBytesPerLine  = 100
)

// payloadBytes are the bytes of a data payload's run: base64 and hex digits, and the separators escaped data holds.
var payloadBytes = func() (t [256]bool) {
	for _, c := range []byte("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/\\_-") {
		t[c] = true
	}
	return t
}()

// letterBytes are the ASCII letters names are made of.
var letterBytes = func() (t [256]bool) {
	for _, c := range []byte("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz") {
		t[c] = true
	}
	return t
}()

// minified reports minified or bundled code at path p with content b.
func minified(p string, b []byte) bool {
	for _, s := range minifiedSuffixes {
		if strings.HasSuffix(p, s) {
			return true
		}
	}
	for _, m := range bundlerMarks {
		if bytes.Contains(b, m) {
			return true
		}
	}
	return compacted(b) || bundledLine(b)
}

// minBundledLine is the bytes one compacted line must hold to make its file a bundle: a build that concatenates a
// minified library with other files (Vulnogram's vg-editor.js, tagify.min.js then the editor's sources: one
// 52,846-byte line in a 227 KB file the whole-file test reads as hand-written). Measured on 240 corpus
// repositories: every file holding such a line is a minifier's or bundler's output or a vendored library (Ace,
// swagger-ui, Vite's assets, an obfuscator's test sample); the longest compacted line of a hand-written file is
// 2,253 bytes, and a JSFuck test case's 13,571-byte line is one string literal of no names (0.03 % letters), where
// minified code is made of names (73 % letters on vg-editor.js's line).
const (
	minBundledLine = 4096
	minLetterPct   = 30
)

// bundledLine reports a file holding a minified line: one line of at least minBundledLine bytes that the content
// test's ratios read compacted and that is made of names.
func bundledLine(b []byte) bool {
	for len(b) > 0 {
		line := b
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			line, b = b[:i], b[i+1:]
		} else {
			b = nil
		}
		if len(line) < minBundledLine {
			continue
		}
		ws, punct, letters := 0, 0, 0
		for _, c := range line {
			switch {
			case c == ' ' || c == '\t' || c == '\r':
				ws++
			case c == '(' || c == ')' || c == '{' || c == '}' || c == ';' || c == '=':
				punct++
			case letterBytes[c]:
				letters++
			}
		}
		n := len(line)
		if ws*100 <= n*maxWhitespacePct && punct*100 >= n*minPunctPct && letters*100 >= n*minLetterPct {
			return true
		}
	}
	return false
}

// compacted is the content test: little whitespace, code punctuation, no line structure.
func compacted(b []byte) bool {
	code, ws, punct, lines := 0, 0, 0, 0
	run, lineBlank := 0, true
	flushRun := func() {
		if run >= payloadRun {
			code -= run
		}
		run = 0
	}
	for _, c := range b {
		code++
		if payloadBytes[c] {
			run++
		} else {
			flushRun()
		}
		switch c {
		case ' ', '\t', '\r':
			ws++
		case '\n':
			ws++
			if !lineBlank {
				lines++
			}
			lineBlank = true
			continue
		case '(', ')', '{', '}', ';', '=':
			punct++
		}
		if c != ' ' && c != '\t' && c != '\r' {
			lineBlank = false
		}
	}
	flushRun()
	if !lineBlank {
		lines++
	}
	if code < minCodeBytes || lines == 0 {
		return false
	}
	return ws*100 <= code*maxWhitespacePct && punct*100 >= code*minPunctPct && code >= lines*minBytesPerLine
}
