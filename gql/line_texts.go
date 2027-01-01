package gql

import (
	"cmp"
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Where the texts come from that the program puts into lines (Query.lineTexts). A text that holds a line end itself makes two lines of one,
// for whoever reads them line by line.
//
// What is put into the lines (inLines, inLogs), what is tested for a line end (tested), what holds none (cuts) and which fields a decoder
// fills (decoded) are each asked once for the whole program. Where a text comes from is asked from field to field (whereFrom, ask), each
// field once and whatever the object: a text that a record, a queue or a store of the program hands on is followed to every value stored
// there.

// lineEnd is a constant text with a line end in it.
func lineEnd() map[string]any {
	return map[string]any{"ops": []string{"Literal"}, "litKind": []string{"String"},
		"name": map[string]any{"of": "literal", "match": "regex", "text": `[\r\n]`}}
}

// Library functions by their names. In a name, what is before the last parts is the package or the type, spelled as the graph
// does; a call whose receiver's type is not known has the method's name alone.
var (
	// noLineEnd give a text without a line end whatever they are given: numbers, encodings, quoting, and readers of one line or word.
	noLineEnd = libraryNames(
		`strconv\.(Itoa|Format\w+|Quote\w*|Append\w+)`, `encoding/(base32|base64|hex)\.(Encoding\.)?EncodeToString`, `encoding/json\.Marshal`,
		`net/url\.(QueryEscape|PathEscape|Values\.Encode)`, `bufio\.(Scanner\.(Text|Bytes)|Reader\.ReadLine)`, `net/textproto\.Reader\.ReadLine`,
		`(strings|bytes)\.Fields(Seq)?`, `net/http\.(Header\.(Get|Values)|Request\.(UserAgent|Referer|Cookie|BasicAuth))`, `time\.Time\.Format`,
		`(\w*\.)*(b64encode|urlsafe_b64encode|b16encode|b32encode|hexlify|quote|quote_plus|urlencode|dumps|repr|splitlines|readline|readlines|isoformat|hexdigest)`,
		`(\w*\.)*(encodeURIComponent|encodeURI|stringify)`,
		`([\w.]*\.)?(URLEncoder\.encode|Base64\.Encoder\.encodeToString|readLine|nextLine|nextInt|nextLong)`,
		`(\w*(::|\.))*(strict_encode64|urlsafe_encode64|to_json|inspect|gets|url_encode|escape_debug|escape_default|url_escape)`, `CGI\.escape`)
	// cutAt give parts of a text without what they are told to cut at, or the text with it replaced: line ends, where they are given one.
	cutAt = libraryNames(`([\w./:@-]*[.:])?(Split\w*|Replace\w*|Cut|ReadString|ReadBytes|split|splitn|rsplit|partition|replace|replaceAll|replace_all|replaceFirst|gsub|tr|delete|sub|translate)`)
	// words is split without an argument, which cuts at every space.
	words = libraryNames(`([\w./:@-]*[.:])?(split|split_whitespace|split_ascii_whitespace)`)
	// formatsText put values into a text at the places it states.
	formatsText = libraryNames(`fmt\.(Sprintf|Fprintf|Appendf)`, `([\w./:@-]*[.:])?(format|formatted|sprintf|snprintf|fprintf|printf)`)
	// formatsDirect are those of them that are given nothing but the text and its values.
	formatsDirect = libraryNames(`([\w./:@-]*[.:])?(format|formatted|sprintf)`)
	// fills put what they read into a buffer they are given.
	fills = libraryNames(`([\w./:@-]*[.:])?(Read|ReadFull|ReadAtLeast|ReadAt|recv|recvfrom|recv_into|readinto|read|fread|fgets|getline)`)
	// looksFor say whether or where a text holds what they are given.
	looksFor = libraryNames(`([\w./:@-]*[.:])?(Contains\w*|Index\w*|LastIndex\w*|Count|contains|includes?\??|indexOf|lastIndexOf|index|find|search|test|match\??|matches|fullmatch|__contains__|chars_contains|any|strpbrk|strchr|memchr|find_first_of)`)
	// unescapes make a text of an escaped or encoded one: it may hold a line end where what they are given holds none.
	unescapes = libraryNames(`net/url\.(QueryUnescape|PathUnescape|ParseQuery)`, `encoding/(base32|base64|hex)\.(Encoding\.)?DecodeString`, `strconv\.Unquote`,
		`([\w./:@-]*[.:])?(unquote|unquote_plus|b64decode|urlsafe_b64decode|unhexlify|decodeURIComponent|decodeURI|atob|decode64|strict_decode64|urlsafe_decode64)`,
		`([\w.]*\.)?(URLDecoder\.decode|Base64\.Decoder\.decode)`)
	// addsText put a text at the end of what they are called on.
	addsText = libraryNames(`([\w./:@-]*[.:])?([wW]rite(String|Bytes|_str|_all|ln|Line)?|append|print|println|puts|sendall|send)`)
)

// putsText put a text into the object that is their first argument, as functions do in C and static methods in Java.
var putsText = libraryNames(`([\w./:@-]*[.:])?\w*(?i:add|cat|append|write|put|send|print|emit|reply|set)\w*`)

// terminal are the calls that write to the terminal: what a program says to whoever started it is with its log.
func terminal() []map[string]any {
	std := map[string]any{"ops": []string{"GlobalRead"}, "has": []any{edgeTo("link", "in", nil, map[string]any{"kinds": []string{"decl"},
		"name": nameOf("decl", `(^|[.:])(stderr|stdout|Stderr|Stdout|System\.(err|out))$`)})}}
	call := []string{"Call", "OpaqueCall"}
	return []map[string]any{
		{"ops": call, "name": libraryNames(`(fmt|c|cstdio)\.(Print(f|ln)?|v?printf|puts|putchar|perror)`, `printf|puts|perror`, `(\w*\.)*builtins\.print`, `print`, `(\w*\.)*console\.\w+`, `(Kernel[.#:]+)?(puts|print|warn)`)},
		{"ops": call, "has": []any{edgeTo("operand", "in", aux("RoleArg", "RoleReceiver"), std)}},
	}
}

// copies put the bytes of their second argument into their first.
var copies = libraryNames(`(c|cstring|std)?\.?(mem(cpy|move)|st[rp]n?(cpy|cat)|strl(cpy|cat))`)

// lineEndNumber is a line end written as a number: one character, or the two of "\r\n" in one.
func lineEndNumber() []map[string]any {
	return []map[string]any{{"ops": []string{"Literal"}, "lit": []any{"10", "13"}, "opWidth": []string{"8", "16", "32"}}, {"ops": []string{"Literal"}, "lit": []any{"3338"}}}
}

var unescaping = regexp.MustCompile(unescapes["text"].(string))

// decodes are the functions that make values of a program's types from bytes; among those that encode or decode.
var decodes = map[string]any{"of": "callee", "match": "regex", "text": `(?i)(unmarshal|decode|load|parse|read|scan|bind|from)\w*(\(.*\))?$`}

func libraryNames(names ...string) map[string]any {
	return map[string]any{"of": "callee", "match": "regex", "text": `^(\w+:)?(` + strings.Join(names, "|") + `)(\(.*\))?$`}
}

// The lanes of inLines.
const (
	laneLine = "line" // the operation the line end is put in by
	laneBack = "back" // what was there before it
	laneOn   = "on"   // what is put after it
	lanePart = "part"
	// for a line written piece by piece to an object (a buffer, a connection)
	laneTo    = "to"    // the object
	lanePut   = "put"   // the calls that write to it
	laneGiven = "given" // the list of values a format is given
)

func aux(roles ...string) map[string]any { return map[string]any{"aux": roles} }
func ops(names ...string) map[string]any { return map[string]any{"ops": names} }
func kinds(ks ...string) map[string]any  { return map[string]any{"kinds": ks} }
func with(ms ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, m := range ms {
		maps.Copy(out, m)
	}
	return out
}

// hop is a rule of a follow.
func hop(via, family, adj string, more ...map[string]any) map[string]any {
	return with(append([]map[string]any{{"via": via, "family": family, "adj": adj}}, more...)...)
}

// edgeTo is the condition that a node has an edge of the family to one that to holds of.
func edgeTo(family, adj string, edge, to map[string]any) map[string]any {
	e := map[string]any{"family": family, "adj": adj}
	if edge != nil {
		e["edge"] = edge
	}
	if to != nil {
		e["to"] = to
	}
	return e
}

var (
	isAdded   = map[string]any{"ops": []string{"Operator"}, "opSub": []string{"Add"}}
	isDefined = map[string]any{"sources": []string{"DefUse"}}
	isMerge   = map[string]any{"merge": "yes"}
	anyValue  = map[string]any{"kinds": []string{"value"}}
)

// maxElements is above the number of texts one append is given.
const maxElements = 64

func elements() []int {
	out := make([]int, maxElements)
	for i := range out {
		out[i] = i + 1
	}
	return out
}

// arguments are the slots of a call's arguments after the first.
func arguments() []int {
	out := elements()
	for i := range out {
		out[i] += firstArgument
	}
	return out
}

// inLines is the follow of line ends to the texts that are put into the same lines.
func inLines() map[string]any {
	said := map[string]any{"in": "terminal"}
	flow, stored := map[string]any{"edge": aux("RoleFlow")}, map[string]any{"edge": aux("RoleStored")}
	first := map[string]any{"edge": map[string]any{"aux": []string{"RoleFlow"}, "slot": []int{0}}}
	from := func(m map[string]any) map[string]any { return map[string]any{"from": m} }
	to := func(m map[string]any) map[string]any { return map[string]any{"to": m} }
	lanes := func(to string, in ...string) map[string]any { return map[string]any{"inLanes": in, "lane": to} }
	start := map[string]any{"inLanes": []string{"value"}}
	line := lanes(laneLine, "value")
	back, on := lanes(laneBack, laneLine, laneBack), lanes(laneOn, laneLine, laneOn)
	part := with(lanes(lanePart, laneLine, laneBack, laneOn), map[string]any{"stop": true})
	text := map[string]any{"notOps": []string{"Literal", "Zero"}, "mayHoldText": []string{"yes"}}
	partText := map[string]any{"notOps": []string{"Literal", "Zero", "Operator"}, "mayHoldText": []string{"yes"}}
	composes := map[string]any{"sources": []string{"Call"}, "has": []any{edgeTo("effect-operand", "out", aux("EffectFormat", "EffectFormatBraces", "EffectTextPart"), nil)}, "not": said}
	adds := map[string]any{"ops": []string{"Call", "OpaqueCall"}, "name": addsText, "not": said, "has": []any{edgeTo("operand", "in", aux("RoleReceiver"), nil)}}
	puts := map[string]any{"ops": []string{"Call", "OpaqueCall"}, "name": putsText, "not": said}
	intoFirst := map[string]any{"edge": map[string]any{"aux": []string{"RoleArg"}, "slot": []int{firstArgument}}}
	others := map[string]any{"edge": map[string]any{"aux": []string{"RoleArg"}, "slot": arguments()}}
	log := map[string]any{"not": said}
	formats := with(map[string]any{"ops": []string{"Call", "OpaqueCall"}, "name": formatsText}, log)
	filled := map[string]any{"ops": []string{"Operator"}, "opSub": []string{"Rem"}} // Python's "%s" % x
	to1 := map[string]any{"inLanes": []string{laneTo}, "lane": laneTo}
	piece := map[string]any{"from": ops("ConstructCollection", "ElemWrite"), "inLanes": []string{laneGiven}, "lane": lanePart, "stop": true, "to": with(text, map[string]any{
		"hasNot": []any{edgeTo("operand", "in", nil, map[string]any{"mayHoldText": []string{"no"}})}})}
	notCopied := map[string]any{"kinds": []string{"value"}, "notOps": []string{"Literal"}}
	const same, before, after, is = "the same text", "the text before", "the text after", "put into the line"
	return map[string]any{"name": "what is put into a line", "ask": "follow", "direction": "forward", "startsAsOne": true, "resultsOnly": true,
		"lanes": []string{"value", laneLine, laneBack, laneOn, laneTo, lanePut, laneGiven, lanePart},
		"rules": []any{
			hop(same, "def-use", "out", from(anyValue), to(anyValue), start),
			hop(same, "operand", "out", stored, to(ops("Define", "Assign")), start),
			hop(same, "operand", "out", flow, to(ops("Convert", "Slice")), start),
			hop("put at the end", "operand", "out", flow, to(ops("Append")), line),
			hop("put at the end", "operand", "out", flow, to(isAdded), line),
			hop("put into a format", "effect-operand", "in", map[string]any{"edge": aux("EffectFormat", "EffectFormatBraces")}, to(composes), line),
			hop("written", "operand", "out", map[string]any{"edge": aux("RoleArg")}, to(adds), line),
			hop("put into a format", "operand", "out", map[string]any{"edge": aux("RoleArg", "RoleReceiver")}, to(formats), line),
			hop("put into a format", "operand", "out", flow, to(filled), line),
			hop("written", "operand", "out", others, to(puts), line),
			hop("written to", "operand", "in", from(puts), intoFirst, to(notCopied), lanes(laneTo, laneLine, laneTo)),
			hop("written to the same", "operand", "out", intoFirst, to(puts), lanes(lanePut, laneTo)),
			hop("written before it", "operand", "in", from(ops("Convert")), flow, to1),
			hop("written to", "operand", "in", from(adds), map[string]any{"edge": aux("RoleReceiver")}, lanes(laneTo, laneLine, laneTo)),
			hop("the same object", "def-use", "in", from(anyValue), to(anyValue), to1),
			hop("the same object", "operand", "in", from(ops("Define", "Assign")), stored, to1),
			hop("the same object", "identity", "in", from(anyValue), to(anyValue), to1),
			hop("the same object", "identity", "out", from(anyValue), to(anyValue), to1),
			hop("the same object", "local-def", "in", from(ops("AddrLocal")), to1),
			hop("the same object", "local-def", "out", from(anyValue), to1),
			hop("the same object", "def-use", "out", from(anyValue), to(anyValue), to1),
			hop("written to the same", "operand", "out", map[string]any{"edge": aux("RoleReceiver")}, to(adds), lanes(lanePut, laneTo)),
			hop("written to the same", "operand", "out", map[string]any{"edge": aux("RoleReceiver")}, to(adds), lanes(lanePut, laneLine, lanePut)),

			hop(before, "operand", "in", from(ops("Append")), first, to(anyValue), back),
			hop(before, "operand", "in", from(isAdded), flow, to(ops("Operator")), back),
			hop(before, "operand", "in", from(ops("Convert", "Slice")), first, to(anyValue), lanes(laneBack, laneBack)),
			hop(before, "def-use", "in", from(anyValue), to(anyValue), lanes(laneBack, laneBack)),
			hop(before, "operand", "in", from(ops("Define", "Assign")), stored, to(anyValue), lanes(laneBack, laneBack)),
			hop(before, "merge", "in", from(isMerge), to(anyValue), lanes(laneBack, laneBack)),

			hop(after, "operand", "out", first, to(ops("Append", "Convert", "Slice")), on),
			hop(after, "operand", "out", flow, to(isAdded), on),
			hop(after, "operand", "out", stored, to(ops("Define", "Assign")), on),
			hop(after, "def-use", "out", from(anyValue), to(anyValue), on),
			hop(after, "merge", "out", from(anyValue), to(anyValue), on),

			hop(is, "operand", "in", from(ops("Append")), map[string]any{"edge": map[string]any{"aux": []string{"RoleFlow"}, "slot": elements()}}, to(text), part),
			hop(is, "operand", "in", from(isAdded), flow, to(partText), part),
			hop(is, "operand", "in", from(puts), others, to(with(text, map[string]any{"notOps": []string{"Literal", "Zero", "ConstructCollection"}})), map[string]any{"inLanes": []string{lanePut, laneLine, laneTo}, "lane": lanePart, "stop": true}),
			hop(is, "operand", "in", from(adds), map[string]any{"edge": aux("RoleArg")}, to(text), map[string]any{"inLanes": []string{lanePut, laneLine}, "lane": lanePart, "stop": true}),
			hop(is, "operand", "in", from(with(formats, map[string]any{"name": formatsDirect})), map[string]any{"edge": aux("RoleArg")}, to(with(text, map[string]any{"notOps": []string{"Literal", "Zero", "ConstructCollection"}})), part),
			hop(is, "operand", "in", from(filled), flow, to(with(text, map[string]any{"notOps": []string{"Literal", "Zero", "ConstructCollection"}})), part),
			hop("the values", "operand", "in", from(formats), map[string]any{"edge": aux("RoleArg")}, to(ops("ConstructCollection")), lanes(laneGiven, laneLine, laneBack, laneOn)),
			hop("the values", "operand", "in", from(filled), flow, to(ops("ConstructCollection")), lanes(laneGiven, laneLine, laneBack, laneOn)),
			hop(is, "operand", "in", map[string]any{"edge": aux("RoleStored", "RoleFlow")}, piece),
			hop("a value of them", "operand", "out", from(ops("ConstructCollection")), map[string]any{"edge": aux("RoleBase")}, to(ops("ElemWrite")), lanes(laneGiven, laneGiven)),
			hop(is, "effect-operand", "out", from(composes), map[string]any{"edge": aux("EffectTextPart")}, to(text), part),
		},
		"ends": []any{map[string]any{"name": query.EndTarget, "inLanes": []string{lanePart}, "when": anyValue}}}
}

// lineRecipe is the recipe of the questions of one lineTexts.
type lineRecipe struct {
	stateRecipe
	e   *Engine
	ctx context.Context
	// nothing is a step with no rows that lacks none: the set of an in predicate that holds nowhere
	nothing int
}

// inLogs is the follow of calls that write to a log to the texts they are given.
func inLogs() map[string]any {
	text := map[string]any{"notOps": []string{"Literal", "Zero", "ConstructCollection"}, "mayHoldText": []string{"yes"},
		"hasNot": []any{edgeTo("operand", "in", aux("RoleFlow"), map[string]any{"ops": []string{"Literal"}}), edgeTo("operand", "in", aux("RoleFlow"), map[string]any{"mayHoldText": []string{"no"}})}}
	part := map[string]any{"lane": lanePart, "stop": true, "to": text}
	list := func(in string) map[string]any { return map[string]any{"inLanes": []string{in}, "lane": laneGiven} }
	arg, base := map[string]any{"edge": aux("RoleArg")}, map[string]any{"edge": aux("RoleBase")}
	return map[string]any{"name": "what a log is given", "ask": "follow", "direction": "backward", "startsAsOne": true, "resultsOnly": true, "lanes": []string{"value", laneGiven, lanePart},
		"rules": []any{
			hop("put into the line", "operand", "in", arg, part, map[string]any{"inLanes": []string{"value"}}),
			hop("the values", "operand", "in", arg, list("value"), map[string]any{"to": ops("ConstructCollection")}),
			hop("a value of them", "operand", "out", base, list(laneGiven), map[string]any{"from": ops("ConstructCollection"), "to": ops("ElemWrite")}),
			hop("put into the line", "operand", "in", map[string]any{"from": ops("ConstructCollection", "ElemWrite"), "edge": aux("RoleStored", "RoleFlow")}, part, map[string]any{"inLanes": []string{laneGiven}}),
		},
		"ends": []any{map[string]any{"name": query.EndTarget, "inLanes": []string{lanePart}, "when": anyValue}}}
}

// matches are the handles of the operations of the program w holds of. One of which that is not known (a call of a function that is not
// known by name) is none of them.
func (p *lineRecipe) matches(w when, in map[string]int) []string {
	if p.err != nil {
		return nil
	}
	w = maps.Clone(w)
	w["repo"] = "yes"
	q := findQuery([]string{"value"}, w)
	q["matchesOnly"] = true
	st, err := queryStep(q, nil, false)
	if err != nil {
		p.err = err
		return nil
	}
	st.In = in
	s, err := p.e.rn.run(p.ctx, append(slices.Clone(p.steps), st))
	if err != nil {
		p.err = err
		return nil
	}
	return handlesOf(wrap(s).results())
}

// known is the step of matches.
func (p *lineRecipe) known(w when, in map[string]int) int { return p.whole(p.matches(w, in)) }

// reached are the values step i came to, as a whole list: what it may have missed is none of them.
func (p *lineRecipe) reached(i int) int {
	if p.err != nil {
		return 0
	}
	s, err := p.e.rn.run(p.ctx, p.upTo(i))
	if err != nil {
		p.err = err
		return 0
	}
	var found []string
	for k := range s.Nodes {
		if n := &s.Nodes[k]; n.Kind == query.NodeValue {
			found = append(found, n.Handle)
		}
	}
	return p.whole(found)
}

// whole is the step of the values of handles found. An in predicate decides nothing of what is not in an answer that may lack something.
func (p *lineRecipe) whole(found []string) int {
	if len(found) == 0 {
		return p.nothing
	}
	st, err := these(found...)
	if err != nil {
		p.err = err
	}
	return p.add(st)
}

// terminalCalls are the calls that write to a log or the terminal.
func (p *lineRecipe) terminalCalls() int {
	found := []int{p.known(when{"ops": []string{"Call"}, "labels": []string{"Log"}}, nil)}
	for _, w := range terminal() {
		found = append(found, p.known(w, nil))
	}
	return p.union(found...)
}

// testing are the operations that look for a line end in a text: a comparison with one, and a call by a name of looksFor given one.
func (p *lineRecipe) testing() int {
	var found []int
	for _, constant := range append(lineEndNumber(), lineEnd()) {
		given := []any{edgeTo("operand", "in", nil, constant)}
		found = append(found, p.known(when{"ops": []string{"Operator"}, "not": map[string]any{"opSub": []string{"Add", "Rem", "Mul"}}, "has": given}, nil),
			p.known(when{"ops": []string{"OpaqueValue"}, "has": given}, nil), // Python's "in"
			p.known(when{"ops": []string{"Call", "OpaqueCall"}, "name": looksFor, "has": given}, nil))
	}
	return p.union(found...)
}

// verdicts are the values by which a function says yes or no: a boolean or an error it returns.
func (p *lineRecipe) verdicts() int {
	returned := edgeTo("return", "out", nil, nil)
	yesOrNo := []map[string]any{{"opBasic": []string{"Bool"}}, ops("OpaqueValue")}
	found := []int{p.known(when{"opType": []string{errorType}, "has": []any{returned}}, nil)}
	for _, is := range yesOrNo {
		found = append(found, p.known(with(is, map[string]any{"has": []any{returned}}), nil),
			p.known(when{"merge": "yes", "has": []any{returned, edgeTo("merge", "in", nil, is)}}, nil),
			p.known(when{"ops": []string{"Merge"}, "has": []any{returned, edgeTo("operand", "in", nil, is)}}, nil))
	}
	return p.union(found...)
}

// tested is the follow of the operations of testing to the values that are tested there: in the function, and in its callers where the
// function answers whether the text is good (step verdicts).
func tested() map[string]any {
	from := func(m map[string]any) map[string]any { return map[string]any{"from": m} }
	text := map[string]any{"to": map[string]any{"kinds": []string{"value"}, "notOps": []string{"Literal", "Zero"}}}
	is := map[string]any{"inLanes": []string{"tested"}}
	given := map[string]any{"kinds": []string{"value"}, "in": map[string]any{"answer": "testing"}}
	return map[string]any{"name": "what is tested for a line end", "ask": "follow", "direction": "backward", "matchSites": true, "startsAsOne": true,
		"lanes": []string{"value", "tested"},
		"rules": []any{
			hop("tested", "operand", "in", from(given), map[string]any{"edge": aux("RoleFlow", "RoleArg", "RoleReceiver"), "inLanes": []string{"value"}, "lane": "tested"}, text),
			hop("a character of it", "operand", "in", from(ops("ElemRead", "IterElem", "Slice")), map[string]any{"edge": aux("RoleBase", "RoleFlow")}, text, is),
			hop("the same text", "operand", "in", from(ops("Convert", "Extract", "TypeAssert", "Merge")), map[string]any{"edge": aux("RoleFlow")}, text, is),
			hop("the same text", "operand", "in", from(ops("Define", "Assign")), map[string]any{"edge": aux("RoleStored")}, text, is),
			hop("def→use", "def-use", "in", from(isDefined), text, is),
			hop("one of what it may be", "merge", "in", from(isMerge), text, is),
			hop("given by a caller", "arg", "in", from(map[string]any{"sources": []string{"Param"}, "in": map[string]any{"answer": "verdicts", "key": "owner"}}),
				map[string]any{"edge": map[string]any{"narrow": "callee-query"}, "label": "pop"}, is),
		},
		"ends": []any{map[string]any{"name": query.EndTarget, "inLanes": []string{"tested"}, "when": anyValue, "alone": true}}}
}

// The lanes of whereFrom.
const (
	laneRaw    = "raw"    // the text is not looked at on the way
	laneCut    = "cut"    // it is a piece of a text, taken where the code looks for a line end
	laneTested = "tested" // it is tested for a line end
	// a read of a field in which an element of what the field holds may be written
	laneUsed   = "used"
	laneCopied = "copied" // the call that copies into it
)

// heldLibraries is the folder a library that is held with the program is shown in.
const heldLibraries = "@lib/"

// kept are the writes of a field or a variable of the program.
var kept = []string{"VFieldWrite", "VGlobalWrite", "VGlobalInit"}

// cuts are the values that hold no line end whatever they are made of.
func (p *lineRecipe) cuts() int {
	given := []any{edgeTo("operand", "in", nil, lineEnd())}
	call := func(w when) when { w["ops"] = []string{"Call", "OpaqueCall"}; return w }
	return p.union(p.known(call(when{"name": noLineEnd}), nil), p.known(call(when{"name": cutAt, "has": given}), nil),
		p.known(call(when{"name": words, "hasNot": []any{edgeTo("operand", "in", aux("RoleArg"), nil)}}), nil))
}

// pieces are the parts taken of a text in a function that looks for a line end: a parser's.
func (p *lineRecipe) pieces(testing int) int {
	in, there := map[string]int{"testing": testing}, map[string]any{"answer": "testing", "key": "owner"}
	return p.union(p.known(when{"ops": []string{"Call", "OpaqueCall"}, "name": cutAt, "in": there}, in), p.known(when{"ops": []string{"Slice", "ElemRead"}, "in": there}, in))
}

// buffers are the lists of bytes that are made to be read into.
func (p *lineRecipe) buffers() int {
	in, to := []string{"value", "buffer"}, map[string]any{"to": anyValue}
	is := map[string]any{"inLanes": in, "lane": "buffer"}
	return p.from(p.known(when{"ops": []string{"Call", "OpaqueCall"}, "name": fills, "hasNot": []any{edgeTo("link", "out", nil, map[string]any{"kinds": []string{"callable"}, "repo": "yes"})}}, nil), map[string]any{"name": "what is read into", "ask": "follow", "direction": "backward",
		"startsAsOne": true, "matchSites": true, "lanes": in, "rules": []any{
			hop("read into", "operand", "in", map[string]any{"edge": aux("RoleArg"), "inLanes": []string{"value"}, "lane": "buffer"}, to),
			hop("a part of it", "operand", "in", map[string]any{"from": ops("Slice", "Convert"), "edge": aux("RoleFlow", "RoleBase")}, to, is),
			hop("a place in it", "operand", "in", map[string]any{"from": isAdded, "edge": map[string]any{"aux": []string{"RoleFlow"}, "slot": []int{0}}}, to, is),
			hop("given by a caller", "arg", "in", map[string]any{"from": map[string]any{"sources": []string{"Param"}}, "edge": map[string]any{"narrow": "callee-query"}, "label": "pop"}, to, is),
			hop("the same", "operand", "in", map[string]any{"from": ops("Define", "Assign"), "edge": aux("RoleStored")}, to, is),
			hop("def→use", "def-use", "in", map[string]any{"from": isDefined}, to, is),
			hop("one of what it may be", "merge", "in", map[string]any{"from": isMerge}, to, is),
			hop("read of", "link", "in", map[string]any{"from": ops("FieldRead"), "edge": kinds("VFieldRead")}, is),
			hop("a write of it", "link", "in", map[string]any{"from": kinds("decl"), "edge": kinds("VFieldWrite")}, is),
			hop("the value stored", "operand", "in", map[string]any{"from": ops("FieldWrite"), "edge": aux("RoleStored")}, to, is),
		}, "ends": []any{map[string]any{"name": query.EndTarget, "inLanes": []string{"buffer"}, "when": ops("ConstructCollection")}}}, nil)
}

// whereFrom is the follow of a text, or of what the program stores in a field or a variable whatever the object, to where it comes from
// and to the next fields on the way, where it ends: each field is asked once, however many texts come through it (ask). It leaves
// a function by the call it came in by, and does not go on from what is of step cuts.
func whereFrom(lane string) map[string]any {
	looked, pieces := map[string]any{"in": "tested"}, map[string]any{"in": "pieces"}
	const turns = "the collection of the loop"
	raw := []string{"value", laneRaw}
	mayHoldText := map[string]any{"mayHoldText": []string{"yes"}}
	var rules []any
	rule := func(via, family string, from map[string]any, more ...map[string]any) {
		if family != "return" && family != "merge" && via != turns { // a result has no type, and a loop's turn is a yes or no
			from = with(from, mayHoldText)
		}
		r := with(append([]map[string]any{hop(via, family, "in"), {"from": from}}, more...)...)
		rules = append(rules, with(r, map[string]any{"inLanes": []string{laneTested}}),
			with(r, map[string]any{"inLanes": append([]string{laneCut}, raw...), "lane": laneTested, "to": with(anyValue, looked)}),
			with(r, map[string]any{"inLanes": []string{laneCut}, "to": with(anyValue, map[string]any{"not": looked})}),
			with(r, map[string]any{"inLanes": raw, "lane": laneCut, "to": with(anyValue, pieces, map[string]any{"not": looked})}),
			with(r, map[string]any{"inLanes": raw, "lane": laneRaw, "to": with(anyValue, map[string]any{"not": map[string]any{"in": "examined"}})}))
	}
	// what leads to no value keeps its lane
	plain := func(via, family string, from map[string]any, more ...map[string]any) {
		r := with(append([]map[string]any{hop(via, family, "in"), {"from": from}}, more...)...)
		if family == "link" && r["stop"] == nil { // a field asked about
			rules = append(rules, with(r, map[string]any{"inLanes": []string{"value"}, "lane": laneRaw}))
			return
		}
		rules = append(rules, with(r, map[string]any{"inLanes": []string{laneCut}}), with(r, map[string]any{"inLanes": []string{laneTested}}), with(r, map[string]any{"inLanes": raw, "lane": laneRaw}))
	}
	edge := func(e map[string]any) map[string]any { return map[string]any{"edge": e} }
	flow, stored, base := edge(aux("RoleFlow")), edge(aux("RoleStored")), edge(aux("RoleBase"))
	source := func(s string) map[string]any { return map[string]any{"sources": []string{s}} }
	rule("the same text", "operand", ops("Convert", "TypeAssert", "Extract", "Slice", "Append", "ConstructCollection", "Merge"), flow)
	rule("put together", "operand", isAdded, flow)
	rule("stored", "operand", ops("Define", "Assign", "ConstructCollection"), stored)
	rule("def→use", "def-use", isDefined)
	rule("one of what it may be", "merge", isMerge)
	rule("captured", "capture", source("Capture"))
	plain("read of", "link", with(anyValue, mayHoldText), edge(kinds("VFieldRead", "VGlobalRead")), map[string]any{"stop": true})
	plain("a write of it", "link", kinds("decl"), edge(kinds(kept...)))
	rule("the value stored", "operand", map[string]any{"has": []any{edgeTo("link", "out", kinds(kept...), nil)}}, stored)
	rule("one of the elements of", "operand", ops("IterKey", "IterElem", "ElemRead"), base)
	rule(turns, "operand", ops("IterNext"), flow)
	rule("a member of", "operand", map[string]any{"ops": []string{"FieldRead"}, "fieldOutside": []string{"yes"}}, base)
	rule("a member of", "operand", map[string]any{"ops": []string{"FieldRead"}, "hasNot": []any{edgeTo("link", "in", kinds("VFieldRead"), nil)}}, base) // of a type without a name
	to := func(in, lane string) map[string]any { return map[string]any{"inLanes": []string{in}, "lane": lane} }
	rules = append(rules, hop("where it is used", "link", "out", edge(kinds("VFieldRead")), to("value", laneUsed), map[string]any{"from": kinds("decl")}))
	for _, in := range []string{"value", laneUsed, laneRaw, laneCut, laneTested} {
		lane := laneRaw
		if in == laneCut || in == laneTested {
			lane = in
		}
		r := hop("an element written", "operand", "out", base, to(in, lane), map[string]any{"to": ops("ElemWrite")})
		if in != laneUsed {
			r["from"] = ops("ConstructCollection")
		}
		rules = append(rules, r)
	}
	rule("the element", "operand", ops("ElemWrite"), stored)
	// memory that a call copies into, where C keeps its texts
	copied := map[string]any{"ops": []string{"Call", "OpaqueCall"}, "name": copies}
	into := edge(map[string]any{"aux": []string{"RoleArg"}, "slot": []int{firstArgument}})
	rules = append(rules, hop("where it is used", "def-use", "out", map[string]any{"from": with(ops("Define", "Assign"), mayHoldText)}, map[string]any{"inLanes": raw, "lane": laneUsed}),
		hop("copied into", "operand", "out", into, map[string]any{"to": copied, "inLanes": []string{laneUsed}, "lane": laneCopied}),
		hop("what is copied", "operand", "in", edge(map[string]any{"aux": []string{"RoleArg"}, "slot": []int{firstArgument + 1}}), map[string]any{"from": copied, "to": anyValue, "inLanes": []string{laneCopied}, "lane": laneRaw}))
	plain("result ← callee", "ret", source("Call"), edge(map[string]any{"narrow": "callee-query"}), map[string]any{"label": "push"})
	rule("returned value", "return", kinds("slot"))
	rule("parameter ← argument", "arg", source("Param"), edge(map[string]any{"narrow": "callee-query"}), map[string]any{"label": "pop"})
	rule("library result", "lib-flow", source("Call"))
	rule("given to a call that is not known", "operand", map[string]any{"ops": []string{"Call", "OpaqueCall"}, "hasNot": []any{edgeTo("lib-flow", "in", nil, nil), edgeTo("ret", "in", nil, nil)}},
		edge(aux("RoleReceiver", "RoleArg")))
	in := []string{lane}
	if lane == laneRaw {
		in = raw
	}
	end := func(w map[string]any, more map[string]any) any {
		return with(map[string]any{"name": query.EndTarget, "inLanes": in, "when": w}, more)
	}
	notCut := func(w map[string]any) map[string]any {
		return with(w, map[string]any{"not": map[string]any{"in": "cuts"}})
	}
	return map[string]any{"name": "where the parts of a line come from", "ask": "follow", "direction": "backward", "matchSites": true,
		"lanes": []string{"value", laneRaw, laneCut, laneTested, laneUsed, laneCopied}, "rules": rules, "resultsOnly": true, "trajectories": query.GroupPerSourceOf + query.EndTarget,
		"narrow": map[string]any{"where": map[string]any{"not": map[string]any{"in": "cuts"}}},
		"ends": []any{
			end(notCut(map[string]any{"kinds": []string{"value"}, "mayHoldText": []string{"yes"}, "merge": "no",
				"notOps": []string{"Literal", "Zero", "FuncRef", "Closure", "Append", "ConstructObject", "ConstructCollection"}}), map[string]any{"alone": true}),
			end(notCut(map[string]any{"kinds": []string{"value"}, "notOps": []string{"Extract"}, "inputSources": "@input-sources"}), nil),
			end(notCut(map[string]any{"kinds": []string{"value"}, "sources": []string{"Param"}, "ownerEntry": "yes", "hasNot": []any{edgeTo("arg", "in", nil, nil)}}), nil),
			end(map[string]any{"kinds": []string{"value"}, "ops": []string{"ConstructCollection"}, "in": "buffers"}, nil),
			end(map[string]any{"kinds": []string{"value"}, "ops": []string{"Call", "OpaqueCall"}, "name": unescapes}, nil),
			end(with(anyValue, map[string]any{"in": "locals"}), nil),
			end(kinds("decl"), nil),
		}}
}

// decoded are the definitions of the variables that a decoder (JSON, YAML, …) is given to fill, by the handle of each and of its uses, and the handles of the fields of the types of what it is given, and of the types those are declared with.
func (e *Engine) decoded(ctx context.Context) (locals map[string]*query.Node, fields map[string]bool, err error) {
	p := &lineRecipe{e: e, ctx: ctx}
	decoders := p.matches(when{"labels": []string{"Codec"}, "ops": []string{"Call"}, "name": decodes}, nil)
	if len(decoders) == 0 || p.err != nil {
		return nil, nil, p.err
	}
	calls := p.whole(decoders)
	on := map[string]any{"inLanes": []string{"value", "given"}, "lane": "given"}
	pointer := map[string]any{"kinds": []string{"value"}, "name": map[string]any{"of": "opType", "match": "regex", "text": `^\*`}}
	filled := p.union(calls, p.from(calls, map[string]any{"name": "what a decoder fills", "ask": "follow", "direction": "backward", "startsAsOne": true, "lanes": []string{"value", "given", "local"},
		"rules": []any{
			hop("given", "operand", "in", map[string]any{"edge": aux("RoleArg", "RoleReceiver"), "inLanes": []string{"value"}, "lane": "given"}),
			hop("converted", "operand", "in", map[string]any{"from": ops("Convert"), "edge": aux("RoleFlow")}, on),
			hop("def→use", "def-use", "in", map[string]any{"from": isDefined}, on),
			hop("stored", "operand", "in", map[string]any{"from": ops("Define", "Assign"), "edge": aux("RoleStored")}, on),
			hop("the variable whose address it is", "local-def", "in", map[string]any{"from": ops("AddrLocal"), "inLanes": []string{"given"}, "lane": "local"})},
		"ends": []any{map[string]any{"name": query.EndTarget, "inLanes": []string{"given"}, "when": pointer}, map[string]any{"name": query.EndTarget, "inLanes": []string{"local"}, "when": anyValue}}}, nil))
	if p.err != nil {
		return nil, nil, p.err
	}
	s, err := e.rn.run(ctx, p.upTo(filled))
	if err != nil {
		return nil, nil, err
	}
	given := map[string]*query.Node{} // the definitions, by variableOf
	locals = map[string]*query.Node{}
	names := map[bool]map[string]bool{true: {}, false: {}} // whether the code is Go's → the types
	for _, n := range wrap(s).results() {
		if op := attr(n, "op"); op == "Define" || op == "Assign" {
			locals[n.Handle], given[variableOf(n)] = n, n
		}
		if t := pointee(attr(n, "opType")); t != "" {
			names[attr(n, "language") == "Go"][regexp.QuoteMeta(t)] = true
		}
	}
	if len(locals) > 0 {
		// a variable whose address is given away is read from its memory: a use of it has no definition
		in := map[string]int{"locals": p.whole(slices.Sorted(maps.Keys(locals)))}
		uses, err := findStep([]string{"value"}, when{"ops": []string{"Use"}, "in": map[string]any{"answer": "locals", "key": "owner"}})
		if err != nil {
			return nil, nil, err
		}
		uses.In = in
		if s, err = e.rn.run(ctx, append(slices.Clone(p.steps), uses)); err != nil {
			return nil, nil, err
		}
		for _, n := range wrap(s).results() {
			if made := given[variableOf(n)]; made != nil {
				locals[n.Handle] = made
			}
		}
	}
	out := map[string]bool{}
	for isGo, types := range names {
		if len(types) == 0 {
			continue
		}
		start, err := findStep([]string{"decl"}, when{"name": nameOf("decl", "^("+strings.Join(slices.Sorted(maps.Keys(types)), "|")+")$")})
		if err != nil {
			return nil, nil, err
		}
		field := kinds("decl")
		if isGo { // its decoders fill exported fields alone
			field["not"] = map[string]any{"name": nameOf("decl", `\.\p{Ll}\w*$`)}
		}
		lane := func(from, to string) map[string]any { return map[string]any{"inLanes": []string{from}, "lane": to} }
		q := &stateRecipe{steps: recipe{start}}
		q.from(0, map[string]any{"name": "the fields a decoder fills", "ask": "follow", "direction": "forward", "startsAsOne": true, "lanes": []string{"value", "field"},
			"rules": []any{hop("a field of it", "type-field", "out", lane("value", "field"), map[string]any{"to": field}), hop("declared with", "type-use", "out", lane("field", "value"))},
			"ends":  []any{map[string]any{"name": query.EndTarget, "when": kinds("decl")}}}, nil)
		if q.err != nil {
			return nil, nil, q.err
		}
		if s, err = e.rn.run(ctx, q.steps); err != nil {
			return nil, nil, err
		}
		for i := range s.Nodes {
			if n := &s.Nodes[i]; attr(n, "storage") != "" { // no type
				out[n.Handle] = true
			}
		}
	}
	return locals, out, nil
}

// variableOf names the variable that n, a use or a definition of one, is of: with its function.
func variableOf(n *query.Node) string { return ownerName(n) + " " + attr(n, "local") }

// lineSource is where a part of a line comes from: a value, or a field a decoder fills.
type lineSource struct {
	node    *query.Node
	kind    string
	seen    int           // lineLooks
	through []*query.Node // the fields and variables it is kept in on the way, from the line on
}

// lineLooks are what was seen of a line end on the way of a text, what says the least first.
var lineLooks = map[string]int{laneRaw: 0, laneCut: 1, laneTested: 2}

// lineSourceKinds are the values of LineTextKind, and Unknown, which it has as null, by how freely somebody outside the program chooses
// the text. Whether it is a file's or a peer's is not known of what is decoded or read as bytes.
var lineSourceKinds = map[string]int{"Request": 0, "Decoded": 1, "Read": 1, "Caller": 2, "Started": 3, "Unknown": 4}

func (s lineSource) rank() int {
	return s.seen*len(lineSourceKinds) + lineSourceKinds[s.kind]
}

// sourceKind is what the end n of whereFrom is; "" where the program makes the text itself.
func sourceKind(n *query.Node) string {
	if n.Kind != query.NodeValue {
		return "Decoded"
	}
	ins := append(attrs(n, "inputSources"), attrs(n, "writtenSources")...)
	for _, k := range []struct {
		kind    string
		threats []string
	}{{"Request", []string{"remote", "identity"}}, {"Read", []string{"file"}}, {"Started", []string{"local", "environment"}}} {
		if slices.ContainsFunc(ins, func(in string) bool { return slices.Contains(k.threats, inputThreat[in]) }) {
			return k.kind
		}
	}
	if attr(n, "op") == "Call" && unescaping.MatchString(attr(n, "callee")) {
		return "Decoded"
	}
	labels := attrs(n, "sourceLabels")
	switch {
	case slices.Contains(labels, "Network"):
		return "Request"
	case slices.ContainsFunc(labels, func(l string) bool { return l == "File" || l == "Store" }):
		return "Read"
	case attr(n, "op") == "ConstructCollection": // of step buffers
		return "Read"
	case attr(n, "op") == "Param" && !strings.HasPrefix(attr(n, "opType"), "*"): // an object is no text
		return "Caller"
	case slices.Contains([]string{"Call", "OpaqueCall", "IterNext", "OpaqueValue"}, attr(n, "op")):
		return "Unknown"
	}
	return ""
}

// precise is sources without the parameters of a handler of which another source is a piece: request.query beside request.
func precise(sources []lineSource) []lineSource {
	read := map[string]bool{} // the functions that read a piece of what they are given
	for _, s := range sources {
		if s.kind == "Request" && attr(s.node, "op") != "Param" {
			read[ownerName(s.node)] = true
		}
	}
	return slices.DeleteFunc(sources, func(s lineSource) bool { return attr(s.node, "op") == "Param" && read[ownerName(s.node)] })
}

// lineFacts are the steps the questions of where a text comes from are asked with.
type lineFacts struct {
	*lineRecipe
	in      map[string]int
	decoded map[string]bool        // the fields a decoder fills, by handle
	given   map[string]*query.Node // the variables a decoder is given: their definitions, by the handles of these and of their uses
	filled  map[string]bool        // the fields and variables that bytes are read into
	// next is what was found of a text or a field asked about, by its handle: the ends of whereFrom
	next map[string][]lineSource
}

// facts are the steps of lineFacts, added to p.
func (p *lineRecipe) facts() (*lineFacts, error) {
	f := &lineFacts{lineRecipe: p, next: map[string][]lineSource{}}
	testing := p.testing()
	looked := p.reached(p.from(testing, tested(), map[string]int{"testing": testing, "verdicts": p.verdicts()}))
	pieces, read := p.pieces(testing), p.buffers()
	f.in = map[string]int{"tested": looked, "pieces": pieces, "examined": p.union(looked, pieces), "cuts": p.cuts(), "buffers": p.reached(read)}
	if p.err != nil {
		return nil, p.err
	}
	locals, fields, err := p.e.decoded(p.ctx)
	if err != nil {
		return nil, err
	}
	f.decoded, f.given, f.in["locals"] = fields, locals, p.whole(slices.Sorted(maps.Keys(locals)))
	into, err := p.e.rn.run(p.ctx, p.upTo(read))
	if err != nil {
		return nil, err
	}
	f.filled = map[string]bool{}
	for i := range into.Nodes {
		if n := &into.Nodes[i]; attr(n, "storage") != "" {
			f.filled[n.Handle] = true
		}
	}
	// what is read and nothing in the program writes is filled by code that takes the fields as they come
	unwritten, err := findStep([]string{"decl"}, when{"storage": []string{"Field"}, "has": []any{edgeTo("link", "out", kinds("VFieldRead"), nil)},
		"hasNot": []any{edgeTo("link", "in", kinds("VFieldWrite"), nil)}})
	if err != nil {
		return nil, err
	}
	s, err := p.e.rn.run(p.ctx, recipe{unwritten})
	if err != nil {
		return nil, err
	}
	if f.decoded == nil {
		f.decoded = map[string]bool{}
	}
	for _, n := range wrap(s).results() {
		if !strings.HasPrefix(p.e.placeOfText(n), heldLibraries) {
			f.decoded[n.Handle] = true
		}
	}
	return f, nil
}

// ask asks where the values or fields of handles hs come from, and the fields these come through, until none is new.
func (f *lineFacts) ask(hs []string) error {
	for len(hs) > 0 {
		var fields []string
		for _, h := range hs {
			f.next[h] = []lineSource{}
		}
		for _, lane := range []string{laneRaw, laneCut, laneTested} {
			st, err := queryStep(whereFrom(lane), hs, false)
			if err != nil {
				return err
			}
			st.In = f.in
			ends, err := f.e.perSource(f.ctx, &f.stateRecipe, f.add(st))
			if err != nil {
				return err
			}
			for h, ns := range ends {
				for _, n := range ns {
					if n.Handle == h && n.Kind != query.NodeValue {
						continue
					}
					f.next[h] = append(f.next[h], lineSource{node: n, seen: lineLooks[lane]})
					if n.Kind != query.NodeValue {
						fields = append(fields, n.Handle)
					}
				}
			}
		}
		slices.Sort(fields)
		hs = slices.DeleteFunc(slices.Compact(fields), func(h string) bool { return f.next[h] != nil })
	}
	return nil
}

// sources are all the places the text of handle h comes from, each once for each of lineLooks, by the fewest fields.
func (f *lineFacts) sources(h string) []lineSource {
	type at struct {
		handle string
		seen   int
	}
	var out []lineSource
	seen := map[at]bool{{h, 0}: true}
	queue := []lineSource{{}}
	for i := 0; i < len(queue); i++ {
		from, of := queue[i], h
		if from.node != nil {
			of = from.node.Handle
		}
		for _, n := range f.next[of] {
			n.seen, n.through = max(n.seen, from.seen), from.through
			if made := f.given[n.node.Handle]; made != nil {
				n.node, n.kind = made, "Decoded"
			}
			if k := (at{n.node.Handle, n.seen}); seen[k] {
				continue
			} else {
				seen[k] = true
			}
			if n.node.Kind == query.NodeValue {
				if n.kind != "Decoded" {
					n.kind = sourceKind(n.node)
				}
				if n.kind != "" {
					out = append(out, n)
				}
				continue
			}
			if read := f.filled[n.node.Handle]; read || f.decoded[n.node.Handle] {
				d := n
				if d.kind = sourceKind(n.node); read {
					d.kind = "Read"
				}
				out = append(out, d)
			}
			n.through = append(slices.Clone(from.through), n.node)
			queue = append(queue, n)
		}
	}
	return precise(out)
}

// lineTexts answers Query.lineTexts: the sources of the parts, each once with the lines it comes to.
func (e *Engine) lineTexts(ctx context.Context, a map[string]any) (any, error) {
	p := &lineRecipe{e: e, ctx: ctx}
	starts, put := append(lineEndNumber(), lineEnd()), inLines()
	if boolArg(a, "logs") {
		starts, put = append(terminal(), map[string]any{"ops": []string{"Call"}, "labels": []string{"Log"}}), inLogs()
	}
	written := []string{}
	for _, w := range starts {
		w["ownCode"] = []string{"yes"}
		if w["lit"] != nil { // no number that is added to one
			w["hasNot"] = []any{edgeTo("operand", "out", nil, ops("Operator"))}
		}
		written = append(written, p.matches(w, nil)...)
	}
	if p.err != nil {
		return nil, p.err
	}
	if len(written) == 0 {
		none, err := findStep([]string{"value"}, starts[0])
		if err != nil {
			return nil, err
		}
		return e.list(ctx, recipe{none}, "LineText", func(n *query.Node, _ *section) *obj { return e.lineTextRow(n, &lineFound{}) })
	}
	ends := p.whole(written)
	p.nothing = p.minus(ends, ends)
	in := map[string]int{}
	if !boolArg(a, "logs") {
		in["terminal"] = p.terminalCalls()
	}
	parts := p.from(ends, put, in)
	if p.err != nil {
		return nil, p.err
	}
	r := p.upTo(parts)
	s, id, err := e.answer(ctx, r, "LineText")
	if err != nil {
		return nil, err
	}
	lines := slices.Clone(s.results())
	found := &lineFound{lines: map[string][]lineSource{}}
	if len(lines) > 0 {
		if err := found.sources(p, lines); err != nil {
			return nil, err
		}
	}
	if in := strArg(a, "in"); in != "" {
		found.rows = slices.DeleteFunc(found.rows, func(n *query.Node) bool { return !strings.HasPrefix(e.placeOfText(n), in) })
	}
	o := e.pageOf(&page{id: id, kind: "LineText", recipe: r, sec: s, rows: found.rows, row: func(n *query.Node, _ *section) *obj { return e.lineTextRow(n, found) }})
	o.vals["complete"] = false
	o.lazy["gaps"] = func(context.Context, call) (any, error) {
		return append([]*obj{notRecorded("a text is not followed through a key that the program writes into a map, nor through an object of code that is not held")}, e.gapsOf(r, s)...), nil
	}
	return o, nil
}

// lineFound is what lineTexts found: the places texts come from, and of each the lines, by its handle.
type lineFound struct {
	rows  []*query.Node
	lines map[string][]lineSource // node is the text in the line
}

// sources finds where the texts of lines come from.
func (l *lineFound) sources(p *lineRecipe, lines []*query.Node) error {
	f, err := p.facts()
	if err != nil {
		return err
	}
	held, err := p.e.rn.run(p.ctx, p.upTo(f.in["cuts"]))
	if err != nil {
		return err
	}
	whole := map[string]bool{} // the texts that hold no line end whatever they are made of
	for _, n := range wrap(held).results() {
		whole[n.Handle] = true
	}
	lines = slices.DeleteFunc(lines, func(n *query.Node) bool { return whole[n.Handle] })
	if err := f.ask(handlesOf(lines)); err != nil {
		return err
	}
	for _, n := range lines {
		for _, x := range f.sources(n.Handle) {
			h := x.node.Handle
			if l.lines[h] == nil {
				l.rows = append(l.rows, x.node)
			}
			x.node = n
			l.lines[h] = append(l.lines[h], x)
		}
	}
	byWay := func(x, y lineSource) int {
		return cmp.Or(cmp.Compare(x.rank(), y.rank()), cmp.Compare(len(x.through), len(y.through)))
	}
	for _, xs := range l.lines {
		slices.SortStableFunc(xs, func(x, y lineSource) int { return cmp.Or(byWay(x, y), cmp.Compare(place(x.node), place(y.node))) })
	}
	slices.SortStableFunc(l.rows, func(x, y *query.Node) int {
		return cmp.Or(byWay(l.lines[x.Handle][0], l.lines[y.Handle][0]), cmp.Compare(place(x), place(y)), cmp.Compare(x.Name, y.Name))
	})
	return nil
}

// placeOfText is the place of n, an operation or a field.
func (e *Engine) placeOfText(n *query.Node) string {
	if n.Kind == query.NodeValue {
		return place(n)
	}
	at, _ := e.fieldRow(n, nil).vals["place"].(string)
	return at
}

func (e *Engine) lineTextRow(n *query.Node, found *lineFound) *obj {
	o := newObj("LineText")
	lines := found.lines[n.Handle]
	o.vals["kind"], o.vals["tested"], o.vals["at"], o.vals["field"] = nilIfEmpty(strings.TrimPrefix(lines[0].kind, "Unknown")), lines[0].seen == lineLooks[laneTested], (*obj)(nil), (*obj)(nil)
	o.vals["cut"] = lines[0].seen == lineLooks[laneCut]
	if n.Kind == query.NodeValue {
		at := e.opRow(n, nil)
		o.vals["at"], o.vals["place"] = at, nilIfEmpty(place(n))
		o.lazy["owner"] = at.lazy["owner"]
		o.vals["name"] = ownerName(n)
	} else {
		field := e.fieldRow(n, nil)
		o.vals["field"], o.vals["place"], o.vals["name"], o.vals["owner"] = field, field.vals["place"], field.vals["name"], (*obj)(nil)
	}
	in := []*obj{}
	seen := map[string]bool{} // a line this comes to as it is and past a test is listed once
	for _, x := range lines {
		if seen[x.node.Handle] {
			continue
		}
		seen[x.node.Handle] = true
		l := newObj("LinePart")
		l.vals["text"], l.vals["tested"], l.vals["cut"] = e.opRow(x.node, nil), x.seen == lineLooks[laneTested], x.seen == lineLooks[laneCut]
		through := []*obj{}
		for _, f := range x.through {
			through = append(through, e.fieldRow(f, nil))
		}
		l.vals["through"] = through
		in = append(in, l)
	}
	o.vals["lineCount"] = len(in)
	o.lazy["lines"] = func(_ context.Context, c call) (any, error) {
		first, err := intArg(c.args, "first", len(in))
		return in[:min(max(first, 0), len(in))], err
	}
	return o
}
