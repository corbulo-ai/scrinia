package main

import (
	"cmp"
	"fmt"
	"io"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"
)

// printed says whether the command only prints rules that the program has, for which no generation is read: "rules" lists
// them, "rule <number>" is one of them.
func printed(command string) bool { return ofRules(command) }

// wholeRule is a rule as -json gives it alone: with its document, which the list leaves out.
type wholeRule struct {
	verification.RuleFile
	Document string `json:"document"`
}

// ruleLine is a rule on a line: its number, what answers it (of one that is built in, the command that runs it), what it needs before it
// can run, its category and its text.
func ruleLine(r verification.MapRule) string {
	by := string(r.Kind)
	if r.Kind == verification.BuiltIn {
		by += " (" + proveCommand + " " + strings.Join(r.Targets, " or ") + ")"
	}
	if needs := r.Needs(); len(needs) > 0 {
		by += ", needs " + strings.Join(needs, " and ")
	}
	return fmt.Sprintf("%d %s [%s]: %s\n", r.Number, by, cmp.Or(r.Category, "no target"), r.Text)
}

func printRules(o options, command string, to io.Writer) int {
	write := func(of any, text string) int {
		if err := writeAs(o, to, of, text); err != nil {
			program.Tell("writing it:", err)
			return readcmd.ExitFault
		}
		return readcmd.ExitAnswered
	}
	if command != allRules {
		all, err := verification.RuleFiles()
		if err != nil {
			program.Tell(err)
			return readcmd.ExitFault
		}
		r, err := ruleNamed(all, command)
		if err != nil {
			program.Tell(err)
			return readcmd.ExitRefused
		}
		if r, err = withNames(r, o.names); err != nil {
			program.Tell(err)
			return readcmd.ExitRefused
		}
		return write(wholeRule{r, r.Document}, r.Document)
	}
	all, err := verification.MapRules()
	if err != nil {
		program.Tell(err)
		return readcmd.ExitFault
	}
	for _, r := range all {
		if o.ready && len(r.Needs()) > 0 {
			continue
		}
		if code := write(r, ruleLine(r)); code != readcmd.ExitAnswered {
			return code
		}
	}
	return readcmd.ExitAnswered
}
