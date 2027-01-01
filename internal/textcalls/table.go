package textcalls

func compares(how Match, text, with int, c Case) Call {
	return Call{Compares: &Comparison{How: how, Text: text, With: with, Case: c, Flags: None, Any: how == Member}}
}

// ofAny is an equality of values of every type.
func ofAny(text, with int) Call {
	return Call{Compares: &Comparison{How: Equal, Text: text, With: with, Flags: None, Any: true}}
}

func changes(k Kind, text, part int) Call {
	return Call{Changes: &Change{Kind: k, Text: text, Part: part}}
}

// flagged is a comparison by a pattern whose call takes flags at argument at.
func flagged(text, with, at int) Call {
	return Call{Compares: &Comparison{How: Pattern, Text: text, With: with, Case: OfPattern, Flags: at}}
}

const self = Receiver

// makers are the calls that make a pattern.
var makers = map[string]Maker{
	"globalThis.RegExp": {0, 1}, "globalThis.RegExp.constructor": {0, 1},
	"regexp.MustCompile": {0, None}, "regexp.Compile": {0, None}, "regexp.MustCompilePOSIX": {0, None}, "regexp.CompilePOSIX": {0, None},
	"java:java.util.regex.Pattern.compile": {0, 1},
	"py:re.compile":                        {0, 1},
	"ruby.#<Class:Regexp>.new":             {1, 2},
}

// calls are the library calls by the name of what is called.
var calls = merged(javascript, golang, java, python, ruby)

func merged(of ...map[string]Call) map[string]Call {
	out := map[string]Call{}
	for _, m := range of {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func named(before string, of map[string]Call) map[string]Call {
	out := make(map[string]Call, len(of))
	for k, v := range of {
		out[before+k] = v
	}
	return out
}

var javascript = merged(
	named("globalThis.String.", map[string]Call{
		"startsWith": compares(Prefix, self, 0, Exact), "endsWith": compares(Suffix, self, 0, Exact), "includes": compares(Contains, self, 0, Exact),
		"indexOf": compares(Contains, self, 0, Exact), "lastIndexOf": compares(Contains, self, 0, Exact),
		"match": compares(Pattern, self, 0, OfPattern), "matchAll": compares(Pattern, self, 0, OfPattern), "search": compares(Pattern, self, 0, OfPattern),
		"toLowerCase": changes(LowerCase, self, None), "toLocaleLowerCase": changes(LowerCase, self, None),
		"toUpperCase": changes(UpperCase, self, None), "toLocaleUpperCase": changes(UpperCase, self, None),
		"trim": changes(Trimmed, self, None), "trimStart": changes(Trimmed, self, None), "trimEnd": changes(Trimmed, self, None),
		"normalize": changes(Normalized, self, None), "slice": changes(Cut, self, 0), "substring": changes(Cut, self, 0), "substr": changes(Cut, self, 0),
		"split": changes(Cut, self, 0), "concat": changes(SuffixAdded, self, 0), "replace": changes(Replaced, self, 0), "replaceAll": changes(Replaced, self, 0),
	}),
	named("globalThis.", map[string]Call{
		"RegExp.test": compares(Pattern, 0, self, OfPattern), "RegExp.exec": compares(Pattern, 0, self, OfPattern),
		"Set.has": compares(Member, 0, self, Exact), "Map.has": compares(Member, 0, self, Exact), "Map.get": compares(Member, 0, self, Exact),
		"Array.includes": compares(Member, 0, self, Exact), "Array.indexOf": compares(Member, 0, self, Exact), "ReadonlyArray.includes": compares(Member, 0, self, Exact),
		"ReadonlySet.has": compares(Member, 0, self, Exact), "ReadonlyMap.has": compares(Member, 0, self, Exact), "ReadonlyMap.get": compares(Member, 0, self, Exact),
		"ObjectConstructor.hasOwn": compares(Member, 1, 0, Exact), "Object.hasOwnProperty": compares(Member, 0, self, Exact), "Record.hasOwnProperty": compares(Member, 0, self, Exact),
		"decodeURIComponent": changes(Decoded, 0, None), "decodeURI": changes(Decoded, 0, None), "unescape": changes(Decoded, 0, None),
		"encodeURIComponent": changes(Encoded, 0, None), "encodeURI": changes(Encoded, 0, None), "escape": changes(Encoded, 0, None),
	}),
)

var golang = merged(
	named("strings.", goTexts), named("bytes.", goTexts),
	named("regexp.Regexp.", map[string]Call{
		"MatchString": compares(Pattern, 0, self, OfPattern), "Match": compares(Pattern, 0, self, OfPattern), "FindString": compares(Pattern, 0, self, OfPattern),
		"FindStringSubmatch": compares(Pattern, 0, self, OfPattern), "FindStringIndex": compares(Pattern, 0, self, OfPattern), "FindStringSubmatchIndex": compares(Pattern, 0, self, OfPattern),
		"FindAllString": compares(Pattern, 0, self, OfPattern), "FindAllStringSubmatch": compares(Pattern, 0, self, OfPattern),
		"ReplaceAllString": changes(Replaced, 0, self), "ReplaceAllStringFunc": changes(Replaced, 0, self), "ReplaceAllLiteralString": changes(Replaced, 0, self),
	}),
	map[string]Call{
		"regexp.MatchString": compares(Pattern, 1, 0, OfPattern), "path.Match": compares(Pattern, 1, 0, Exact), "path/filepath.Match": compares(Pattern, 1, 0, Exact),
		"path.Clean": changes(Normalized, 0, None), "path/filepath.Clean": changes(Normalized, 0, None),
		"net/url.PathUnescape": changes(Decoded, 0, None), "net/url.QueryUnescape": changes(Decoded, 0, None),
		"net/url.PathEscape": changes(Encoded, 0, None), "net/url.QueryEscape": changes(Encoded, 0, None), "net/url.URL.EscapedPath": changes(Encoded, self, None),
	},
)

var goTexts = map[string]Call{
	"HasPrefix": compares(Prefix, 0, 1, Exact), "HasSuffix": compares(Suffix, 0, 1, Exact), "Contains": compares(Contains, 0, 1, Exact), "Index": compares(Contains, 0, 1, Exact),
	"LastIndex": compares(Contains, 0, 1, Exact), "EqualFold": compares(Equal, 0, 1, Ignored), "Equal": compares(Equal, 0, 1, Exact), "Compare": compares(Equal, 0, 1, Exact),
	"ToLower": changes(LowerCase, 0, None), "ToUpper": changes(UpperCase, 0, None), "TrimPrefix": changes(PrefixRemoved, 0, 1), "CutPrefix": changes(PrefixRemoved, 0, 1),
	"TrimSuffix": changes(SuffixRemoved, 0, 1), "CutSuffix": changes(SuffixRemoved, 0, 1), "Trim": changes(Trimmed, 0, 1), "TrimLeft": changes(Trimmed, 0, 1),
	"TrimRight": changes(Trimmed, 0, 1), "TrimSpace": changes(Trimmed, 0, None), "Replace": changes(Replaced, 0, 1), "ReplaceAll": changes(Replaced, 0, 1),
	"Split": changes(Cut, 0, 1), "SplitN": changes(Cut, 0, 1), "Cut": changes(Cut, 0, 1), "Fields": changes(Cut, 0, None),
}

var java = merged(
	named("java:java.lang.String.", map[string]Call{
		"equals": compares(Equal, self, 0, Exact), "contentEquals": compares(Equal, self, 0, Exact), "compareTo": compares(Equal, self, 0, Exact),
		"equalsIgnoreCase": compares(Equal, self, 0, Ignored), "compareToIgnoreCase": compares(Equal, self, 0, Ignored),
		"startsWith": compares(Prefix, self, 0, Exact), "endsWith": compares(Suffix, self, 0, Exact), "contains": compares(Contains, self, 0, Exact),
		"indexOf": compares(Contains, self, 0, Exact), "lastIndexOf": compares(Contains, self, 0, Exact), "matches": compares(Pattern, self, 0, OfPattern),
		"toLowerCase": changes(LowerCase, self, None), "toUpperCase": changes(UpperCase, self, None), "trim": changes(Trimmed, self, None), "strip": changes(Trimmed, self, None),
		"stripLeading": changes(Trimmed, self, None), "stripTrailing": changes(Trimmed, self, None), "substring": changes(Cut, self, 0), "split": changes(Cut, self, 0),
		"replace": changes(Replaced, self, 0), "replaceAll": changes(Replaced, self, 0), "replaceFirst": changes(Replaced, self, 0), "concat": changes(SuffixAdded, self, 0),
	}),
	named("java:java.util.regex.", map[string]Call{
		"Pattern.matcher": compares(Pattern, 0, self, OfPattern), "Pattern.matches": compares(Pattern, 1, 0, OfPattern),
	}),
	named("java:java.util.", map[string]Call{
		"Objects.equals": ofAny(0, 1), "Set.contains": compares(Member, 0, self, Exact), "HashSet.contains": compares(Member, 0, self, Exact),
		"List.contains": compares(Member, 0, self, Exact), "ArrayList.contains": compares(Member, 0, self, Exact), "Collection.contains": compares(Member, 0, self, Exact),
		"Map.containsKey": compares(Member, 0, self, Exact), "Map.get": compares(Member, 0, self, Exact), "HashMap.containsKey": compares(Member, 0, self, Exact), "HashMap.get": compares(Member, 0, self, Exact),
	}),
	named("java:java.net.", map[string]Call{
		"URLDecoder.decode": changes(Decoded, 0, None), "URLEncoder.encode": changes(Encoded, 0, None), "URI.normalize": changes(Normalized, self, None),
	}),
)

var pythonTexts = map[string]Call{
	"startswith": compares(Prefix, self, 0, Exact), "endswith": compares(Suffix, self, 0, Exact),
	"lower": changes(LowerCase, self, None), "casefold": changes(LowerCase, self, None), "upper": changes(UpperCase, self, None),
	"strip": changes(Trimmed, self, 0), "lstrip": changes(Trimmed, self, 0), "rstrip": changes(Trimmed, self, 0),
	"removeprefix": changes(PrefixRemoved, self, 0), "removesuffix": changes(SuffixRemoved, self, 0),
}

var python = merged(
	named("py:builtins.str.", merged(pythonTexts, map[string]Call{
		"find": compares(Contains, self, 0, Exact), "index": compares(Contains, self, 0, Exact), "rfind": compares(Contains, self, 0, Exact),
		"replace": changes(Replaced, self, 0), "split": changes(Cut, self, 0), "rsplit": changes(Cut, self, 0), "partition": changes(Cut, self, 0), "rpartition": changes(Cut, self, 0),
	})),
	named("py:builtins.", map[string]Call{"dict.get": compares(Member, 0, self, Exact)}),
	named("py:re.", map[string]Call{
		"match": flagged(1, 0, 2), "search": flagged(1, 0, 2), "fullmatch": flagged(1, 0, 2), "sub": changes(Replaced, 2, 0),
	}),
	map[string]Call{
		"py:fnmatch.fnmatch": compares(Pattern, 0, 1, Exact), "py:fnmatch.fnmatchcase": compares(Pattern, 0, 1, Exact), "py:posixpath.normpath": changes(Normalized, 0, None),
		"py:urllib.parse.unquote": changes(Decoded, 0, None), "py:urllib.parse.unquote_plus": changes(Decoded, 0, None), "py:urllib.parse.quote": changes(Encoded, 0, None),
	},
)

var rubyTexts = map[string]Call{
	"start_with?": compares(Prefix, self, 1, Exact), "end_with?": compares(Suffix, self, 1, Exact), "casecmp": compares(Equal, self, 1, Ignored), "casecmp?": compares(Equal, self, 1, Ignored),
	"match?": compares(Pattern, self, 1, OfPattern), "=~": compares(Pattern, self, 1, OfPattern), "!~": compares(Pattern, self, 1, OfPattern),
	"downcase": changes(LowerCase, self, None), "upcase": changes(UpperCase, self, None), "strip": changes(Trimmed, self, None), "lstrip": changes(Trimmed, self, None),
	"rstrip": changes(Trimmed, self, None), "chomp": changes(SuffixRemoved, self, 1), "delete_prefix": changes(PrefixRemoved, self, 1), "delete_suffix": changes(SuffixRemoved, self, 1),
}

var ruby = merged(
	named("ruby.String.", merged(rubyTexts, map[string]Call{
		"eql?": compares(Equal, self, 1, Exact), "===": compares(Equal, self, 1, Exact), "include?": compares(Contains, self, 1, Exact), "index": compares(Contains, self, 1, Exact),
		"match": compares(Pattern, self, 1, OfPattern), "scan": compares(Pattern, self, 1, OfPattern), "sub": changes(Replaced, self, 1), "gsub": changes(Replaced, self, 1), "tr": changes(Replaced, self, 1),
		"squeeze": changes(Normalized, self, None), "split": changes(Cut, self, 1), "partition": changes(Cut, self, 1), "slice": changes(Cut, self, 1), "[]": changes(Cut, self, 1),
	})),
	named("ruby.Regexp.", map[string]Call{
		"match": compares(Pattern, 1, self, OfPattern), "match?": compares(Pattern, 1, self, OfPattern), "=~": compares(Pattern, 1, self, OfPattern), "===": compares(Pattern, 1, self, OfPattern),
	}),
	named("ruby.", map[string]Call{
		"Array.include?": compares(Member, 1, self, Exact), "Set.include?": compares(Member, 1, self, Exact), "Hash.key?": compares(Member, 1, self, Exact),
		"#<Class:File>.fnmatch": compares(Pattern, 2, 1, Exact), "#<Class:File>.fnmatch?": compares(Pattern, 2, 1, Exact),
		"#<Class:File>.expand_path": changes(Normalized, 1, None), "#<Class:CGI>.unescape": changes(Decoded, 1, None), "#<Class:CGI>.escape": changes(Encoded, 1, None),
		"#<Class:URI>.decode_www_form_component": changes(Decoded, 1, None),
	}),
)

// methods are the methods known by their name alone, by language.
var methods = map[string]map[string]Call{
	"Python": merged(pythonTexts, map[string]Call{
		"match": compares(Pattern, 0, self, OfPattern), "search": compares(Pattern, 0, self, OfPattern), "fullmatch": compares(Pattern, 0, self, OfPattern),
	}),
	"Ruby": rubyTexts,
	"JavaScript": {
		"startsWith": compares(Prefix, self, 0, Exact), "endsWith": compares(Suffix, self, 0, Exact),
		"toLowerCase": changes(LowerCase, self, None), "toUpperCase": changes(UpperCase, self, None), "trim": changes(Trimmed, self, None),
		"trimStart": changes(Trimmed, self, None), "trimEnd": changes(Trimmed, self, None),
		"test": compares(Pattern, 0, self, OfPattern), "exec": compares(Pattern, 0, self, OfPattern),
	},
}
