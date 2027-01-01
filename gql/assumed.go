package gql

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// assumedUnasked is the name of a verdict's assumed calls that the document did not ask. A text answer says in one line how many they are.
const assumedUnasked = "assumed, unasked"

// librariesShown is how many libraries that line names.
const librariesShown = 3

// assumedCalls writes the calls that verdict v takes to return: each where the document asks them, else that of the question's start and
// one line about the others.
func (w *textWriter) assumedCalls(v *out, ind int) {
	key := slices.IndexFunc(v.keys, func(k string) bool { return v.name[k] == "assumed" || v.name[k] == assumedUnasked })
	if key < 0 {
		return
	}
	calls, _ := v.vals[v.keys[key]].([]*out)
	brief := v.name[v.keys[key]] == assumedUnasked
	var others []string
	for _, a := range calls {
		callees, _ := a.vals["callee"].([]string)
		label := "assumed returns"
		switch {
		case a.vals["kind"] == "Start":
			label = "assumed returns (the start's call)"
		case brief:
			others = append(others, libraryOf(callees))
			continue
		}
		w.line(ind, "%s: %s %s", label, str(a.vals["place"]), strings.Join(callees, ", "))
	}
	if len(others) == 1 {
		w.line(ind, "assumed: 1 call into code outside the graph returns (%s): ask assumed { place callee } for it", others[0])
	} else if len(others) > 1 {
		w.line(ind, "assumed: %d calls into code outside the graph return (%s): ask assumed { place callee } for all", len(others), mostOf(others))
	}
}

// ifCallsReturn says in one line what an open claim is if the calls it names return.
func (w *textWriter) ifCallsReturn(v *out, ind int) {
	key := slices.IndexFunc(v.keys, func(k string) bool { return v.name[k] == "ifCallsReturn" })
	if key < 0 {
		return
	}
	then, _ := v.vals[v.keys[key]].(*out)
	if then == nil {
		return
	}
	calls, _ := then.vals["calls"].([]*out)
	named := make([]string, len(calls))
	for i, c := range calls {
		callees, _ := c.vals["callee"].([]string)
		of := strings.Join(callees, ", ")
		if of == "" {
			of = str(c.vals["source"])
		}
		named[i] = strings.TrimSpace(str(c.vals["place"]) + " " + of)
	}
	more := ""
	if len(named) > callsNamed {
		named, more = named[:callsNamed], fmt.Sprintf("; +%d more: ask ifCallsReturn { calls { place callee source } }", len(calls)-callsNamed)
	}
	w.line(ind, "%s, unless one of these calls never returns: %s%s", str(then.vals["result"]), strings.Join(named, "; "), more)
}

// callsNamed is how many calls that line names.
const callsNamed = 3

// mostOf counts names: the most frequent, and how many others there are.
func mostOf(names []string) string {
	count := map[string]int{}
	var order []string
	for _, n := range names {
		if count[n] == 0 {
			order = append(order, n)
		}
		count[n]++
	}
	slices.SortStableFunc(order, func(a, b string) int { return count[b] - count[a] })
	shown := order[:min(librariesShown, len(order))]
	parts := make([]string, len(shown), len(shown)+1)
	for i, n := range shown {
		parts[i] = fmt.Sprintf("%s %d", n, count[n])
	}
	if more := len(order) - len(shown); more > 0 {
		parts = append(parts, fmt.Sprintf("… +%d more", more))
	}
	return strings.Join(parts, ", ")
}

// noCallee stands for the library of a call that nothing is known to run.
const noCallee = "callee not known"

// libraryOf is the library, or the package of it, that a call's callees begin with: "go.etcd.io/bbolt" of "go.etcd.io/bbolt.Open",
// "java.io" of "java:java.io.File.delete()". A name with no library before it stands for itself.
func libraryOf(callees []string) string {
	if len(callees) == 0 {
		return noCallee
	}
	name, _, _ := strings.Cut(strings.TrimPrefix(callees[0], "node "), "(")
	if language, rest, ok := strings.Cut(name, ":"); ok && !strings.HasPrefix(rest, ":") && !strings.ContainsAny(language, "./<") {
		name = rest
	}
	path := strings.LastIndex(name, "/") + 1
	parts := strings.Split(name[path:], ".")
	n := 1
	if strings.HasPrefix(callees[0], "java:") { // its packages have several parts, and its classes begin with a capital
		n = max(1, slices.IndexFunc(parts, func(part string) bool {
			first, _ := utf8.DecodeRuneInString(part)
			return unicode.IsUpper(first)
		}))
	}
	if len(parts) > 1 && parts[1] == "sol" { // a contract's file
		n = 2
	}
	return name[:path] + strings.Join(parts[:n], ".")
}
