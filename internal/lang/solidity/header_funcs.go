package solidity

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// funcKind is what a callable declaration is.
type funcKind uint8

const (
	fnFunction    funcKind = iota + 1 // a function (free, of a library, of a contract or interface)
	fnModifier                        // a modifier
	fnConstructor                     // a constructor (a function named like its contract before 0.5)
	fnReceive                         // receive()
	fnFallback                        // fallback(), or an unnamed function before 0.6
)

// sigFact is one parameter or result as written: its type (canonical), data location and name ("" for none).
type sigFact struct{ Type, Loc, Name string }

// funcFact is one callable declared at top level (Owner "") or in a contract, interface or library: what body
// translation needs to resolve a call by name and type its result.
type funcFact struct {
	Owner, Name     string
	Kind            funcKind
	Vis             string // as written ("" when none)
	Virtual         bool
	Body            bool
	Params, Results []sigFact
	Line            uint32 // the declaration's 1-based line
}

// funcFact records a callable's signature as written.
func (w *walker) funcFact(n treesitter.Node, owner string) {
	f := funcFact{Owner: owner, Kind: fnFunction, Line: w.line(n.Start())}
	if nm, ok := n.Field(w.f.name); ok {
		f.Name = w.text(nm)
	}
	switch w.kind(n) {
	case "modifier_definition":
		f.Kind = fnModifier
	case "constructor_definition":
		f.Kind, f.Name = fnConstructor, "constructor"
	case "fallback_receive_definition":
		f.Kind, f.Name = fnFallback, "fallback"
		if w.hasToken(n, "receive") {
			f.Kind, f.Name = fnReceive, "receive"
		}
	case "function_definition":
		if owner != "" && f.Name == owner {
			f.Kind, f.Name = fnConstructor, "constructor" // the pre-0.5 constructor (a library has none: solc refuses it)
		}
	}
	_, f.Body = n.Field(w.f.body)
	item := func(p treesitter.Node) sigFact {
		var s sigFact
		if nm, ok := p.Field(w.f.name); ok {
			s.Name = w.text(nm)
		}
		if tn, ok := p.Field(w.f.typ); ok {
			if t, err := w.typeOf(tn); err == nil {
				s.Type = t.canonical()
			} else {
				w.unread(p, err)
			}
		}
		for j := range p.ChildCount() {
			if c, _ := p.Child(j); !c.IsNamed() && locations[w.kind(c)] != 0 {
				s.Loc = w.kind(c)
			}
		}
		return s
	}
	for i := range n.NamedChildCount() {
		c, _ := n.NamedChild(i)
		switch w.kind(c) {
		case "parameter":
			f.Params = append(f.Params, item(c))
		case "virtual":
			f.Virtual = true
		case "visibility":
			f.Vis = strings.TrimSpace(w.text(c))
		case "return_type_definition":
			for j := range c.NamedChildCount() {
				if r, _ := c.NamedChild(j); w.kind(r) == "parameter" {
					f.Results = append(f.Results, item(r))
				}
			}
		}
	}
	if f.Kind == fnFunction && f.Name == "" {
		f.Kind, f.Name = fnFallback, "fallback" // the pre-0.6 fallback: an unnamed function
	}
	w.h.Funcs = append(w.h.Funcs, f)
}

// funcsOf are the callables owner declares in file (owner "": the free functions), by name.
func (p *plan) funcsOf(file int, owner, name string) []*funcFact {
	x := p.indexOf(file)
	if x == nil {
		return nil
	}
	var out []*funcFact
	for _, i := range x.funcs[[2]string{owner, name}] {
		p.headerReads.Add(1)
		out = append(out, &p.headers[file].Funcs[i])
	}
	return out
}

// constOf is the file-level constant name declares in file.
func (p *plan) constOf(file int, name string) *varFact {
	h := p.headers[file]
	if h == nil {
		return nil
	}
	for i := range h.Consts {
		if h.Consts[i].Name == name {
			return &h.Consts[i]
		}
	}
	return nil
}

// sigText is a signature fact's text for the header's string table: type, location and name, NUL-separated.
func sigText(s sigFact) string { return s.Type + "\x00" + s.Loc + "\x00" + s.Name }

// sigOf reads sigText back.
func sigOf(text string) sigFact {
	parts := strings.SplitN(text, "\x00", 3)
	for len(parts) < 3 {
		parts = append(parts, "")
	}
	return sigFact{Type: parts[0], Loc: parts[1], Name: parts[2]}
}
