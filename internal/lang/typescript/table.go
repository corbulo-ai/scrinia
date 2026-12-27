package typescript

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// grammarSet is the set of grammars a row's kinds and tokens belong to.
type grammarSet uint8

const (
	inTS  grammarSet = 1 << iota // the typescript grammar (.ts, .mts, .cts, declarations)
	inTSX                        // the tsx grammar
	inJS                         // the javascript grammar (.js, .jsx, .mjs, .cjs)

	inAll   = inTS | inTSX | inJS
	inTyped = inTS | inTSX // TypeScript syntax
	inJSX   = inTSX | inJS // JSX syntax
)

// has reports whether the set holds the grammar g.
func (s grammarSet) has(g grammarID) bool {
	switch g {
	case grammarTypeScript:
		return s&inTS != 0
	case grammarTSX:
		return s&inTSX != 0
	case grammarJavaScript:
		return s&inJS != 0
	}
	return false
}

// stage is the stage of the language's build whose code emits a row.
type stage uint8

const (
	stageNow       stage = iota // emitted by the code of this stage (it must fire in a fixture)
	stageDeclared               // its declaration side is emitted (stage 2: it must fire); its body ops are stage 3's
	stageBodies                 // body translation (stage 3)
	stageCatalogue              // the catalogue (stage 4)
)

// row is one construct-table row (Table 1, G2): a grammar kind (or an anonymous token's context of one) and what
// translation does with it. A row whose code belongs to a later stage carries the status it will have and that
// stage in pending; the rows-covered test reports them.
type row struct {
	translate.Row
	kind     string     // the named grammar kind the row covers; "" for a construct that is no kind (a syntax gap)
	tokens   []string   // anonymous tokens that select this context of the kind
	grammars grammarSet // grammars the kind and tokens belong to
	pending  stage      // the stage whose code emits it; stageNow when this stage's code does
	decl     bool       // the declaration walk translates it (it counts the row per node)
	body     bool       // body translation translates it (a body fixture names it and it fires there)
}

// declares marks a row the declaration walk translates.
func (r row) declares() row {
	r.decl = true
	return r
}

// Status shorthands of the table literal.
const (
	modeled  = translate.StatusModeled
	declOnly = translate.StatusDeclarationOnly
	notMod   = translate.StatusNotModeled
)

// kindRow is a row covering one named kind in every context the table lists no separate row for.
func kindRow(no uint16, kind string, in grammarSet, st translate.Status, r model.Reason, p stage) row {
	return row{Row: translate.Row{No: no, Name: kind, Status: st, Reason: r}, kind: kind, grammars: in, pending: p}
}

// contextRow is a row covering a kind in the context its anonymous tokens select.
func contextRow(no uint16, kind, context string, tokens []string, in grammarSet, st translate.Status, r model.Reason, p stage) row {
	return row{Row: translate.Row{No: no, Name: kind + " · " + context, Status: st, Reason: r}, kind: kind, tokens: tokens,
		grammars: in, pending: p}
}

// none is the reason of a row that is not NotModeled.
const none = model.ReasonInvalid

// table is Table 1: every row, in row-number order (rows of every group, then context rows).
var table = buildTable()

func buildTable() []row {
	var t []row
	for _, part := range [][]row{rowsModule, rowsDecls, rowsTypes, rowsStatements, rowsExpressions, rowsContexts} {
		t = append(t, part...)
	}
	for i := range t {
		if bodyRows[t[i].No] {
			t[i].pending, t[i].body = stageNow, true
		}
	}
	return t
}

// bodyRows are the rows body translation completes: stage 3a's, and those of the 3b
// lowerings built so far (patterns, spread, JSX, class, decorator, enum, namespace, for-in/of/await, optional
// chains, await, yield, await using, import.meta: lower_*.go); the others stay pending until theirs land.
var bodyRows = func() map[uint16]bool {
	out := map[uint16]bool{}
	for _, span := range [][2]uint16{{13, 13}, {20, 26}, {40, 43}, {47, 49}, {59, 62}, {68, 71}, {74, 76}, {130, 180},
		{190, 216}, {220, 225}, {230, 237}, {320, 350}} {
		for no := span[0]; no <= span[1]; no++ {
			out[no] = true
		}
	}
	return out
}()

// rowByNo returns the row numbered no (rows are stored by number in ConstructID).
func rowByNo(no uint16) (row, bool) {
	for _, r := range table {
		if r.No == no {
			return r, true
		}
	}
	return row{}, false
}

// sortedRows returns a row-count map's row numbers in order.
func sortedRows(m map[uint16]int64) []uint16 {
	out := make([]uint16, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
