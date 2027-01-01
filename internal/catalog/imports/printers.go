package imports

import "strings"

// Printing is how a function prints or encodes what it is given by reflection: which methods of a value it calls, and how far it goes into what the
// value holds.
type Printing uint8

// The ways of printing.
const (
	PrintsAsFmt      Printing = 1 << iota // Format, Error, String, GoString; fields that are exported, elements and keys, a pointer only at the top
	PrintsAsJSON                          // MarshalJSON, MarshalText; through every pointer
	PrintsAsSlog                          // LogValue, and then as its handler has it: as fmt or as JSON
	PrintsAsTemplate                      // the methods that the text of the template names; the rest as fmt
)

// Printer is a function of Go's standard library that prints or encodes what it is given.
type Printer struct {
	How  Printing
	From int // the first argument that it prints
}

// Printers are these functions by package and name, a method's with its type ("log.Logger.Printf"). docs/graphql.md lists the packages.
var Printers = func() map[string]Printer {
	out := map[string]Printer{}
	add := func(how Printing, from int, format string, names ...string) {
		for _, n := range names {
			out[strings.ReplaceAll(format, "*", n)] = Printer{how, from}
		}
	}
	add(PrintsAsFmt, 0, "fmt.*", "Print", "Println", "Printf", "Sprint", "Sprintln", "Sprintf", "Errorf")
	add(PrintsAsFmt, 1, "fmt.*", "Fprint", "Fprintln", "Fprintf", "Append", "Appendln", "Appendf")
	for _, of := range []string{"log.*", "log.Logger.*"} {
		add(PrintsAsFmt, 0, of, "Print", "Println", "Printf", "Fatal", "Fatalln", "Fatalf", "Panic", "Panicln", "Panicf")
	}
	for _, of := range []string{"log/slog.*", "log/slog.Logger.*"} {
		add(PrintsAsSlog, 0, of, "Debug", "Info", "Warn", "Error", "With")
		add(PrintsAsSlog, 1, of, "DebugContext", "InfoContext", "WarnContext", "ErrorContext", "Log", "LogAttrs")
	}
	add(PrintsAsJSON, 0, "encoding/json.*", "Marshal", "MarshalIndent", "Encoder.Encode")
	for _, of := range []string{"text/template.Template.*", "html/template.Template.*"} {
		add(PrintsAsTemplate, 1, of, "Execute", "ExecuteTemplate")
	}
	return out
}()
