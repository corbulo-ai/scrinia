package buildstep

import (
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/settingedit"
)

// Besides is what a command does that is told of a program's own commands, beside what it does to the files (Effects).
type Besides struct {
	Chain     bool // it opens a chain of contracts or talks to one
	Container bool // it builds an image, or starts or enters a container
	Setting   bool // it changes a file of settings
	Unread    bool // it is not known what program it runs
}

// Hands reports that of the effects one runs something else, whose own effects count (Effect.Words, Effect.Run). A command of a build that hands
// nothing on is kept for what it does besides alone: its effects on the files stand beside it.
func Hands(effects []Effect) bool {
	return slices.ContainsFunc(effects, func(x Effect) bool { return x.Words != nil || x.Run != nil })
}

// BesidesOf is that of command l, by rules. Of one that runs something else (Effect.Words) it is not told: that does it.
func BesidesOf(rules []catalog.CommandRule, l *Command) Besides {
	if len(l.Words) == 0 {
		return Besides{Unread: len(l.Into)+len(l.Sets) == 0}
	}
	if !l.Words[0].Exact {
		return Besides{Unread: true}
	}
	_, chain := catalog.ReadChain(rules, l.Words)
	call, container := catalog.ReadContainer(rules, l.Words)
	edit, edits := catalog.ReadEdit(rules, l.Words)
	into := edit.Into.Text
	if into == "" && l.Prints > 0 {
		into = l.Into[l.Prints-1].Text
	}
	form := func(name string) bool { return settingedit.FormOf(name) != settingedit.FormInvalid }
	return Besides{Chain: chain, Container: container && call.Tells(),
		Setting: edits && into != "" && (form(into) || form(edit.File.Text) || edit.Read && strings.ContainsRune(path.Base(into), '$'))}
}
