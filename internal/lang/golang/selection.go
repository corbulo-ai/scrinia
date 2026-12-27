package golang

import (
	"fmt"
	"strings"

	modver "golang.org/x/mod/module"
)

// selection is the code a build of a repository module uses for module Path at the version its requirements select
// (Required): module version Src@SrcVersion — Path@Required unless a replace directive names another module version
// — or, when a replace names a directory instead (Dir, as the directive writes it), that directory's code. Conflict
// names the replace lines that disagree when two modules of a workspace replace Path differently and go.work does not
// choose (the go command refuses the build).
type selection struct {
	Path, Required, Src, SrcVersion, Dir string
	InCheckout                           bool // Dir is a directory of the checkout
	Conflict                             []string
}

// selects is the code m's build uses for module mod at its selected version ver, as the go command applies replace
// directives: go.work's lines override the go.mod files'; in a workspace every used module's go.mod lines apply (two
// that disagree, unless go.work chooses, are a conflict), else m's own. Of the lines of one level, a line for version
// ver comes before a line for every version.
func (m *module) selects(mod, ver string) selection {
	s := selection{Path: mod, Required: ver, Src: mod, SrcVersion: ver}
	levels := [][]modReplace{m.Repls}
	if w := m.Workspace; w != nil && len(w.mods) > 0 {
		var repls []modReplace
		for _, wm := range w.mods {
			repls = append(repls, wm.Repls...)
		}
		levels = [][]modReplace{w.Repls, repls}
	}
	for _, repls := range levels {
		r, conflict, ok := replacing(repls, mod, ver)
		if !ok {
			continue
		}
		if len(conflict) > 0 {
			s.Conflict = conflict
		}
		if r.NewVersion == "" {
			s.Src, s.SrcVersion, s.Dir = "", "", r.New
			_, s.InCheckout = local(r.From, r.New)
		} else {
			s.Src, s.SrcVersion = r.New, r.NewVersion
		}
		return s
	}
	return s
}

// atCommit reports whether the selection's code is module mod at commit: a pseudo-version of mod whose revision
// (the 12-hex-digit commit prefix the go command writes) starts the commit.
func (s selection) atCommit(mod, commit string) bool {
	if s.Dir != "" || len(s.Conflict) > 0 || s.Src != mod || !modver.IsPseudoVersion(s.SrcVersion) {
		return false
	}
	rev, err := modver.PseudoVersionRev(s.SrcVersion)
	return err == nil && rev != "" && strings.HasPrefix(commit, rev)
}

// text names the selection's code as go.mod and go.work state it.
func (s selection) text() string {
	src := s.Src + "@" + s.SrcVersion
	if s.Dir != "" {
		src = s.Dir
	}
	if s.Src == s.Path && s.SrcVersion == s.Required {
		return src
	}
	return s.Path + "@" + s.Required + " (replaced by " + src + ")"
}

// repository is the repository module whose build m's code is part of: m, or for a held library's module the
// repository module importing it.
func (m *module) repository() *module {
	if m.importer != nil {
		return m.importer
	}
	return m
}

// replacing is the replace line of repls applying to mod at ver: one for version ver, else one for every version.
// conflict lists the lines when two of that kind name different replacements.
func replacing(repls []modReplace, mod, ver string) (r modReplace, conflict []string, ok bool) {
	for _, exact := range []bool{true, false} {
		var found []modReplace
		for _, x := range repls {
			if x.Old == mod && (exact && x.OldVersion == ver || !exact && x.OldVersion == "") {
				found = append(found, x)
			}
		}
		if len(found) == 0 {
			continue
		}
		for _, x := range found[1:] {
			if x.New != found[0].New || x.NewVersion != found[0].NewVersion {
				for _, y := range found {
					conflict = append(conflict, strings.TrimSpace(fmt.Sprintf("replace %s %s => %s %s", y.Old, y.OldVersion, y.New, y.NewVersion)))
				}
				break
			}
		}
		return found[0], conflict, true
	}
	return modReplace{}, nil, false
}
