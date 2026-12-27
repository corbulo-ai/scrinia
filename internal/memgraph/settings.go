package memgraph

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// settingRows are the settings that commands of r change in files, and those the programs then run with, by the program or the command whose
// they are.
func settingRows(r *model.StartRecord, str func(model.StrIx) string) (changes map[programAt][]query.SettingChange, loads map[programAt][]query.ProgramSettings) {
	t, l, g := &r.Changes, &r.Loads, &r.Unsettled
	place := func(at model.StrIx, line uint32) string { return fmt.Sprintf("%s:%d", str(at), line) }
	rows, readGaps := make([]query.SettingChange, len(t.Path)), make([][]query.SettingGap, len(l.Path))
	for i, row := range g.Row {
		gap := query.SettingGap{Of: g.Of[i].String(), StartGap: query.StartGap{Reason: g.Reason[i].String(), Place: place(g.At[i], g.Line[i]), Read: str(g.Read[i])}}
		if g.Of[i] == model.SettingFactRead {
			readGaps[row] = append(readGaps[row], gap)
		} else {
			rows[row].Gaps = append(rows[row].Gaps, gap)
		}
	}
	changes = map[programAt][]query.SettingChange{}
	for i, p := range t.Path {
		s := &rows[i]
		s.Path, s.Line, s.By, s.Does, s.File, s.From, s.Value, s.Is = str(t.At[i]), t.Line[i], str(t.By[i]), t.Does[i].String(), str(t.File[i]), str(t.From[i]), str(t.Value[i]), t.Is[i].String()
		if s.Key = str(t.Key[i]); s.Key != "" {
			s.Part = t.Part[i].String()
		}
		if t.Was[i] != model.NoStr {
			was := str(t.Was[i])
			s.Was = &was
		}
		at := programAt{str(p), t.Scope[i]}
		changes[at] = append(changes[at], *s)
	}
	loads = map[programAt][]query.ProgramSettings{}
	for i, p := range l.Path {
		held := map[uint32]bool{model.NoIndex: true}
		for b := l.Branch[i]; b != model.NoIndex; b = r.Branches.Up[b] {
			held[b] = true
		}
		at := programAt{str(p), l.Scope[i]}
		loads[at] = append(loads[at], query.ProgramSettings{Path: str(l.At[i]), Line: l.Line[i], Program: str(l.Program[i]), File: rows[l.Last[i]].File,
			Settings: inForce(t, rows, l.Last[i], held), Gaps: readGaps[i]})
	}
	return changes, loads
}

// inForce are the changes of a file that count after change last of it, the last made first: of each setting the last, and those before it as
// long as it is not certain that one after them was made. held are the conditions known to have held.
func inForce(t *model.SettingChanges, rows []query.SettingChange, last uint32, held map[uint32]bool) []query.SettingChange {
	var out []query.SettingChange
	var unread, wide []uint32 // the changes after the one looked at that are not read, and those of every setting whose name ends so
	newer := map[string]uint32{}
	settled := map[string]bool{}
	for i := last; i != model.NoIndex; i = t.After[i] {
		made := held[t.Branch[i]]
		if t.Does[i] == model.SettingDoesUnread {
			if len(unread) == 0 {
				unread = append(unread, i)
			}
			continue
		}
		s := rows[i]
		key := s.Part + " " + s.Key
		if settled[key] {
			continue
		}
		s.Gaps = nil
		for _, g := range rows[i].Gaps {
			if made && g.Of == model.SettingFactChange.String() && g.Reason == model.ReasonUnexpandedMacro.String() {
				continue // the program is started under the same conditions
			}
			s.Gaps = append(s.Gaps, g)
		}
		later := func(of model.SettingFact, by uint32, read string) {
			s.Gaps = append(s.Gaps, query.SettingGap{Of: of.String(), StartGap: query.StartGap{Reason: model.ReasonConfiguration.String(), Place: fmt.Sprintf("%s:%d", rows[by].Path, rows[by].Line), Read: read}})
		}
		if by, is := newer[key]; is {
			later(model.SettingFactValue, by, "whether this later change took its place")
		}
		for _, by := range wide {
			if strings.HasSuffix(s.Key, rows[by].Key) && (s.Key != rows[by].Key || s.Part != rows[by].Part) {
				later(model.SettingFactValue, by, "whether this later change of each setting whose name ends in "+rows[by].Key+" is of this one")
			}
		}
		for _, by := range unread {
			later(model.SettingFactValue, by, "whether "+rows[by].By+", which ran after it, changed it: what it changes in the file is not read")
		}
		if t.Part[i] == model.SettingPartEnd || t.Part[i] == model.SettingPartName {
			wide = append(wide, i)
		}
		if _, is := newer[key]; !is {
			newer[key] = i
		}
		settled[key] = made && s.Was == nil
		out = append(out, s)
	}
	return out
}
