package memgraph

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// unreadFiles are the code files of the repository that the index found and has nothing of: one that could not be read (its bytes, or a link
// that leads out of the checkout), and one that its language took and put in no package (a Go file whose bytes are no text, a Rust file that
// no target names). What is declared there is in no list, so a list of the program's functions, types or calls is not complete beside one. A
// file that a rule leaves out is none of them (leftOut).
func (gr *Graph) unreadFiles() []unitAbsence {
	t := &gr.g.Manifest.Files
	var out []unitAbsence
	for r := range t.Path {
		if t.Lang[r] == 0 || gr.langFormat[t.Lang[r]] {
			continue
		}
		path := t.Strings.At(t.Path[r])
		a := unitAbsence{node: gr.fileBase + uint32(r), reason: model.ReasonConfiguration}
		switch {
		case t.Skip[r] == model.SkipUnreadable: // the program may well run it: what it calls is missing too
			a.bodies, a.detail = true, path+" could not be read, or is not in UTF-8: what is declared and called there is not known"
		case t.Skip[r] == model.SkipSymlink:
			a.bodies, a.detail = true, path+" is a link that leads out of the checkout, and is not read: what is declared and called there is not known"
		case t.Skip[r] == model.SkipIndexed && t.Unit[r] == model.NoIndex && t.Size[r] > 0 && ownCode(t.Class[r]):
			a.detail = path + " is in no package or program that is built, or is no text of its language: what is declared there is not known"
		default:
			continue
		}
		out = append(out, a)
	}
	return out
}

// ownCode reports whether c is code of the repository's own.
func ownCode(c model.CodeClass) bool {
	return c == model.CodeClassSource || c == model.CodeClassTest || c == model.CodeClassTooling || c == model.CodeClassGenerated
}

// leftOut are why a file that is there is not read by a rule: it is no part of what is asked of the repository as a whole.
var leftOut = map[model.FileSkip]string{
	model.SkipIgnoredByTool: "its language's own build leaves it out", model.SkipMinified: "minified or bundled",
	model.SkipNoLanguage: "in no language that is read", model.SkipNotLanguageContent: "its content is none of the language its name says",
	model.SkipSymlink: "a link, which is not followed", model.SkipNotRegular: "no regular file", model.SkipVCSMetadata: "version control's own files",
}

// leftOutBreak is the break of a find narrowed to a place where files are and none of them is read, by a rule (leftOut): the answer is empty,
// and not because the code there has nothing of it. A place with one file that is read has none: what lies beside it is no part of the program.
func (gr *Graph) leftOutBreak(here func(row uint32) bool) (ResBreak, bool) {
	t := &gr.g.Manifest.Files
	first, n := uint32(0), map[model.FileSkip]int{}
	for r := range t.Path {
		if !here(uint32(r)) {
			continue
		}
		if leftOut[t.Skip[r]] == "" {
			return ResBreak{}, false
		}
		if len(n) == 0 {
			first = gr.fileBase + uint32(r)
		}
		n[t.Skip[r]]++
	}
	if len(n) == 0 {
		return ResBreak{}, false
	}
	var why []string
	for _, s := range slices.Sorted(maps.Keys(n)) {
		why = append(why, fmt.Sprintf("%d file%s: %s", n[s], plural(n[s]), leftOut[s]))
	}
	return ResBreak{At: first, Kind: "absent", Reason: model.ReasonScopeNotRead, Paths: 1, Far: first, NoneStored: true,
		Detail: "nothing here is read (" + strings.Join(why, "; ") + "): files(in:) { rows { path skip } } says it of each"}, true
}
