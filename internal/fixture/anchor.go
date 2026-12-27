package fixture

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Source is one fixture file's text with its line starts.
type Source struct {
	text  []byte
	lines []uint32 // byte offset of the start of each line
}

// NewSource indexes a file's text by line.
func NewSource(text []byte) *Source {
	s := &Source{text: text, lines: []uint32{0}}
	for i, c := range text {
		if c == '\n' {
			s.lines = append(s.lines, uint32(i+1))
		}
	}
	return s
}

// Line is the 1-based line of byte offset off.
func (s *Source) Line(off uint32) int {
	return sort.Search(len(s.lines), func(i int) bool { return s.lines[i] > off })
}

// Span is a byte range [Start, End) of a source file.
type Span struct {
	Start, End uint32
}

// spanText is how an anchor writes a span: the span's text up to its first line break, with runs of white space
// written as one space and a backtick written \x60; a span that continues on later lines ends in " …".
func (s *Source) spanText(sp Span) (string, error) {
	if sp.End < sp.Start || int(sp.End) > len(s.text) {
		return "", fmt.Errorf("span [%d,%d) outside the source (%d bytes)", sp.Start, sp.End, len(s.text))
	}
	t := string(s.text[sp.Start:sp.End])
	first, _, more := strings.Cut(t, "\n")
	out := strings.ReplaceAll(strings.Join(strings.Fields(first), " "), "`", `\x60`)
	if more {
		out += " …"
	}
	return out, nil
}

// Anchors names the items of one body (ops, block exits: whatever the caller registers) by source anchors.
//
// An anchor is L<line> `<text>`: the items whose span starts on that line and whose text (spanText) is <text>.
// When the same text starts at several offsets of one line, the anchor of the k-th of them (in source order,
// counting from 1) carries #k; items at one offset with one span share their anchor.
type Anchors struct {
	src   *Source
	spans []Span
	names []string
	byKey map[string][]int
}

// NewAnchors registers the spans of a body's items; item i is spans[i].
func NewAnchors(src *Source, spans []Span) (*Anchors, error) {
	a := &Anchors{src: src, spans: spans, names: make([]string, len(spans)), byKey: map[string][]int{}}
	type key struct {
		line int
		text string
	}
	starts := map[key][]uint32{}
	texts := make([]string, len(spans))
	for i, sp := range spans {
		t, err := src.spanText(sp)
		if err != nil {
			return nil, fmt.Errorf("item %d: %w", i, err)
		}
		texts[i] = t
		k := key{src.Line(sp.Start), t}
		if !containsU32(starts[k], sp.Start) {
			starts[k] = append(starts[k], sp.Start)
		}
	}
	for k := range starts {
		sort.Slice(starts[k], func(i, j int) bool { return starts[k][i] < starts[k][j] })
	}
	for i, sp := range spans {
		k := key{src.Line(sp.Start), texts[i]}
		name := "L" + strconv.Itoa(k.line) + " `" + k.text + "`"
		if offs := starts[k]; len(offs) > 1 {
			name += "#" + strconv.Itoa(indexU32(offs, sp.Start)+1)
		}
		a.names[i] = name
		a.byKey[name] = append(a.byKey[name], i)
	}
	return a, nil
}

// Name is item i's anchor.
func (a *Anchors) Name(i int) string { return a.names[i] }

// Items are the items an anchor names; none when it names nothing.
func (a *Anchors) Items(anchor string) []int { return a.byKey[anchor] }

// anchorPattern finds anchors inside an assertion line.
var anchorPattern = regexp.MustCompile("L\\d+ `[^`]*`(#\\d+)?")

func containsU32(xs []uint32, x uint32) bool { return indexU32(xs, x) >= 0 }

func indexU32(xs []uint32, x uint32) int {
	for i, y := range xs {
		if y == x {
			return i
		}
	}
	return -1
}
