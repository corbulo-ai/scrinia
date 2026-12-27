package ported

import c "github.com/corbulo-ai/scrinia/internal/catalog"

// deterministic are the ported callees whose result is a function of their operands' values (catalog.Summary's
// Deterministic mark), each read from the library's source: the string case and trim functions, the
// strconv formatting functions and the pure math functions the ported records hold. Each reads only its operands
// (strings are immutable values) and constant tables, and its result depends on nothing else: no clock, no random
// source, no package variable a program can write. The platform constants (haveArch*) are fixed for a build.
var deterministic = map[c.Callee]string{
	c.Fn("strings", "ToLower"): "strings@go1.25.7 src/strings/strings.go:727-764: ToLower returns s, a Builder string of s's " +
		"bytes with upper case changed, or Map(unicode.ToLower, s); unicode.ToLower reads only its rune and the constant case tables",
	c.Fn("strings", "ToUpper"): "strings@go1.25.7 src/strings/strings.go:687-724: ToUpper returns s, a Builder string of s's " +
		"bytes with lower case changed, or Map(unicode.ToUpper, s); unicode.ToUpper reads only its rune and the constant case tables",
	c.Fn("strings", "Trim"): "strings@go1.25.7 src/strings/strings.go:982-993: Trim returns a substring of s chosen from s " +
		"and cutset alone (trimLeftByte, trimRightASCII, trimLeftUnicode over the two strings)",
	c.Fn("strings", "TrimLeft"): "strings@go1.25.7 src/strings/strings.go:999-1010: TrimLeft returns a substring of s chosen " +
		"from s and cutset alone",
	c.Fn("strings", "TrimRight"): "strings@go1.25.7 src/strings/strings.go:1047-1058: TrimRight returns a substring of s " +
		"chosen from s and cutset alone",
	c.Fn("strings", "TrimSpace"): "strings@go1.25.7 src/strings/strings.go:1093-1125: TrimSpace returns a substring of s " +
		"chosen by the constant asciiSpace table and unicode.IsSpace of its runes",
	c.Fn("strings", "TrimPrefix"): "strings@go1.25.7 src/strings/strings.go:1129-1131: TrimPrefix returns " +
		"stringslite.TrimPrefix(s, prefix), a substring of s chosen by comparing it with prefix",
	c.Fn("strings", "TrimSuffix"): "strings@go1.25.7 src/strings/strings.go:1135-1137: TrimSuffix returns " +
		"stringslite.TrimSuffix(s, suffix), a substring of s chosen by comparing it with suffix",
	c.Fn("strconv", "Itoa"): "strconv@go1.25.7 src/strconv/itoa.go:34-36: Itoa returns FormatInt(int64(i), 10)",
	c.Fn("strconv", "FormatInt"): "strconv@go1.25.7 src/strconv/itoa.go:25-31: FormatInt returns small(i), a substring of a " +
		"constant, or the string formatBits builds in a local array from i and base alone",
	c.Fn("strconv", "FormatUint"): "strconv@go1.25.7 src/strconv/itoa.go:14-20: FormatUint returns small(i), a substring of " +
		"a constant, or the string formatBits builds in a local array from i and base alone",
	c.Fn("strconv", "FormatBool"): "strconv@go1.25.7 src/strconv/atob.go:21-26: FormatBool returns the constant \"true\" or \"false\" by b",
	c.Fn("strconv", "FormatFloat"): "strconv@go1.25.7 src/strconv/ftoa.go:49-51: FormatFloat returns the string " +
		"genericFtoa builds in a fresh buffer from f, fmt, prec and bitSize and the constant float tables",
	c.Fn("strconv", "QuoteToASCII"): "strconv@go1.25.7 src/strconv/quote.go:138-140: QuoteToASCII returns quoteWith(s, '\"', " +
		"true, false), built from s's runes and the constant printable tables",
	c.Fn("math", "Abs"):  "math@go1.25.7 src/math/abs.go:13-15: Abs returns x with the sign bit cleared",
	c.Fn("math", "Ceil"): "math@go1.25.7 src/math/floor.go:43-48: Ceil returns archCeil(x) or ceil(x), by a platform constant",
	c.Fn("math", "Round"): "math@go1.25.7 src/math/floor.go:83-112: Round computes its result from the bits of x " +
		"alone",
	c.Fn("math", "Log2"): "math@go1.25.7 src/math/log10.go:22-27: Log2 returns archLog2(x) or log2(x), by a platform constant",
}

// markDeterministic sets the Deterministic mark of a ported summary the table lists.
func markDeterministic(out *c.Entry) {
	if cite, ok := deterministic[out.Callee]; ok {
		out.Summary.Deterministic = cite
	}
}
