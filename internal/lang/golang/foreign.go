package golang

import (
	"path"
	"regexp"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// asmSymbol is a symbol an assembly file defines in its own package: TEXT ·name(SB) (a middle dot, or the ASCII
// form "".name is not written in Go assembly since the middle dot replaced it).
var asmSymbol = regexp.MustCompile(`(?m)^TEXT\s+·([A-Za-z_][A-Za-z0-9_]*)\(SB\)`)

// asmName is a name of its own package an assembly file uses anywhere, a variable's too: ·name(SB), ·name+8(SB). A name
// of another package has that package's path before the dot.
var asmName = regexp.MustCompile(`(?:^|[^\pL\pN_\)\]∕.%])·([\pL_][\pL\pN_]*)`)

// foreignFiles are the assembly files the go command builds into unit u's package: the .s files of its directory,
// in path order. They are scanned for the symbols they define, never translated.
func (p *plan) foreignFiles(u *unit) []int {
	var out []int
	for i, f := range p.files {
		if f.Role == lang.RoleForeign && path.Ext(f.Path) == ".s" && path.Dir(f.Path) == u.dir {
			out = append(out, i)
		}
	}
	sort.Slice(out, func(a, b int) bool { return p.files[out[a]].Path < p.files[out[b]].Path })
	return out
}

// foreignSymbols are the symbols the unit's assembly files define, each with the first file (in path order)
// defining it, and the names of the package they use (asmName).
func (p *plan) foreignSymbols(u *unit, src lang.Source) (out map[string]string, named map[string]bool, err error) {
	out, named = map[string]string{}, map[string]bool{}
	for _, fi := range p.foreignFiles(u) {
		b, err := src.Read(p.files[fi].Path)
		if err != nil {
			return nil, nil, &run.ToolError{Err: err}
		}
		for _, m := range asmSymbol.FindAllSubmatch(b, -1) {
			if _, seen := out[string(m[1])]; !seen {
				out[string(m[1])] = p.files[fi].Path
			}
		}
		for _, m := range asmName.FindAllSubmatch(b, -1) {
			named[string(m[1])] = true
		}
	}
	return out, named, nil
}
