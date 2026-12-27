// Package shellscript is the format of shell scripts: which shell each is for, and its commands as written, without what no
// index may hold. What a command starts is read where a program runs the script (internal/link).
package shellscript

import (
	"bytes"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// ID is the format's identity.
const ID model.LanguageID = 72

// Format is the shell script format.
type Format struct {
	lang.FormatBase
	options withheld.Options
}

// New returns the format. The values of options are not stored; as they decide what is, they are part of the format's version.
func New(options withheld.Options) (*Format, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return nil, err
	}
	return &Format{lang.NewFormatBase(ID, "shellscript", codeversion.Salted(code, fmt.Sprintf("%+v", options))), options}, nil
}

// shells are the shells whose scripts are read; a file's ending may name one, or none of them (.sh).
var shells = []string{"sh", "bash", "dash", "ash"}

// Claims reports a file whose ending is a shell's, and one whose name has none: its first line says what it is (Classify).
func (*Format) Claims(p string) bool {
	base := path.Base(p)
	return !strings.Contains(base, ".") || slices.Contains(shells, strings.TrimPrefix(path.Ext(base), "."))
}

// ClaimsByContent reports a name with no ending: LICENSE is as likely as a script.
func (*Format) ClaimsByContent(p string) bool { return !strings.Contains(path.Base(p), ".") }

// Classify gives up a file that is none of the format's: one for another program by its first line, one with no ending and no such
// line, and one that is no text.
func (f *Format) Classify(p string, content []byte, t lang.Tree) (lang.Classification, error) {
	c, err := f.FormatBase.Classify(p, content, t)
	if err != nil {
		return c, err
	}
	shell, said := shellOf(content)
	if said && shell == "" || !said && path.Ext(p) == "" || bytes.IndexByte(content, 0) >= 0 {
		c.Ignored = lang.IgnoredNotLanguage
	}
	return c, nil
}

// shellOf is the shell the first line names (#!/usr/bin/env bash) with the options it gives it (sh -e), "" for another program; said is
// false where the first line names none.
func shellOf(content []byte) (shell string, said bool) {
	line, _, _ := strings.Cut(string(content[:min(len(content), longestFirst)]), "\n")
	line, said = strings.CutPrefix(line, "#!")
	words := strings.Fields(line)
	if len(words) > 1 && path.Base(words[0]) == "env" {
		words = words[1:]
		for len(words) > 0 && (strings.HasPrefix(words[0], "-") || strings.Contains(words[0], "=")) { // env's own
			words = words[1:]
		}
	}
	if len(words) == 0 {
		return "", said
	}
	if name := path.Base(words[0]); slices.Contains(shells, name) {
		return strings.Join(append([]string{name}, words[1:]...), " "), said
	}
	return "", said
}

// longestFirst is how much of a first line is looked at: what the kernel reads of it (BINPRM_BUF_SIZE).
const longestFirst = 256

// Read reads the script: a map of shell (what its first line names, none where it names none) and commands, each a scalar with
// the text of one complete command (cut.go). From a command on that cannot be read the script is skipped, as a shell runs
// nothing from there on.
func (f *Format) Read(_ lang.File, content []byte) (*lang.DataFile, error) {
	text := string(content)
	read, unread := shellline.Parse(text)
	all := model.Site{End: uint32(len(text))}
	commands := &lang.DataNode{Kind: lang.DataList, Key: "commands", Site: all}
	for _, c := range read {
		commands.Members = append(commands.Members, &lang.DataNode{Kind: lang.DataScalar, Text: stored(text, c, f.options), Site: model.Site{Start: uint32(c.I), End: uint32(c.J)}})
	}
	root := &lang.DataNode{Kind: lang.DataMap, Site: all, Members: []*lang.DataNode{commands}}
	if shell, _ := shellOf(content); shell != "" {
		root.Members = append(root.Members, &lang.DataNode{Kind: lang.DataScalar, Key: "shell", Text: shell, Site: model.Site{End: uint32(bytes.IndexByte(append(content[:len(content):len(content)], '\n'), '\n'))}})
	}
	out := &lang.DataFile{Docs: []lang.DataDoc{{Root: root, Site: all}}}
	if unread >= 0 {
		out.Skipped = []model.Site{{Start: uint32(unread), End: uint32(len(text))}}
	}
	return out, nil
}
