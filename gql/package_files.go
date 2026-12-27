package gql

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// packageScripts answers the scripts the packages under a path name for their package manager to run, those named so.
func (e *Engine) packageScripts(ctx context.Context, a map[string]any) (any, error) {
	files, err := e.rn.rd.PackageFiles(ctx, query.ManagerFiles{}) // the scripts alone
	if err != nil {
		return nil, fmt.Errorf("gql: the scripts of the packages: %w", err)
	}
	in, named := strArg(a, "in"), strArg(a, "named")
	var rows []query.PackageScript
	for _, s := range files.Scripts {
		if strings.HasPrefix(s.Path, in) && (named == "" || s.Name == named) {
			rows = append(rows, s)
		}
	}
	gaps, err := e.unreadManifests(ctx, in, "names as scripts")
	if err != nil {
		return nil, err
	}
	if files.ScriptsUnread != "" {
		gaps = append(gaps, notRecorded(files.ScriptsUnread))
	}
	return pagedList("PackageScriptList", rows, gaps, func(s query.PackageScript) *obj {
		o := newObj("PackageScript")
		o.vals["module"], o.vals["name"], o.vals["text"], o.vals["place"] = nilIfEmpty(s.Module), s.Name, e.withoutKeys(s.Text), fmt.Sprintf("%s:%d", s.Path, s.Line)
		return o
	}), nil
}

// managerSettings answers which settings the files of package managers under a path state, by name and place. Their values are not in what the
// reader hands over (query.ManagerSetting): such a file holds credentials.
func (e *Engine) managerSettings(ctx context.Context, a map[string]any) (any, error) {
	if e.cfg.CallRoles == nil || len(e.cfg.CallRoles.managers.Files) == 0 {
		return nil, errNoCallRoles
	}
	files, err := e.rn.rd.PackageFiles(ctx, e.cfg.CallRoles.managers)
	if err != nil {
		return nil, fmt.Errorf("gql: the settings of the package managers: %w", err)
	}
	in := strArg(a, "in")
	var rows []query.ManagerSetting
	for _, s := range files.Settings {
		if strings.HasPrefix(s.Path, in) {
			rows = append(rows, s)
		}
	}
	gaps := []*obj{}
	for _, u := range files.Unread {
		if at := slices.DeleteFunc(slices.Clone(u.Paths), func(p string) bool { return !strings.HasPrefix(p, in) }); len(at) > 0 {
			gaps = append(gaps, notRecorded("the generation does not record of a "+path.Base(at[0])+" "+u.Kinds+": "+someOf(at)))
		}
	}
	for _, p := range files.Partly {
		if strings.HasPrefix(p, in) {
			gaps = append(gaps, buildGap("NotBuilt", p+":0", "what else "+p+" sets: the index does not say that it was read to its end"))
		}
	}
	return pagedList("ManagerSettingList", rows, gaps, func(s query.ManagerSetting) *obj {
		o := newObj("ManagerSetting")
		o.vals["name"], o.vals["place"] = s.Name, fmt.Sprintf("%s:%d", s.Path, s.Line)
		return o
	}), nil
}
