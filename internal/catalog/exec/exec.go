// Package exec is the catalogue of os/exec: subprocess execution.
package exec

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "os/exec"

// read is the release the summaries below were read from.
var read = c.Versions{Min: "go1.25.7", Max: "go1.25.7"}

// Package is the os/exec catalogue package.
var Package = &c.Package{ID: 3, Name: "exec", Entries: entries(), Cells: written()}

// written are the fields of a Cmd its methods write, as far as a program sees them (exec.go: every assignment to an
// exported field but those of StdinPipe, StdoutPipe and StderrPipe).
func written() []c.Cell {
	var out []c.Cell
	for _, f := range []struct{ name, at string }{{"Err", "654"}, {"Process", "725"}, {"ProcessState", "926"}} {
		out = append(out, c.Cell{Name: cell(f.name), Field: &c.FieldRef{Pkg: pkg, Type: "Cmd", Name: f.name}, Source: "os/exec@go1.25.7 src/os/exec/exec.go:" + f.at})
	}
	return out
}

func cell(field string) string { return pkg + ".Cmd." + field }

// running is the summary of a Cmd method that starts or waits for the process, with results values (the last is
// the error). The error is not only the receiver's: Start returns c.Err, c.lookPathErr and c.ctx.Err() — the
// receiver's — but also what os.StartProcess and the pipe setup return, and Wait returns c.Process.Wait's error or
// an *ExitError it makes from the process's exit state: the operating system and the process decide them, which no
// input of the call is. So the summary is not the whole boundary (Complete is false; Start states its own): the receiver reaches every
// result, the method writes fields of the receiver (writes: Start Err and Process, Wait ProcessState,
// Output Stdout and Stderr; the others are unexported), calls what the receiver holds
// (c.Cancel, the readers and writers it copies) and may panic.
func running(results uint8, writes ...string) *c.Summary {
	s := &c.Summary{NResults: results, Panics: true}
	for _, f := range writes {
		s.Writes = append(s.Writes, c.CellOf(c.Recv(), cell(f)))
	}
	for i := uint8(0); i < results; i++ {
		s.Flows = append(s.Flows, c.Flow{From: c.Recv(), To: c.Res(i), How: c.HowDerived})
	}
	return s
}

// copied are the methods Start's goroutines call of what the program put in the receiver's fields (exec.go:535-590, 599-615:
// io.Copy from Stdin, to Stdout and Stderr), and Cancel, called when the context is done (788-830).
func copied() []c.Callback {
	in := func(field string) c.Endpoint { return c.Endpoint{Kind: model.PositionReceiver, Field: field} }
	read, write := c.M("io", "Reader", "Read"), c.M("io", "Writer", "Write")
	return []c.Callback{{Function: in("Stdin"), Method: &read, When: c.WhenRepeated}, {Function: in("Stdout"), Method: &write, When: c.WhenRepeated},
		{Function: in("Stderr"), Method: &write, When: c.WhenRepeated}, {Function: in("Cancel"), When: c.WhenLater}}
}

func entries() []c.Entry {
	var out []c.Entry
	for _, f := range []string{"Command", "CommandContext"} {
		out = append(out, c.Rule(c.Fn(pkg, f), c.Entry{Labels: []model.LabelKind{model.LabelProcExec}}))
	}
	for _, m := range []struct {
		name    string
		results uint8
		label   bool
		writes  []string
		source  string
	}{
		{"Run", 1, true, []string{"Err", "Process", "ProcessState"}, "os/exec@go1.25.7 src/os/exec/exec.go:622-627 (Start's error, else Wait's), 635-779, 914-950"},
		{"Start", 1, true, []string{"Err", "Process"}, "os/exec@go1.25.7 src/os/exec/exec.go:635-779 (c.Err, c.lookPathErr, c.ctx.Err(); the errors of the pipes and of os.StartProcess at 733-744)"},
		{"Wait", 1, false, []string{"ProcessState"}, "os/exec@go1.25.7 src/os/exec/exec.go:914-950 (c.Process.Wait's error, an *ExitError of the exit state, the context's and the copying goroutines' errors)"},
		{"Output", 2, true, []string{"Err", "Process", "ProcessState", "Stdout", "Stderr"}, "os/exec@go1.25.7 src/os/exec/exec.go:1006-1025 (the bytes the process wrote to a buffer set as c.Stdout; Run's error)"},
		{"CombinedOutput", 2, true, []string{"Err", "Process", "ProcessState", "Stdout", "Stderr"}, "os/exec@go1.25.7 src/os/exec/exec.go:1029-1041 (the bytes the process wrote to a buffer set as c.Stdout and c.Stderr; Run's error)"},
	} {
		e := c.Entry{Callee: c.M(pkg, "Cmd", m.name), Summary: running(m.results, m.writes...), Source: m.source, Module: c.StandardModule, Versions: read}
		switch m.name {
		case "Wait": // it starts nothing
		case "Start": // stated whole: its error is a field's, the context's or what the operating system answers
			e.Summary.Complete = true
			e.Summary.Callbacks = copied()
			e.Summary.Externals = []c.External{{To: c.Res(0), Source: model.InputHost}}
		default: // code the receiver holds runs before they return; which, the callbacks of Start say
			e.Summary.Invokes = []c.Endpoint{c.Recv()}
			e.Summary.Callbacks = copied()
		}
		if m.label {
			e.Labels = []model.LabelKind{model.LabelProcExec}
		}
		out = append(out, e)
	}
	return out
}
