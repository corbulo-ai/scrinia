package gql_test

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/verification/bindings"
	codemodel "github.com/corbulo-ai/scrinia/verification/model"
)

// vocabulary is every entry of each closed list that a model is made of, from where the index defines the list and, for one
// that is an enumeration of the schema, from there too: an answer can hold a value of either.
func vocabulary(t *testing.T) map[string][]string {
	t.Helper()
	of := func(enum string, defined ...string) []string { return slices.Concat(schemaEnum(t, enum), defined) }
	var panics []string
	for v := model.MayPanic(1); v != 0; v <<= 1 {
		if v.Valid() {
			panics = append(panics, v.String())
		}
	}
	return map[string][]string{
		bindings.Operations:       of("OpKind", valueNames(model.OpKindValues())...),
		bindings.Operators:        valueNames(model.OperatorKindValues()),
		bindings.Conversions:      valueNames(model.ConvertKindValues()),
		bindings.OperandRoles:     valueNames(model.OperandRoleValues()),
		bindings.Exposures:        valueNames(model.ExposureStateValues()),
		bindings.BasicTypes:       valueNames(model.BasicKindValues()),
		bindings.Definitions:      of("DefinitionReason", valueNames(model.DefUseReasonValues())...),
		bindings.Captures:         of("CaptureMode", valueNames(model.CaptureModeValues())...),
		bindings.Ways:             gql.FlowEdgeKinds(),
		bindings.Conditions:       of("ConditionKind", valueNames(model.PredKindValues())...),
		bindings.Covers:           of("AbsentCover", valueNames(model.AbsentCoverValues())...),
		bindings.Failures:         of("Panic", panics...),
		bindings.Events:           of("EventKind", valueNames(model.EventKindValues())...),
		bindings.SyncObjects:      of("SyncObjectKind"),
		bindings.Anchors:          of("LockAnchor", valueNames(model.SyncAnchorValues())...),
		bindings.SameInstances:    of("SameInstance", valueNames(model.SyncSameValues())...),
		bindings.Closers:          of("Closer"),
		bindings.Effects:          of("Effect", valueNames(model.LabelKindValues())...),
		bindings.CallModes:        of("CallMode", valueNames(model.CallModeValues())...),
		bindings.Callbacks:        of("CallbackWhen", valueNames(model.CallbackWhenValues())...),
		bindings.NoReturns:        of("NoReturnKind", valueNames(model.NoReturnKindValues())...),
		bindings.ArgumentForms:    of("ArgumentForm", valueNames(model.ArgFormValues())...),
		bindings.CallRuns:         of("CallRun"),
		bindings.StoreModes:       of("StoreMode", valueNames(model.StoreModeValues())...),
		bindings.StoreRoles:       of("StoreRole", valueNames(model.StoreRoleValues())...),
		bindings.Gaps:             of("GapKind", languageReader(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.25\n", "m.go": "package m\n"}).Schema().BreakKinds...),
		bindings.WholeNumbers:     of("WholeNumbers", valueNames(model.WholeNumbersValues())...),
		bindings.Nothings:         of("Nothing", valueNames(model.NothingValues())...),
		bindings.TypesAndNothing:  of("TypeExcludesNothing", valueNames(model.TypeExcludesNothingValues())...),
		bindings.MissingReads:     of("MissingRead", valueNames(model.MissingReadValues())...),
		bindings.FailuresTravel:   of("FailureTravels", valueNames(model.FailureTravelsValues())...),
		bindings.Truths:           of("Truth", valueNames(model.TruthValues())...),
		bindings.OperatorsRunCode: of("OperatorRunsCode", valueNames(model.OperatorRunsCodeValues())...),
		bindings.Turns:            of("Turns", valueNames(model.TurnsValues())...),
		bindings.Releases:         of("Release", valueNames(model.ReleaseValues())...),
		bindings.Aliasing:         of("Aliasing", valueNames(model.AliasingValues())...),
		bindings.LeftOut:          of("OmittedParameter", valueNames(model.OmittedParameterValues())...),
		bindings.WithoutResult:    of("WithoutResult", valueNames(model.WithoutResultValues())...),
		bindings.Characters:       of("CharacterWidth", valueNames(model.CharacterWidthValues())...),
		bindings.Addresses:        of("VariableAddress", valueNames(model.VariableAddressValues())...),
		bindings.Subtypes:         of("Subtypes", valueNames(model.SubtypesValues())...),
		bindings.OriginKinds:      of("OriginKind", slices.Collect(maps.Values(gql.OriginKinds()))...),
		bindings.InputSources:     of("InputSource", valueNames(model.InputSourceValues())...),
		bindings.EntryKinds:       of("EntryKind", valueNames(model.EntryKindValues())...),
		bindings.TypeForms:        of("TypeForm"),
		bindings.Classes:          of("CodeClass", valueNames(model.CodeClassValues())...),
		bindings.FunctionKinds:    of("FunctionKind", valueNames(model.CallableKindValues())...),
		bindings.IterSources:      of("IterSource", valueNames(model.IterSourceValues())...),
	}
}

// TestVerificationBindings_everyEntry: each entry of the graph's closed lists has one line in the table and the table has no
// other, so an entry that is new in the index or the schema fails here until somebody says what it means. A line has a
// meaning or the reason why there is none, and says what an answer to what it leaves open looks like.
func TestVerificationBindings_everyEntry(t *testing.T) {
	t.Parallel()
	has := map[string][]string{}
	for _, b := range bindings.Table() {
		has[b.List] = append(has[b.List], b.Entry)
		at := b.List + " " + b.Entry
		assert.NotEqual(t, b.Means == "", b.Open == "", "%s has a meaning or a reason, not both and not neither", at)
		assert.Equal(t, b.Open != "" || b.Unsaid != "", b.Form != "", "%s: what is open has a form, and nothing else has", at)
		if slices.Contains(b.Checks, codemodel.CheckNever) && b.Unsaid != "" {
			harmless := slices.Contains(b.Harmless, codemodel.CheckNever)
			assert.NotEqual(t, harmless, b.Lacks != "" || b.Fails != nil && b.Fails.Besides != nil, "%s: what is unsaid makes nothing fail, or the check has it as a part, and one of the two", at)
		}
		for _, form := range b.Harmless {
			assert.True(t, b.Unsaid != "" && slices.Contains(b.Checks, form), "%s: what is unsaid is harmless for a check that it has", at)
		}
		assert.False(t, b.Open != "" && (b.Unsaid != "" || b.Does != "" || b.OfTruths != "" || b.Is != ""), "%s has no meaning, so nothing of it is used", at)
		assert.False(t, b.Sized && b.Does == "", "%s", at)
		if slices.Contains([]string{bindings.OriginKinds, bindings.InputSources, bindings.EntryKinds}, b.List) {
			assert.Equal(t, b.Means != "", b.Chosen != "", "%s: who chooses the value is said where it has a meaning", at)
		}
		if b.Means != "" {
			assert.True(t, strings.HasSuffix(b.Means, ".") && strings.ToUpper(b.Means[:1]) == b.Means[:1], "%s: its meaning is a sentence: %q", at, b.Means)
		}
		for _, part := range []string{b.Open, b.Unsaid} {
			assert.False(t, strings.HasSuffix(part, "."), "%s: what is open is a part of a sentence: %q", at, part)
		}
	}
	lists := vocabulary(t)
	for list, entries := range lists {
		slices.Sort(entries)
		slices.Sort(has[list])
		assert.Equal(t, slices.Compact(entries), has[list], "the lines of %s", list)
	}
	delete(has, bindings.Roles) // its entries are those of the table that a reader is given (gql.CallRoleTable): the index has no list of them
	for list := range has {
		assert.Contains(t, lists, list, "a list of the table that nothing defines")
	}
}

// TestVerificationBindings_everyLanguageFact: each fact of the language profile is a list of the table.
func TestVerificationBindings_everyLanguageFact(t *testing.T) {
	t.Parallel()
	lists := vocabulary(t)
	profile := reflect.TypeFor[model.Profile]()
	for i := range profile.NumField() {
		require.Contains(t, lists, profile.Field(i).Type.Name(), "the fact %s", profile.Field(i).Name)
	}
}
