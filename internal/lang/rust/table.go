package rust

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// stage is the build stage of the language whose code emits a row (the done-line items).
type stage uint8

const (
	stageGrammar   stage = iota // the grammar binding and this table (R1): nothing is emitted for the row yet
	stageDecls                  // the declaration walk (R3)
	stageBodies                 // body translation (R6)
	stageExpand                 // macro and derive expansion (R14, R15)
	stageCatalogue              // a catalogue rule states it (R12)
)

// row is one construct-table row (Table 1): a grammar kind, or a context of one selected by an
// anonymous token or a shape, and what translation does with it.
type row struct {
	translate.Row
	kind    string   // the named grammar kind the row covers; "" for the syntax gap
	tokens  []string // anonymous tokens that select this context of the kind
	pending stage    // the stage whose code emits it
}

// Status shorthands of the table literal.
const (
	modeled  = translate.StatusModeled
	declOnly = translate.StatusDeclarationOnly
	notMod   = translate.StatusNotModeled
)

// none is the reason of a row that is not NotModeled.
const none = model.ReasonInvalid

// kindRow is a row covering one named kind in every context the table lists no separate row for.
func kindRow(no uint16, kind string, st translate.Status, r model.Reason, p stage) row {
	return row{Row: translate.Row{No: no, Name: kind, Status: st, Reason: r}, kind: kind, pending: p}
}

// contextRow is a row covering a kind in the context its anonymous tokens (or, with none, a shape the row's name
// states) select.
func contextRow(no uint16, kind, context string, tokens []string, st translate.Status, r model.Reason, p stage) row {
	return row{Row: translate.Row{No: no, Name: kind + " · " + context, Status: st, Reason: r}, kind: kind,
		tokens: tokens, pending: p}
}

// rFunctionItem is the row of a function item: the anchor of an Absent body (absentGroup).
const rFunctionItem uint16 = 20

// rSyntaxGap is the row of an ERROR or MISSING node: a syntax gap limited to its statement.
const rSyntaxGap uint16 = 499

// table is Table 1: every row, in group order.
var table = func() []row {
	var t []row
	for _, part := range [][]row{rowsItems, rowsMacros, rowsTypes, rowsStatements, rowsExpressions, rowsPatterns,
		rowsLeaves, rowsContexts} {
		t = append(t, part...)
	}
	return append(t, row{Row: translate.Row{No: rSyntaxGap, Name: "syntax gap", Status: notMod,
		Reason: model.ReasonParseRecovery}})
}()

// rowByNo returns the row numbered no (rows are stored by number in ConstructID: never renumber).
func rowByNo(no uint16) (row, bool) {
	for _, r := range table {
		if r.No == no {
			return r, true
		}
	}
	return row{}, false
}
