package gql

import (
	"context"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// imageSettings is what is untold of a line of an image that changes a setting.
const imageSettings = "it changes a setting in a file, and no list tells the commands of an image's build, nor those make runs for what they print"

// The settings commands change in files, and those programs are then started with (query.SettingChange, query.ProgramSettings).

// settingOf is a change, and the program or the command it is of.
type settingOf struct {
	of caller
	query.SettingChange
}

// runOf is a program started, and the program or the command that starts it.
type runOf struct {
	of caller
	query.ProgramSettings
}

func settingsOf(of caller, all []query.SettingChange) []settingOf {
	out := make([]settingOf, 0, len(all))
	for _, s := range all {
		out = append(out, settingOf{of, s})
	}
	return out
}

func runsOf(of caller, all []query.ProgramSettings) []runOf {
	out := make([]runOf, 0, len(all))
	for _, p := range all {
		out = append(out, runOf{of, p})
	}
	return out
}

// settingsOfProgram are the changes of program p, and, of a step, those of its commands.
func settingsOfProgram(p *query.Program) []settingOf {
	out := settingsOf(caller{p.Name, p.Path, p.Line}, p.SettingChanges)
	for _, c := range p.Commands {
		out = append(out, settingsOf(ofCommand(&c), c.SettingChanges)...)
	}
	return out
}

// runsOfProgram are the programs p starts, and, of a step, those its commands start.
func runsOfProgram(p *query.Program) []runOf {
	out := runsOf(caller{p.Name, p.Path, p.Line}, p.RunsWith)
	for _, c := range p.Commands {
		out = append(out, runsOf(ofCommand(&c), c.RunsWith)...)
	}
	return out
}

// ofFile reports that file is named by asked, "" for any: the end of its path. One whose name is not known may be.
func ofFile(file, asked string) bool {
	return asked == "" || file == "" || file == asked || strings.HasSuffix(file, "/"+asked)
}

// ofSetting reports that change s may be of setting asked, "" for any: its whole path, or the end of it.
func ofSetting(s *query.SettingChange, asked string) bool {
	last := func(key string) string { return key[strings.LastIndexByte(key, '.')+1:] }
	switch {
	case asked == "" || s.Key == "" || s.Key == asked || strings.HasSuffix(s.Key, "."+asked):
		return true
	case s.Part == "Name":
		return s.Key == last(asked)
	}
	return s.Part == "End" && strings.HasSuffix(last(asked), s.Key)
}

// settingChanges answers the settings commands change in files.
func (e *Engine) settingChanges(ctx context.Context, a map[string]any) (any, error) {
	ps, err := e.rn.rd.Programs(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the settings commands change: %w", err)
	}
	var all, rows []settingOf
	for _, c := range ps.Unstarted() {
		all = append(all, settingsOf(ofCommand(&c), c.SettingChanges)...)
	}
	for i := range ps.Rows {
		all = append(all, settingsOfProgram(&ps.Rows[i])...)
	}
	in, file, key := strArg(a, "in"), strArg(a, "file"), strArg(a, "key")
	for _, s := range all {
		if strings.HasPrefix(s.Path, in) && ofFile(s.File, file) && ofSetting(&s.SettingChange, key) {
			rows = append(rows, s)
		}
	}
	return pagedList("SettingChangeList", rows, notFollowed(ps, in, ps.ImageSettings, imageSettings), e.settingRow), nil
}

// runsWith answers the settings programs are started with.
func (e *Engine) runsWith(ctx context.Context, a map[string]any) (any, error) {
	ps, err := e.rn.rd.Programs(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the settings programs are started with: %w", err)
	}
	var all, rows []runOf
	for _, c := range ps.Unstarted() {
		all = append(all, runsOf(ofCommand(&c), c.RunsWith)...)
	}
	for i := range ps.Rows {
		all = append(all, runsOfProgram(&ps.Rows[i])...)
	}
	in, program, file, key := strArg(a, "in"), strArg(a, "program"), strArg(a, "file"), strArg(a, "key")
	for _, p := range all {
		name, _, _ := strings.Cut(p.Program, " ")
		if !strings.HasPrefix(p.Path, in) || program != "" && name != program && p.Program != program || !ofFile(p.File, file) {
			continue
		}
		if key != "" {
			var of []query.SettingChange
			for _, s := range p.Settings {
				if ofSetting(&s, key) {
					of = append(of, s)
				}
			}
			if p.Settings = of; len(of) == 0 {
				continue
			}
		}
		rows = append(rows, p)
	}
	return pagedList("RunSettingsList", rows, notFollowed(ps, in, ps.ImageSettings, imageSettings), e.runRow), nil
}

func (e *Engine) settingRows(all []settingOf) []*obj {
	out := []*obj{}
	for _, s := range all {
		out = append(out, e.settingRow(s))
	}
	return out
}

func (e *Engine) runRows(all []runOf) []*obj {
	out := []*obj{}
	for _, p := range all {
		out = append(out, e.runRow(p))
	}
	return out
}

func (e *Engine) settingRow(s settingOf) *obj {
	o := newObj("SettingChange")
	o.vals["of"], o.vals["ofPlace"], o.vals["place"], o.vals["by"], o.vals["does"] = e.withoutKeys(s.of.text), fmt.Sprintf("%s:%d", s.of.path, s.of.line), fmt.Sprintf("%s:%d", s.Path, s.Line), nilIfEmpty(s.By), s.Does
	o.vals["file"], o.vals["from"], o.vals["key"], o.vals["part"] = nilIfEmpty(s.File), nilIfEmpty(s.From), nilIfEmpty(s.Key), nilIfEmpty(s.Part)
	o.vals["was"], o.vals["value"], o.vals["is"], o.vals["gaps"] = nil, nil, s.Is, settingGaps(s.Gaps)
	if s.Was != nil {
		o.vals["was"] = *s.Was
	}
	if s.Is == "Literal" || s.Value != "" {
		o.vals["value"] = s.Value
	}
	return o
}

func (e *Engine) runRow(p runOf) *obj {
	o := newObj("RunSettings")
	o.vals["of"], o.vals["ofPlace"], o.vals["place"] = e.withoutKeys(p.of.text), fmt.Sprintf("%s:%d", p.of.path, p.of.line), fmt.Sprintf("%s:%d", p.Path, p.Line)
	o.vals["program"], o.vals["file"] = nilIfEmpty(p.Program), nilIfEmpty(p.File)
	o.vals["settings"], o.vals["gaps"] = e.settingRows(settingsOf(p.of, p.Settings)), settingGaps(p.Gaps)
	return o
}

func settingGaps(all []query.SettingGap) []*obj {
	out := []*obj{}
	for _, g := range all {
		x := newObj("SettingGap")
		x.vals["fact"], x.vals["reason"], x.vals["place"], x.vals["read"] = g.Of, g.Reason, g.Place, g.Read
		out = append(out, x)
	}
	return out
}
