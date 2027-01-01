package tlc

import (
	"strings"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/verification/component"
)

func TestAsk_refuses(t *testing.T) {
	good := Engine{Machine: "machine", Jar: "jar", Time: time.Second, Memory: 1 << 30}
	for name, ask := range map[string]func() (Engine, *component.Question){
		"no program": func() (Engine, *component.Question) { e := good; e.Machine = ""; return e, &component.Question{} },
		"too little": func() (Engine, *component.Question) { e := good; e.Memory = beside; return e, &component.Question{} },
		"no such step": func() (Engine, *component.Question) {
			return good, &component.Question{Functions: []component.Procedure{{Steps: []component.Step{{Do: component.Take, Lock: 1, Of: component.Name{"self"}, To: []int{7}}}}}}
		},
		"no such function": func() (Engine, *component.Question) {
			return good, &component.Question{Functions: []component.Procedure{{Steps: []component.Step{{Do: component.Call, Runs: []component.Run{{Function: 3, Of: component.Name{"self"}}}, To: []int{0}, Raise: []int{0}}}}}}
		},
		"nothing that follows": func() (Engine, *component.Question) {
			return good, &component.Question{Functions: []component.Procedure{{Steps: []component.Step{{Do: component.Pass}}}}}
		},
		"no beginning": func() (Engine, *component.Question) {
			return good, &component.Question{Functions: aFunction, Cases: []component.Case{{Actors: 1, Objects: 1, States: 1, Locks: []int{1}}}}
		},
	} {
		if e, q := ask(); true {
			if _, err := e.Ask(t.Context(), q); err == nil {
				t.Errorf("%s: no error", name)
			}
		}
	}
}

var aFunction = []component.Procedure{{Function: "f", Steps: []component.Step{{Do: component.Take, Lock: 1, Of: component.Name{"self"}, To: []int{1}}, {Do: component.End}}}}

func TestRead(t *testing.T) {
	const circle, none, undecided = "circle", "none", "undecided"
	msg := func(code, text string) string {
		return "@!@!@STARTMSG " + code + " @!@!@\n" + text + "\n@!@!@ENDMSG " + strings.Split(code, ":")[0] + " @!@!@\n"
	}
	done := msg("2193:0", "Model checking completed.")
	for name, c := range map[string]struct {
		output string
		late   bool
		want   string // "": an error
	}{
		"done":                      {done, false, none},
		"nothing":                   {"", false, ""},
		"nothing in time":           {"", true, undecided},
		"an error":                  {msg("1000:1", "out of memory") + done, false, ""},
		"an error when it is late":  {msg("1000:1", "wrong"), true, ""},
		"not all looked at":         {`<<"not all", 1, 2>>` + "\n" + done, false, undecided},
		"a state that says nothing": {msg("2110:1", "violated") + msg("2217:4", "/\\ case = 1") + done, false, ""},
		"a way of no case":          {msg("2110:1", "violated") + msg("2217:4", "/\\ said = <<4, 0, <<<<>>>>, <<<<0>>>>, <<<<>>>>>>\n/\\ case = 4") + done, false, ""},
		"a way":                     {msg("2110:1", "violated") + msg("2217:4", "/\\ said = <<1, 0, <<<<<<1, 1>>>>>>, <<<<1>>>>, <<<<<<1, 1, 1>>>>>>>>\n/\\ case = 1") + done, false, circle},
	} {
		got, err := readAnswers(c.output, &component.Question{Functions: aFunction, Cases: []component.Case{{Known: true, Begins: []int{0}, Actors: 2, Objects: 2, States: 1, Locks: []int{1}}}}, c.late, "late")
		if c.want == "" {
			if err == nil {
				t.Errorf("%s: got %+v, want an error", name, got)
			}
			continue
		}
		says := none
		if err == nil && len(got.Cases[0].Circles) > 0 {
			says = circle
		} else if err == nil && got.Cases[0].Cut != "" {
			says = undecided
		}
		if err != nil || says != c.want {
			t.Errorf("%s: got %+v, %v, want %s", name, got, err, c.want)
		}
	}
}

func TestQuoted_twoTextsStayTwo(t *testing.T) {
	texts := []string{`a"b`, `a\b`, "a%b", "a%22;b", "a\nb", "aéb"}
	seen := map[string]bool{}
	for _, s := range texts {
		q := quoted(s)
		if strings.ContainsAny(q[1:len(q)-1], "\"\\\n") || seen[q] {
			t.Errorf("%q is printed as %s", s, q)
		}
		seen[q] = true
	}
}
