package store

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestCheckStarts_uses: a secret handed to no use, and a use that does not say what names it, are no record.
func TestCheckStarts_uses(t *testing.T) {
	t.Parallel()
	made := func() *model.StartRecord {
		r := &model.StartRecord{}
		x := model.NewInterner(&r.Strings).Intern("x")
		r.Uses = model.Uses{In: []model.StrIx{x}, Scope: []uint32{1}, Path: []model.StrIx{x}, Line: []uint32{1}, Reference: []model.StrIx{x}, By: []model.UsedBy{model.UsedName}}
		r.Handed = model.UseSecrets{Use: []uint32{0}, Name: []model.StrIx{x}, Key: []model.StrIx{x}}
		return r
	}
	require.NoError(t, checkStarts(made(), everyField))
	for name, breaks := range map[string]func(*model.StartRecord){
		"a secret of use 1 of 1":        func(r *model.StartRecord) { r.Handed.Use[0] = 1 },
		"a use named by nothing":        func(r *model.StartRecord) { r.Uses.By[0] = model.UsedInvalid },
		"columns that differ":           func(r *model.StartRecord) { r.Uses.Line = nil },
		"a held secret without its key": func(r *model.StartRecord) { r.Held.Path = []model.StrIx{0} },
		"a failed run with a use":       func(r *model.StartRecord) { r.Head.Absent = model.ReasonInternalFailure },
	} {
		r := made()
		breaks(r)
		require.Error(t, checkStarts(r, everyField), name)
	}
}

// TestCheckStarts_publishes: a publish says what it sends and whether an outsider can have it run, and each credential and gap is of one.
func TestCheckStarts_publishes(t *testing.T) {
	t.Parallel()
	made := func() *model.StartRecord {
		r := &model.StartRecord{}
		x := model.NewInterner(&r.Strings).Intern("x")
		one, row := []model.StrIx{x}, []uint32{0}
		r.Publish = model.Publishes{In: one, Scope: row, Command: []uint32{model.NoIndex}, Path: one, Line: row, What: []model.PublishedAs{model.PublishedImage}, Place: one, PlacePath: one, PlaceLine: row,
			Outsiders: []model.OutsiderUse{model.OutsiderNo}, Why: one, RunsFor: one, Environment: one}
		r.With = model.PublishCredentials{Publish: row, Kind: []model.CredentialKind{model.CredentialToken}, Name: one, Path: one, Line: row}
		r.Open = model.PublishGaps{Publish: row, Of: []model.PublishOf{model.PublishOfPlace}, Reason: []model.Reason{model.ReasonConfiguration}, Path: one, Line: row, Read: one}
		return r
	}
	require.NoError(t, checkStarts(made(), everyField))
	for name, breaks := range map[string]func(*model.StartRecord){
		"command 0 of 0":            func(r *model.StartRecord) { r.Publish.Command = []uint32{0} },
		"sends nothing":             func(r *model.StartRecord) { r.Publish.What[0] = model.PublishedInvalid },
		"no answer":                 func(r *model.StartRecord) { r.Publish.Outsiders[0] = model.OutsiderInvalid },
		"none, but one":             func(r *model.StartRecord) { r.Publish.Outsiders[0] = model.OutsiderNone },
		"credential of publish 1":   func(r *model.StartRecord) { r.With.Publish = []uint32{1} },
		"credential of no kind":     func(r *model.StartRecord) { r.With.Kind[0] = model.CredentialInvalid },
		"gap of publish 1":          func(r *model.StartRecord) { r.Open.Publish = []uint32{1} },
		"gap of no part":            func(r *model.StartRecord) { r.Open.Of[0] = model.PublishOfInvalid },
		"gap without a reason":      func(r *model.StartRecord) { r.Open.Reason[0] = model.ReasonInvalid },
		"columns that differ":       func(r *model.StartRecord) { r.Publish.Why = nil },
		"a failed run with publish": func(r *model.StartRecord) { r.Head.Absent = model.ReasonInternalFailure },
	} {
		r := made()
		breaks(r)
		require.Error(t, checkStarts(r, everyField), name)
	}
}

// TestCheckContainers: a record whose container calls name what is not there, or state a value that is withheld, is not stored.
func TestCheckContainers(t *testing.T) {
	t.Parallel()
	record := func() *model.StartRecord {
		no, none := model.NoStr, model.NoIndex
		return &model.StartRecord{
			Commands: model.CommandStarts{Path: []model.StrIx{0}},
			Containers: model.ContainerCalls{Path: []model.StrIx{no, no}, Scope: []uint32{0, 0}, Does: []model.ContainerDoes{model.ContainerDoesStarts, model.ContainerDoesStarts},
				OfFile: []model.StrIx{0, no}, OfScope: []uint32{1, none}, For: []uint32{none, 0}},
			Reads:  model.ContainerFiles{Call: []uint32{1}, Use: []model.ContainerFileUse{model.ContainerFileUseBuild}},
			Sets:   model.ContainerSets{Call: []uint32{0}, Value: []model.StrIx{no}, Is: []model.DataValue{model.ValueWithheld}},
			Unread: model.ContainerGaps{Call: []uint32{1}, Of: []model.ContainerFact{model.ContainerFactProgram}, Reason: []model.Reason{model.ReasonConfiguration}},
		}
	}
	require.NoError(t, checkContainers(record()))
	for name, spoil := range map[string]func(r *model.StartRecord){
		"of no command":              func(r *model.StartRecord) { r.Containers.Scope[1] = 1 },
		"does nothing":               func(r *model.StartRecord) { r.Containers.Does[0] = model.ContainerDoesInvalid },
		"a file without its scope":   func(r *model.StartRecord) { r.Containers.OfScope[0] = model.NoIndex },
		"needed by a later one":      func(r *model.StartRecord) { r.Containers.For[1] = 1 },
		"a file of no call":          func(r *model.StartRecord) { r.Reads.Call[0] = 2 },
		"a variable of no call":      func(r *model.StartRecord) { r.Sets.Call[0] = 2 },
		"a withheld value is stated": func(r *model.StartRecord) { r.Sets.Value[0] = 0 },
		"a gap of no fact":           func(r *model.StartRecord) { r.Unread.Of[0] = model.ContainerFactInvalid },
	} {
		r := record()
		spoil(r)
		require.Error(t, checkContainers(r), name)
	}
}

// TestCheckSettings: a record whose changes of settings, or the reads after them, name what is not there, or state a value that is withheld, is
// not stored.
func TestCheckSettings(t *testing.T) {
	t.Parallel()
	record := func() *model.StartRecord {
		no, none := model.NoStr, model.NoIndex
		return &model.StartRecord{
			Commands: model.CommandStarts{Path: []model.StrIx{0}},
			Changes: model.SettingChanges{Path: []model.StrIx{no, no}, Scope: []uint32{0, 0}, Does: []model.SettingDoes{model.SettingDoesSets, model.SettingDoesUnread},
				Key: []model.StrIx{0, no}, Part: []model.SettingPart{model.SettingPartWhole, model.SettingPartInvalid}, Value: []model.StrIx{no, no},
				Is: []model.DataValue{model.ValueWithheld, model.ValueNone}, After: []uint32{none, 0}, Branch: []uint32{0, none}},
			Loads:     model.SettingReads{Path: []model.StrIx{no}, Scope: []uint32{0}, Last: []uint32{1}, Branch: []uint32{1}},
			Branches:  model.SettingBranches{Up: []uint32{none, 0}},
			Unsettled: model.SettingGaps{Row: []uint32{1, 0}, Of: []model.SettingFact{model.SettingFactKey, model.SettingFactRead}, Reason: []model.Reason{model.ReasonNotBuilt, model.ReasonNotBuilt}},
		}
	}
	require.NoError(t, checkSettings(record()))
	for name, spoil := range map[string]func(r *model.StartRecord){
		"of no command":                      func(r *model.StartRecord) { r.Changes.Scope[1] = 1 },
		"does nothing":                       func(r *model.StartRecord) { r.Changes.Does[0] = model.SettingDoesInvalid },
		"sets no setting":                    func(r *model.StartRecord) { r.Changes.Key[0] = model.NoStr },
		"not read, of a setting":             func(r *model.StartRecord) { r.Changes.Key[1] = 0 },
		"a setting without how much of it":   func(r *model.StartRecord) { r.Changes.Part[0] = model.SettingPartInvalid },
		"a withheld value is stated":         func(r *model.StartRecord) { r.Changes.Value[0] = 0 },
		"no kind of value":                   func(r *model.StartRecord) { r.Changes.Is[0] = model.ValueInvalid },
		"after a later one":                  func(r *model.StartRecord) { r.Changes.After[0] = 1 },
		"under no condition there is":        func(r *model.StartRecord) { r.Changes.Branch[0] = 2 },
		"a condition under itself":           func(r *model.StartRecord) { r.Branches.Up[0] = 0 },
		"a read of no change":                func(r *model.StartRecord) { r.Loads.Last[0] = 2 },
		"a read of no command":               func(r *model.StartRecord) { r.Loads.Scope[0] = 1 },
		"a read under no condition there is": func(r *model.StartRecord) { r.Loads.Branch[0] = 2 },
		"a gap of no change":                 func(r *model.StartRecord) { r.Unsettled.Row[0] = 2 },
		"a gap of no read":                   func(r *model.StartRecord) { r.Unsettled.Row[1] = 1 },
		"a gap of no fact":                   func(r *model.StartRecord) { r.Unsettled.Of[0] = model.SettingFactInvalid },
	} {
		r := record()
		spoil(r)
		require.Error(t, checkSettings(r), name)
	}
}

// TestCheckUnfollowed: a line or a script that is not followed says which it is.
func TestCheckUnfollowed(t *testing.T) {
	t.Parallel()
	r := &model.StartRecord{Unfollowed: model.StartUnfollowed{What: []model.UnfollowedKind{model.UnfollowedProgram, model.UnfollowedScript}, At: []model.StrIx{0, 0}, Line: []uint32{4, 0}}}
	model.NewInterner(&r.Strings).Intern("a.sh")
	require.NoError(t, checkStarts(r, func(string) bool { return true }))
	r.Unfollowed.What[1] = model.UnfollowedInvalid
	require.Error(t, checkStarts(r, func(string) bool { return true }))
}

func TestCheckTests(t *testing.T) {
	t.Parallel()
	all := func(string) bool { return true }
	record := func() *model.StartRecord {
		r := &model.StartRecord{Tests: model.TestRuns{Start: []uint32{1}, Names: []model.StrIx{model.NoStr}, Skips: []model.StrIx{model.NoStr}, Benchmarks: []model.StrIx{model.NoStr}, Tags: []model.StrIx{model.NoStr}, Host: []model.StrIx{model.NoStr}},
			TestDirs: model.TestPackages{Run: []uint32{0, 0}, Dir: []model.StrIx{0, 0}},
			Starts:   model.Starts{Path: []model.StrIx{0, 0}, Scope: []uint32{0, 0}, Unit: []uint32{0, model.NoIndex}, Callable: make([]model.KeyHash, 2)}}
		model.NewInterner(&r.Strings).Intern("a")
		return r
	}
	require.NoError(t, checkStarts(record(), all))
	for what, broken := range map[string]func(*model.StartRecord){
		"a run whose start names a function": func(r *model.StartRecord) { r.Tests.Start[0] = 0 },
		"a start that is none":               func(r *model.StartRecord) { r.Tests.Start[0] = 2 },
		"a start of no function and no run":  func(r *model.StartRecord) { r.Starts.Unit[0] = model.NoIndex },
		"a package of no run":                func(r *model.StartRecord) { r.TestDirs.Run[1] = 1 },
	} {
		r := record()
		broken(r)
		require.Error(t, checkStarts(r, all), what)
	}
}
