package rust

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// cratePrefix starts the identifier $crate becomes for another crate (its identity in hex follows): the resolver
// reads it as that crate's root.
const cratePrefix = "__rsx_crate_"

// crateToken is the identifier $crate becomes in an expansion of a macro of crate def, expanded in crate unit.
func crateToken(def, unit string) string {
	if def == unit {
		return "crate"
	}
	return cratePrefix + hex.EncodeToString([]byte(def))
}

// crateOfToken decodes a $crate identifier of another crate.
func crateOfToken(s string) (string, bool) {
	h, ok := strings.CutPrefix(s, cratePrefix)
	if !ok {
		return "", false
	}
	b, err := hex.DecodeString(h)
	return string(b), err == nil
}

// scopedDef is a definition with its textual position (seq) and scope (the module whose descendants see it).
type scopedDef struct {
	def   *macroDef
	seq   int
	scope string
	cond  *cond
}

// macEnv is the macros a unit's walk sees.
type macEnv struct {
	unit     string
	defs     map[string][]*scopedDef // textual scope, by name, in seq order
	exported map[string]*macroDef    // the crate's #[macro_export] macros (its root's path-based scope)
	crates   map[string]*surface     // other crates' surfaces (their exported macros), by identity
	prelude  map[string]string       // extern prelude: name → crate identity
	macroUse []string                // crates whose exported macros are in the macro_use prelude (std, core, …)
	// macroUseOther: the crate root has a #[macro_use] extern crate other than std, core and alloc, whose exported
	// macros (derives included) join the macro_use prelude, which precedes the standard library prelude: a bare
	// std-named derive's binding is then not proven std's
	macroUseOther bool
	// macroUseExterns are the crates of the root's #[macro_use] extern crates (by extern name), whose procedural
	// macros of procMacroTable a single-name invocation may name
	macroUseExterns []string
	limit           int // the recursion limit (#![recursion_limit], else the Reference's 128)
	seq             int
	ctxN            uint32
	decl            map[string]map[string]*macroDef // decl_macro items (macro 2.0, the toolchain's own), by module and name
	fails           map[string]int64                // expansion failures by reason, counted
	frag            *fragCache
	// binds are the use leaves and extern crates of a module of the unit (a path through a re-export resolves by
	// them), read from the files walked so far
	binds func(mod string) []useFact
}

// candidate is one definition an invocation may expand by, under the condition it holds.
type macCand struct {
	def  *macroDef
	cond *cond
}

// readMacro reads `macro_rules! name { rules }` from text[start:end].
func readMacro(text []byte, start, end uint32) (*macroDef, error) {
	ts, err := lexTrees(text, start, end)
	if err != nil {
		return nil, err
	}
	if len(ts) < 4 || ts[0].text != "macro_rules" || ts[1].text != "!" || ts[2].kind != tkIdent || ts[3].kind != tkGroup {
		return nil, fmt.Errorf("not a macro_rules! definition")
	}
	rules, err := parseRules(ts[3].kids)
	if err != nil {
		return nil, err
	}
	return &macroDef{name: ts[2].text, rules: rules, text: string(text[start:end])}, nil
}

// readRules reads exported macros stored by name and definition text; their $crate is crate.
func readRules[S any](crate string, names, texts []S, at func(S) string) (map[string]*macroDef, error) {
	out := map[string]*macroDef{}
	for k := range names {
		text := at(texts[k])
		d, err := readMacro([]byte(text), 0, uint32(len(text)))
		if err != nil {
			return nil, fmt.Errorf("exported macro %s of %s: %w", at(names[k]), crate, err)
		}
		d.crate = crate
		out[at(names[k])] = d
	}
	return out, nil
}

// modOfPath is the module a crate-relative path names from module mod (crate::a, self::a, super::a), false for a
// path that starts elsewhere.
func modOfPath(segs []string, mod string) (string, bool) {
	if len(segs) == 0 {
		return "", false
	}
	var base string
	switch segs[0] {
	case "crate", "$crate":
		base = ""
	case "self":
		base = mod
	case "super":
		base = mod
		for len(segs) > 0 && segs[0] == "super" {
			if i := strings.LastIndex(base, "::"); i >= 0 {
				base = base[:i]
			} else {
				base = ""
			}
			segs = segs[1:]
		}
		return modJoin(base, segs...), true
	default:
		return "", false
	}
	return modJoin(base, segs[1:]...), true
}

// declMacroSource is a source that reads the decl_macro items its text blanks (the shape generator's).
type declMacroSource interface {
	declMacros(path string) ([]string, error)
}

// readDeclMacro reads a decl_macro item: `macro name(matcher) { transcriber }` (one rule) or
// `macro name { (m) => { t }, … }`.
func readDeclMacro(text string) (*macroDef, error) {
	ts, err := lexTrees([]byte(text), 0, uint32(len(text)))
	if err != nil {
		return nil, err
	}
	i := 0
	if i < len(ts) && ts[i].text == "pub" {
		i++
		if i < len(ts) && ts[i].kind == tkGroup && ts[i].text == "(" {
			i++
		}
	}
	if i+2 >= len(ts) || ts[i].text != "macro" || ts[i+1].kind != tkIdent {
		return nil, fmt.Errorf("not a decl_macro item")
	}
	d := &macroDef{name: ts[i+1].text, text: text}
	g := ts[i+2]
	switch {
	case g.kind == tkGroup && g.text == "(" && i+3 < len(ts) && ts[i+3].kind == tkGroup:
		m, err := parseMatcher(g.kids, 0)
		if err != nil {
			return nil, err
		}
		t, err := parseTranscriber(ts[i+3].kids)
		if err != nil {
			return nil, err
		}
		d.rules = []macRule{{matcher: m, transcriber: t}}
	case g.kind == tkGroup && g.text == "{":
		if d.rules, err = parseRules(g.kids); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("decl_macro %s: no rules", d.name)
	}
	return d, nil
}

// textual is the definitions of name visible in module mod at position seq: the latest, and when it is conditional
// the earlier ones too, each under its condition and the negation of every later one (a later one shadows it).
func (e *macEnv) textual(name, mod string, seq int) []macCand {
	ds := e.defs[name]
	var out []macCand
	var later []*cond
	for i := len(ds) - 1; i >= 0; i-- {
		d := ds[i]
		within := mod == d.scope || d.scope == "" || strings.HasPrefix(mod, d.scope+"::")
		if d.seq > seq || !within {
			continue
		}
		c := d.cond
		for _, l := range later {
			c = and(c, notCond(l))
		}
		out = append(out, macCand{def: d.def, cond: c})
		if d.cond == nil {
			break
		}
		later = append(later, d.cond)
	}
	return out
}

// resolve finds what an invocation's path names: textual scope, then the macro_use prelude, then path-based (the
// crate's exported macros, a dependency's by its extern name, $crate). uses are the use leaves of its scope.
func (e *macEnv) resolve(path, mod string, seq int, uses []useFact) []macCand {
	segs := strings.Split(path, "::")
	if len(segs) == 1 {
		if c := e.textual(path, mod, seq); len(c) > 0 {
			return c
		}
		if d := e.decl[mod][path]; d != nil { // a decl_macro item of the module (path-scoped, any order)
			return []macCand{{def: d}}
		}
		for _, crate := range e.macroUse {
			if d := e.foreign(crate, path); d != nil {
				return []macCand{{def: d}}
			}
		}
		for _, u := range uses {
			name := u.Alias
			if name == "" && len(u.Path) > 0 {
				name = u.Path[len(u.Path)-1]
			}
			if u.Glob || name != path || len(u.Path) < 2 {
				continue
			}
			if c := e.byPath(u.Path, mod); c != nil {
				return []macCand{{def: c}}
			}
		}
		return nil
	}
	if d := e.byPath(segs, mod); d != nil {
		return []macCand{{def: d}}
	}
	return nil
}

// foreign is crate id's exported macro name, read from its surface.
func (e *macEnv) foreign(id, name string) *macroDef {
	s := e.crates[id]
	if s == nil || s.rules == nil {
		return nil
	}
	d, ok := s.rules[name]
	if !ok {
		return nil
	}
	return d
}

// fail counts an expansion failure by its reason.
func (e *macEnv) fail(reason string) { e.fails[reason]++ }
