package cfamily

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

//go:embed clang14_stmt_classes.txt
var classList string

// ExprRule translates a node of its class as an expression.
type ExprRule func(c *Ctx, n *Node) *ctree.Expr

// StmtRule translates a node of its class as a statement.
type StmtRule func(c *Ctx, n *Node) *ctree.Stmt

// Row is one row of a dialect's construct table: a clang class (or a class in a context) and its translation.
// A row with neither rule is not modelled: its node becomes a not-modelled record that still evaluates its
// expression children.
type Row struct {
	translate.Row
	Class string
	Expr  ExprRule
	Stmt  StmtRule
}

// Table is a dialect's construct table: one row per concrete clang statement class, numbered by its position in
// the pinned clang's class list (so a class keeps its number in every dialect), plus context rows numbered from
// ContextRows. A dialect extends another's table with With.
type Table struct {
	byClass map[string]*Row
	rows    []*Row
	isExpr  map[string]bool
}

// ContextRows is the first number of a context row (a class in a context that changes its meaning).
const ContextRows = 1000

// classes are the pinned clang's concrete statement classes in order, with whether each is an expression.
func classes() (concrete []string, isExpr map[string]bool, err error) {
	parent := map[string]string{}
	for _, line := range strings.Split(classList, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 3 {
			return nil, nil, fmt.Errorf("class list line %q", line)
		}
		parent[f[1]] = f[2]
		if f[0] == "concrete" {
			concrete = append(concrete, f[1])
		}
	}
	isExpr = map[string]bool{}
	for _, c := range concrete {
		for p := c; p != ""; p = parent[p] {
			if p == "Expr" {
				isExpr[c] = true
				break
			}
		}
	}
	return concrete, isExpr, nil
}

// BaseTable is the table every dialect starts from: every concrete class of the pinned clang, not modelled.
func BaseTable() (*Table, error) {
	cs, isExpr, err := classes()
	if err != nil {
		return nil, err
	}
	t := &Table{byClass: map[string]*Row{}, isExpr: isExpr}
	for i, c := range cs {
		r := &Row{Row: translate.Row{No: uint16(i + 1), Name: c, Status: translate.StatusNotModeled, Reason: model.ReasonUnsupportedConstruct}, Class: c}
		t.byClass[c] = r
		t.rows = append(t.rows, r)
	}
	t.rows = append(t.rows,
		&Row{Row: translate.Row{No: RowMemberInit, Name: "CXXCtorInitializer · member", Status: translate.StatusModeled}},
		&Row{Row: translate.Row{No: RowBaseInit, Name: "CXXCtorInitializer · base", Status: translate.StatusModeled}},
		&Row{Row: translate.Row{No: RowImplicitMember, Name: "implicit special member · body by the language's rule", Status: translate.StatusModeled}},
		&Row{Row: translate.Row{No: RowSkippedArm, Name: "preprocessor arm · selected by no translation unit", Status: translate.StatusNotModeled,
			Reason: model.ReasonPreprocessorArmUnselected}},
		&Row{Row: translate.Row{No: RowStaticInit, Name: "variable of static storage · its initialiser", Status: translate.StatusModeled}},
		&Row{Row: translate.Row{No: RowRefLoopVar, Name: "CXXForRangeStmt · loop variable referring to a scalar element (writes through it)",
			Status: translate.StatusNotModeled, Reason: model.ReasonUnsupportedConstruct}},
		&Row{Row: translate.Row{No: RowInvalidDecl, Name: "invalid declaration · clang recovered from its errors", Status: translate.StatusNotModeled,
			Reason: model.ReasonParseRecovery}},
		&Row{Row: translate.Row{No: RowArmsDiffer, Name: "body, or record's members, whose preprocessor arms the translation units select differently",
			Status: translate.StatusNotModeled, Reason: model.ReasonBuildModeDependent}},
		&Row{Row: translate.Row{No: RowUnread, Name: "header no compiled translation unit reads", Status: translate.StatusNotModeled,
			Reason: model.ReasonNotBuilt}},
		&Row{Row: translate.Row{No: RowDependentBase, Name: "base specifier · a type depending on the template's parameters",
			Status: translate.StatusNotModeled, Reason: model.ReasonUnsupportedConstruct}},
		&Row{Row: translate.Row{No: RowAbsentInclude, Name: "include directive · the file is on no include path of the unit",
			Status: translate.StatusNotModeled, Reason: model.ReasonMissingDependency}},
		&Row{Row: translate.Row{No: RowAlternative, Name: "definition · one of several the file's conditional arms give the name",
			Status: translate.StatusNotModeled, Reason: model.ReasonBuildModeDependent}},
		&Row{Row: translate.Row{No: RowEnumUnknown, Name: "enumerator · a value clang could not read (its initialiser, or a preceding one's)",
			Status: translate.StatusNotModeled, Reason: model.ReasonTypeCheckError}},
		&Row{Row: translate.Row{No: RowLost, Name: "text of a body · not read, around an error clang recovered from",
			Status: translate.StatusNotModeled, Reason: model.ReasonParseRecovery}})
	return t, nil
}

// With is a copy of t with rows added or replaced: a class row replaces the class's row and keeps its number; a
// context row (no class of the list) is added under its own number.
func (t *Table) With(rows ...Row) (*Table, error) {
	out := &Table{byClass: map[string]*Row{}, isExpr: t.isExpr}
	for _, r := range t.rows {
		cp := *r
		out.rows = append(out.rows, &cp)
		if cp.Class != "" && cp.No < ContextRows {
			out.byClass[cp.Class] = &cp
		}
	}
	for i := range rows {
		r := rows[i]
		if r.No >= ContextRows {
			for _, x := range out.rows {
				if x.No == r.No {
					return nil, fmt.Errorf("context row %d (%s) added twice", r.No, r.Name)
				}
			}
			cp := r
			out.rows = append(out.rows, &cp)
			continue
		}
		old, ok := out.byClass[r.Class]
		if !ok {
			return nil, fmt.Errorf("row for %q: no such clang class", r.Class)
		}
		r.No, r.Name = old.No, r.Class
		if r.Status == translate.StatusInvalid {
			r.Status = translate.StatusModeled
		}
		*old = r
	}
	return out, nil
}

// Rows are the table's rows.
func (t *Table) Rows() []translate.Row {
	out := make([]translate.Row, 0, len(t.rows))
	for _, r := range t.rows {
		out = append(out, r.Row)
	}
	return out
}

// Row is the row of class c.
func (t *Table) Row(c string) (*Row, bool) {
	r, ok := t.byClass[c]
	return r, ok
}

// extends checks that t keeps every row of base under its number and name: a dialect extending another (C++, C)
// may replace a row's rule and status, never renumber it, so one table serves the unit's construct accounting.
func (t *Table) extends(base *Table) error {
	have := map[uint16]string{}
	for _, r := range t.rows {
		have[r.No] = r.Name
	}
	for _, r := range base.rows {
		if n, ok := have[r.No]; !ok || n != r.Name {
			return fmt.Errorf("row %d (%s) of the extended table is %q here", r.No, r.Name, n)
		}
	}
	return nil
}
