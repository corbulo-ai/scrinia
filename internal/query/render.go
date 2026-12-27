package query

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Encode writes the JSON form of sections to w: a compact array and a newline, one text for one answer (every list
// is sorted), its trails listed. The bytes are encoding/json's (an Encoder's Encode of sections), written a piece at a time: each
// section's fields, and each element of its lists (nodes, edges, results, breaks, frontier), are encoded and written
// alone, so an answer's encoding is never held whole. A json.Encoder holds it: it encodes the whole value before it
// writes, and AnswerHash naming a relations answer of every repository file held about 1.2 GB of text, beside the
// answer, to take its sum.
func Encode(w io.Writer, sections []*Section) error {
	// what an encoded answer states: its trails listed, as Materialized lists them, one trail group at a time
	// (trailEdges)
	listed := make([]listedSection, len(sections))
	for i, s := range sections {
		if s == nil || len(s.Trails) == 0 {
			listed[i] = listedSection{s: s}
			continue
		}
		c := *s
		c.Nodes, c.Edges, c.Trails = slices.Clone(s.Nodes), slices.Clone(s.Edges), slices.Clone(s.Trails)
		Order(&c)
		te, err := newTrailEdges(&c)
		if err != nil {
			return err
		}
		c.Trails = nil
		listed[i] = listedSection{s: &c, trails: te}
	}
	if sections == nil {
		listed = nil
	}
	bw := bufio.NewWriter(w)
	if err := encodeSections(bw, listed); err != nil {
		return fmt.Errorf("query: encoding sections: %w", err)
	}
	if err := bw.WriteByte('\n'); err != nil {
		return fmt.Errorf("query: encoding sections: %w", err)
	}
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("query: encoding sections: %w", err)
	}
	return nil
}

// listedSection is a section to encode, and, when it has trails, its edges with them listed.
type listedSection struct {
	s      *Section
	trails *trailEdges
}

func encodeSections(w *bufio.Writer, sections []listedSection) error {
	if len(sections) == 0 {
		if sections == nil {
			return encodeValue(w, []*Section(nil)) // null
		}
		return encodeValue(w, []*Section{}) // []
	}
	if err := w.WriteByte('['); err != nil {
		return err
	}
	for i, ls := range sections {
		if err := comma(w, i); err != nil {
			return err
		}
		if ls.s == nil {
			if _, err := w.WriteString("null"); err != nil {
				return err
			}
			continue
		}
		if err := encodeFields(w, reflect.ValueOf(ls.s).Elem(), ls.trails); err != nil {
			return err
		}
	}
	return w.WriteByte(']')
}

// encodeTrailEdges writes the edges of a section with its trails listed (trailEdges), an edge at a time: null or []
// for none, as the section's own edges would be written.
func encodeTrailEdges(w *bufio.Writer, te *trailEdges) error {
	n := 0
	var buf []byte // one edge's text, the buffer reused: a path answer's trails list millions of member edges
	for e, ok := te.next(); ok; e, ok = te.next() {
		b := byte(',')
		if n == 0 {
			b = '['
		}
		if err := w.WriteByte(b); err != nil {
			return err
		}
		var plain bool
		if buf, plain = e.appendPlain(buf[:0]); plain {
			if _, err := w.Write(buf); err != nil {
				return err
			}
		} else {
			x := e // its own copy: the loop's edge, its address taken, would be made on the heap for every edge
			if err := encodeValue(w, &x); err != nil {
				return err
			}
		}
		n++
	}
	if n == 0 {
		return encodeValue(w, te.s.Edges)
	}
	return w.WriteByte(']')
}

// encodeFields writes struct v as encoding/json writes it (each exported field by its json name, omitempty as json
// omits), a list field element by element. A struct that encodes itself (json.Marshaler) or a field option other than
// omitempty would be written otherwise by encoding/json, and is refused. A section's edges with its trails listed
// (trails; nil for a section without them) are written from them.
func encodeFields(w *bufio.Writer, v reflect.Value, trails *trailEdges) error {
	t := v.Type()
	marshaler := reflect.TypeFor[json.Marshaler]()
	if t.Implements(marshaler) || reflect.PointerTo(t).Implements(marshaler) {
		return fmt.Errorf("%s encodes itself, and is not written field by field", t.Name())
	}
	if err := w.WriteByte('{'); err != nil {
		return err
	}
	written := 0
	for i := range t.NumField() {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		tag := sf.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if sf.Anonymous || (opts != "" && opts != "omitempty") {
			return fmt.Errorf("%s.%s is embedded or has json options %q, and is not written field by field", t.Name(), sf.Name, opts)
		}
		if name == "" {
			name = sf.Name
		}
		fv := v.Field(i)
		if opts == "omitempty" && emptyValue(fv) {
			continue
		}
		if err := comma(w, written); err != nil {
			return err
		}
		written++
		if err := encodeValue(w, name); err != nil {
			return err
		}
		if err := w.WriteByte(':'); err != nil {
			return err
		}
		if trails != nil && sf.Name == "Edges" {
			if err := encodeTrailEdges(w, trails); err != nil {
				return err
			}
			continue
		}
		if fv.Kind() == reflect.Slice && fv.Len() > 0 {
			if err := encodeList(w, fv); err != nil {
				return err
			}
			continue
		}
		if err := encodeValue(w, addressed(fv)); err != nil {
			return err
		}
	}
	return w.WriteByte('}')
}

// encodeList writes non-empty slice v one element at a time.
func encodeList(w *bufio.Writer, v reflect.Value) error {
	if err := w.WriteByte('['); err != nil {
		return err
	}
	for i := range v.Len() {
		if err := comma(w, i); err != nil {
			return err
		}
		if err := encodeValue(w, addressed(v.Index(i))); err != nil {
			return err
		}
	}
	return w.WriteByte(']')
}

// addressed is v as encoding/json encodes it where it is addressable (a field of a struct reached by pointer, an
// element of a slice): through a pointer, so a MarshalJSON with a pointer receiver is called as it is there.
func addressed(v reflect.Value) any {
	if v.CanAddr() {
		return v.Addr().Interface()
	}
	return v.Interface()
}

func encodeValue(w *bufio.Writer, x any) error {
	var b []byte
	var err error
	if e, ok := x.(*Edge); ok && e != nil {
		// an edge's own text is encoding/json's, compact and escaped (Edge.MarshalJSON): json.Marshal would check and
		// compact a copy of it again, and that was most of naming a path answer, whose trails list every edge of
		// every trajectory
		b, err = e.MarshalJSON()
	} else {
		b, err = json.Marshal(x)
	}
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

// comma separates element i from the one before it.
func comma(w *bufio.Writer, i int) error {
	if i == 0 {
		return nil
	}
	return w.WriteByte(',')
}

// emptyValue is encoding/json's omitempty test.
func emptyValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8,
		reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr, reflect.Float32, reflect.Float64, reflect.Interface,
		reflect.Pointer:
		return v.IsZero()
	default:
		return false
	}
}

// Text renders sections as lines: the query, each edge, each result with its ends, each break, each frontier
// handle, and the totals.
func Text(out io.Writer, sections []*Section) error {
	sections, err := materializedAll(sections)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, s := range sections {
		names := make(map[string]string, len(s.Nodes))
		ends := map[string][]string{}
		results := make(map[string]bool, len(s.Result))
		for _, id := range s.Result {
			results[id] = true
		}
		var byBasis []string          // nodes with a basis that are no result, by id (s.Nodes is in id order)
		suffix := map[string]string{} // what a node's result line adds: a group's count and rank, a basis
		for _, n := range s.Nodes {
			names[n.ID] = n.Name
			if n.Kind == NodeGroup {
				// a group's result line states its count and rank (its member edges are the edge lines)
				for _, a := range n.Attrs {
					if a.Name == GroupAttrCount || a.Name == GroupAttrRank {
						suffix[n.ID] += "  " + a.Name + " " + a.Value
					}
				}
			}
			if n.Basis != "" {
				suffix[n.ID] += "  [basis " + n.Basis + "]"
				if !results[n.ID] {
					byBasis = append(byBasis, n.ID)
				}
			}
			for _, a := range n.Attrs {
				if a.Name == "end" {
					ends[n.ID] = append(ends[n.ID], a.Value)
				}
			}
			for i, e := range ends[n.ID] {
				// an end's typed attributes ("<end>.<attribute>") follow it
				var typed []string
				for _, a := range n.Attrs {
					if k, ok := strings.CutPrefix(a.Name, e+"."); ok {
						typed = append(typed, k+"="+a.Value)
					}
				}
				if len(typed) > 0 {
					ends[n.ID][i] = e + " (" + strings.Join(typed, ", ") + ")"
				}
			}
		}
		starts := make([]string, len(s.Query.Starts))
		for i, id := range s.Query.Starts {
			starts[i] = names[id]
		}
		b.WriteString("== " + string(s.Query.Ask) + " " + s.Query.Name + " of [" + strings.Join(starts, ", ") + "] (" +
			string(s.Query.Filters.Direction) + ")\n")
		for _, e := range s.Edges {
			place := ""
			switch {
			case e.HasPart:
				place = ", part " + strconv.FormatUint(uint64(e.Part), 10)
			case e.Template:
				place = ", the format"
			}
			if e.Form != "" {
				place += ", " + e.Form
			}
			if e.Exposure != "" {
				place += ", exposure " + e.Exposure
			}
			b.WriteString("edge " + names[e.From] + " → " + names[e.To] + "  (" + e.Kind + ", " + string(e.Evidence) + place + ")\n")
		}
		for _, id := range s.Result {
			if len(ends[id]) == 0 {
				b.WriteString("result " + names[id] + suffix[id] + "\n") // a find's match: no end names it
			}
			for _, e := range ends[id] {
				b.WriteString("result " + names[id] + ": " + e + suffix[id] + "\n")
			}
		}
		for _, id := range byBasis {
			b.WriteString("node " + names[id] + suffix[id] + "\n")
		}
		for _, br := range s.Breaks {
			b.WriteString("break " + names[br.At] + ": " + br.Kind + " " + br.Reason + ": " + br.Detail)
			b.WriteString(" (far side of " + names[br.FarKey] + ": ")
			if br.Far == FarNoneStored {
				b.WriteString("none is stored)")
			} else {
				b.WriteString(strconv.Itoa(len(br.Candidates)) + " stored candidates)")
			}
			b.WriteString("\n")
			for _, c := range br.Candidates {
				b.WriteString("candidate " + c.To + " (" + c.Kind + ")  handle " + c.Handle + "\n")
			}
		}
		for _, f := range s.Frontier {
			b.WriteString("frontier " + names[f.At] + "  handle " + f.Handle + "\n")
		}
		b.WriteString(strconv.Itoa(len(s.Nodes)) + " nodes, " + strconv.Itoa(len(s.Edges)) + " edges, " + strconv.Itoa(len(s.Result)) +
			" results, " + strconv.Itoa(len(s.Breaks)) + " breaks, " + strconv.Itoa(len(s.Frontier)) + " frontier, complete " +
			strconv.FormatBool(s.Complete) + "\n")
		if v := s.Verdict; v != nil {
			witness := make([]string, len(v.Witness))
			for i, id := range v.Witness {
				witness[i] = names[id]
			}
			b.WriteString(VerdictLine(v, witness) + "\n")
		}
	}
	_, err = io.WriteString(out, b.String())
	return err
}

// VerdictLine is a path answer's verdict as one line: the claim, the outcome, the witness (as given: names or ids) and
// the reasons it is unresolved.
func VerdictLine(v *Verdict, witness []string) string {
	line := "verdict " + string(v.Claim) + " " + v.Outcome
	if len(witness) > 0 {
		line += "  witness " + strings.Join(witness, ", ")
	}
	if len(v.Reasons) > 0 {
		line += "  reasons " + strings.Join(v.Reasons, "; ")
	}
	return line
}

// materializedAll are sections with their trails listed (Materialized): what an encoded answer states.
func materializedAll(sections []*Section) ([]*Section, error) {
	if sections == nil {
		return nil, nil // encoded as null
	}
	out := make([]*Section, len(sections))
	for i, s := range sections {
		if s == nil {
			continue // encoded as null, as encoding/json writes it
		}
		m, err := Materialized(s)
		if err != nil {
			return nil, err
		}
		out[i] = m
	}
	return out, nil
}
