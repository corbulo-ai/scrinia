// Package fmt is the catalogue of fmt's print and scan families: formatting sits on the standard library's
// effect and format boundary, so these calls are rules, not slices. Sprint and Sprintf, Errorf and
// Appendf keep their ported records; this package states the rest of the families.
//
// Read at the standard library of go1.25.7, the module toolchain: fmt/print.go and fmt/scan.go (the line ranges
// each rule's Source cites). The oracle table (testdata/oracles.txt) restates every rule from those lines.
package fmt

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "fmt"

// Package is the fmt catalogue package.
var Package = &c.Package{ID: 65, Name: "fmt", Entries: entries()}

const src = "fmt@go1.25.7 src/fmt/"

func entries() []c.Entry {
	// std marks a rule read at the toolchain's standard library; its Source is the library lines it is read from
	// (what the oracle check prints beside its verdict), not the rule's definition site.
	std := func(e c.Entry, source string) c.Entry {
		e.Module, e.Versions, e.Source = c.StandardModule, c.Versions{Min: "go1.25.7", Max: "go1.25.7"}, source
		return e
	}
	write := c.M("io", "Writer", "Write")
	read := c.M("io", "Reader", "Read")
	r0, r1 := c.Res(0), c.Res(1)
	// fprint: the printer formats the operands from arg `from` on (and a format at arg `from`-1) into its buffer and
	// calls arg 0's Write once with it; Write's results are the call's.
	fprint := func(name string, params, from uint8, lines string) c.Entry {
		return std(c.Rule(c.Fn(pkg, name), c.Entry{Summary: &c.Summary{Params: params, Variadic: true, NResults: 2, Panics: true,
			Callbacks: []c.Callback{{Function: c.Arg(0), Method: &write, When: c.WhenNow, Params: []c.Passed{c.PassDerived(c.Arg(from))},
				Results: []c.Returned{{To: &r0, How: c.HowCopy}, {To: &r1, How: c.HowCopy}}}}}}), src+lines)
	}
	// stdout: Fprint* on os.Stdout: a write to the standard output.
	stdout := func(name string, params uint8, lines string) c.Entry {
		return std(c.Rule(c.Fn(pkg, name), c.Entry{Labels: []model.LabelKind{model.LabelLog},
			Summary: &c.Summary{Params: params, Variadic: true, NResults: 2, Panics: true}}), src+lines)
	}
	// derived: every argument reaches result 0, computed from it.
	derived := func(name string, params uint8, extra []c.Flow, lines string) c.Entry {
		s := &c.Summary{Params: params, Variadic: true, NResults: 1, Panics: true}
		for i := uint8(0); i < params; i++ {
			s.Flows = append(s.Flows, c.Flow{From: c.Arg(i), To: r0, How: c.HowDerived})
		}
		s.Flows = append(s.Flows, extra...)
		return std(c.Rule(c.Fn(pkg, name), c.Entry{Summary: s}), src+lines)
	}
	// scanned: what each operand from arg `ops` on points at is written from the scanned text.
	below := func(i uint8) c.Endpoint { e := c.Arg(i); e.Below = true; return e }
	sscan := func(name string, params, ops uint8, lines string) c.Entry {
		s := &c.Summary{Params: params, Variadic: true, NResults: 2, Panics: true}
		for i := uint8(0); i < ops; i++ { // the string and, for Sscanf, the format
			s.Flows = append(s.Flows, c.Flow{From: c.Arg(i), To: below(ops), How: c.HowDerived})
		}
		return std(c.Rule(c.Fn(pkg, name), c.Entry{Summary: s}), src+lines)
	}
	fscan := func(name string, params, ops uint8, lines string) c.Entry {
		s := &c.Summary{Params: params, Variadic: true, NResults: 2, Panics: true,
			Callbacks: []c.Callback{{Function: c.Arg(0), Method: &read, When: c.WhenEach, Params: []c.Passed{c.Made()}}}}
		for i := uint8(0); i < ops; i++ { // the reader's text and, for Fscanf, the format
			s.Flows = append(s.Flows, c.Flow{From: c.Arg(i), To: below(ops), How: c.HowDerived})
		}
		return std(c.Rule(c.Fn(pkg, name), c.Entry{Summary: s}), src+lines)
	}
	scan := func(name string, params, ops uint8, lines string) c.Entry {
		s := &c.Summary{Params: params, Variadic: true, NResults: 2, Panics: true,
			Externals: []c.External{{To: below(ops), Source: model.InputStdin}}}
		if ops > 0 { // Scanf's format
			s.Flows = []c.Flow{{From: c.Arg(0), To: below(ops), How: c.HowDerived}}
		}
		return std(c.Rule(c.Fn(pkg, name), c.Entry{Summary: s}), src+lines)
	}
	// Append and Appendln append the formatted bytes to b: the result holds b's bytes and the operands' text, and
	// where b's capacity holds them they are written into b's array (as the ported Appendf states).
	appendTo := []c.Flow{{From: c.Arg(1), To: c.Arg(0), How: c.HowDerived}}
	return []c.Entry{
		fprint("Fprint", 2, 1, "print.go:260-266: Fprint formats a with doPrint into a printer buffer and returns w.Write(p.buf)"),
		fprint("Fprintln", 2, 1, "print.go:302-308: Fprintln formats a with doPrintln into a printer buffer and returns w.Write(p.buf)"),
		fprint("Fprintf", 3, 2, "print.go:222-228: Fprintf formats a under format with doPrintf into a printer buffer and returns "+
			"w.Write(p.buf); the format's own text also reaches the bytes (one source per passed value: a is stated)"),
		stdout("Print", 1, "print.go:271-273: Print is Fprint(os.Stdout, a...)"),
		stdout("Println", 1, "print.go:313-315: Println is Fprintln(os.Stdout, a...)"),
		stdout("Printf", 2, "print.go:232-234: Printf is Fprintf(os.Stdout, format, a...)"),
		derived("Sprintln", 1, nil, "print.go:319-325: Sprintln formats a with doPrintln and returns the buffer as a string"),
		derived("Append", 2, appendTo, "print.go:287-293: Append formats a with doPrint and returns append(b, p.buf...)"),
		derived("Appendln", 2, appendTo, "print.go:330-336: Appendln formats a with doPrintln and returns append(b, p.buf...)"),
		scan("Scan", 1, 0, "scan.go:63-65: Scan is Fscan(os.Stdin, a...): the operands' pointees are written from standard input"),
		scan("Scanln", 1, 0, "scan.go:69-71: Scanln is Fscanln(os.Stdin, a...)"),
		scan("Scanf", 2, 1, "scan.go:80-82: Scanf is Fscanf(os.Stdin, format, a...)"),
		sscan("Sscan", 2, 1, "scan.go:99-101: Sscan is Fscan over a reader of str: the operands' pointees are written from str"),
		sscan("Sscanln", 2, 1, "scan.go:105-107: Sscanln is Fscanln over a reader of str"),
		sscan("Sscanf", 3, 2, "scan.go:113-115: Sscanf is Fscanf over a reader of str under format"),
		fscan("Fscan", 2, 1, "scan.go:121-126: Fscan reads r (its Read, through readRune) and writes the operands' pointees from the text"),
		fscan("Fscanln", 2, 1, "scan.go:130-135: Fscanln is Fscan stopping at a newline"),
		fscan("Fscanf", 3, 2, "scan.go:141-146: Fscanf reads r under format and writes the operands' pointees"),
	}
}
