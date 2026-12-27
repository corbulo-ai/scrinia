package discover

import (
	"fmt"
	"path"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/scope"
)

// fileScopes maps a scope's kinds to the file scopes a generation stores.
var fileScopes = map[scope.Kind]model.FileScope{
	scope.KindThirdParty: model.FileScopeThirdParty, scope.KindBuildOutput: model.FileScopeBuildOutput,
	scope.KindGenerated: model.FileScopeGenerated, scope.KindTest: model.FileScopeTest,
	scope.KindNotCode: model.FileScopeNotCode, scope.KindTooling: model.FileScopeTooling,
}

var scopeOrigins = map[scope.Origin]model.ScopeOrigin{scope.OriginDetection: model.ScopeOriginDetection,
	scope.OriginDefault: model.ScopeOriginDefault, scope.OriginDerived: model.ScopeOriginDerived}

var scopeRefusals = map[scope.Refusal]model.ScopeRefusal{
	scope.RefusedFirstPartyDirectory: model.ScopeRefusalFirstPartyDirectory,
	scope.RefusedComponentRoot:       model.ScopeRefusalComponentRoot,
}

// workflowsRule states what readInAnyScope does; it is part of the unit's key (Listing.Key).
const workflowsRule = "a workflow of GitHub Actions is read whatever the scope says of the tree it is in"

// readInAnyScope reports a file that is read whatever the run's scope says of its tree: a workflow of the repository, which are the YAML
// files in .github/workflows of the checkout's root, and no directory below it, as GitHub reads them. A scope leaves .github/ out because
// there is no code in it to analyse. What a workflow states is of the code all the same: which programs, tests and scripts of the
// repository run, with which settings, rights and secrets. The file keeps what the scope says of it (Row.Scope), and is configuration:
// no unit of code, and no source of a finding.
func readInAnyScope(row *Row) bool {
	ext := path.Ext(row.Path)
	return row.Class == model.CodeClassConfig && path.Dir(row.Path) == ".github/workflows" && (ext == ".yml" || ext == ".yaml")
}

// applyScope records on a row what the run's scope says of its file and applies it: third-party code, build output
// and what is not code are withheld from the languages (the file stays a row with its class, size and digest);
// generated, test and tooling trees are the repository's code with that class. A file its language's own tools
// ignore, or one that could not be read, keeps that reason; a manifest keeps its class. A default that goes by a
// name anyone may choose states nothing of a file whose header carries no generator's mark (header,
// scope.NamesGenerated): the file is in no excluded tree and keeps its language's class. A third-party file its
// language reads only where another file includes it (lang.Included: a header) stays readable, classed Vendored: the
// repository's files that include it are not valid without it. A workflow of the repository is read in any scope (readInAnyScope).
func applyScope(row *Row, claimer lang.Claimer, sc *scope.Matcher, header bool) error {
	if sc == nil {
		return nil
	}
	d, ok := sc.DecideFile(row.Path, header)
	if !ok {
		row.Scope = model.FileScopeNone
		return nil
	}
	entry, err := model.U32(d.Entry, "scope entries")
	if err != nil {
		return err
	}
	row.Scope, row.ScopeEntry = fileScopes[d.Kind], entry
	if readInAnyScope(row) {
		return nil
	}
	source := row.Role == lang.RoleSource || row.Role == lang.RoleForeign
	switch row.Scope {
	case model.FileScopeThirdParty:
		if row.Class != model.CodeClassInvalid { // a file no language classed has no class
			row.Class = model.CodeClassVendored
		}
		inc, includes := claimer.(lang.Included)
		readWhereIncluded := includes && inc.IncludedOnly(row.Path)
		if row.Skip == SkipNone && !readWhereIncluded {
			row.Skip = model.SkipScopeThirdParty
		}
	case model.FileScopeBuildOutput:
		if row.Skip == SkipNone {
			row.Skip = model.SkipScopeBuildOutput
		}
	case model.FileScopeNotCode:
		if row.Skip == SkipNone {
			row.Skip = model.SkipScopeNotCode
		}
	case model.FileScopeGenerated:
		if source {
			row.Class = model.CodeClassGenerated
		}
	case model.FileScopeTest:
		if source {
			row.Class = model.CodeClassTest
		}
	case model.FileScopeTooling:
		if source {
			row.Class = model.CodeClassTooling
		}
	case model.FileScopeInvalid, model.FileScopeNone:
	}
	return nil
}

// scopeOf is the run's scope as the census and the generation store it: its digest and every entry in canonical
// order, each with whether the guard refused it.
func scopeOf(sc *scope.Matcher) store.Scope {
	if sc == nil {
		return store.Scope{}
	}
	out := store.Scope{Digest: sc.Digest()}
	refused := map[scope.Listed]scope.Refusal{}
	for _, r := range sc.NotHonored() {
		refused[r.Entry] = r.Why
	}
	for _, e := range sc.Entries() {
		se := store.ScopeEntry{Repository: e.Repository, Pattern: e.Pattern, Component: e.Component, Kind: fileScopes[e.Kind],
			Origin: scopeOrigins[e.Origin], Refused: model.ScopeRefusalNone}
		if why, ok := refused[e]; ok {
			se.Refused = scopeRefusals[why]
		}
		out.Entries = append(out.Entries, se)
	}
	return out
}

// scopeCoverage counts the census by the run's scope for the run report: the scope's identity, files and bytes per
// kind, and per entry what it decided (an entry that decided nothing, or that the guard refused, is listed too).
func (c *Census) scopeCoverage() []Count {
	if c.Scope.Digest == (model.Hash{}) {
		return []Count{{Label: "scope: none given (every file is read by its language's own rules)", N: 0}}
	}
	origins := map[model.ScopeOrigin]int{}
	for _, e := range c.Scope.Entries {
		origins[e.Origin]++
	}
	out := []Count{{Label: fmt.Sprintf("scope %x: entries (%d from detection, %d default, %d derived from stored patterns)",
		c.Scope.Digest[:6], origins[model.ScopeOriginDetection], origins[model.ScopeOriginDefault], origins[model.ScopeOriginDerived]),
		N: int64(len(c.Scope.Entries))}}
	files, bytes := map[model.FileScope]int64{}, map[model.FileScope]int64{}
	entryFiles, entryBytes := make([]int64, len(c.Scope.Entries)), make([]int64, len(c.Scope.Entries))
	for _, r := range c.Rows {
		files[r.Scope]++
		bytes[r.Scope] += r.Size
		if int(r.ScopeEntry) < len(entryFiles) {
			entryFiles[r.ScopeEntry]++
			entryBytes[r.ScopeEntry] += r.Size
		}
	}
	for _, k := range model.FileScopeValues() {
		if files[k] > 0 {
			out = append(out, Count{Label: "files, scope " + k.String(), N: files[k]}, Count{Label: "bytes, scope " + k.String(), N: bytes[k]})
		}
	}
	for i, e := range c.Scope.Entries {
		name := e.Pattern
		if e.Repository != "" {
			name = e.Repository + ": " + name
		}
		what := fmt.Sprintf("scope entry %s (%s, %s)", name, e.Kind, e.Origin)
		switch e.Refused {
		case model.ScopeRefusalFirstPartyDirectory:
			out = append(out, Count{Label: what + " not honored: a first-party source directory name", N: 0})
			continue
		case model.ScopeRefusalComponentRoot:
			out = append(out, Count{Label: what + " not honored: it would exclude a component's root", N: 0})
			continue
		case model.ScopeRefusalInvalid, model.ScopeRefusalNone:
		}
		out = append(out, Count{Label: what + ": files", N: entryFiles[i]}, Count{Label: what + ": bytes", N: entryBytes[i]})
	}
	return out
}
