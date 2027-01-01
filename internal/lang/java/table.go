package java

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

//go:embed jdk21_tree_kinds.txt
var kindList string

// notModeled are the tree kinds with no translation, and why: their expression children still evaluate.
var notModeled = map[string]model.Reason{
	// a string template (JDK 21 preview, withdrawn in 23): javac without --enable-preview rejects it
	"TEMPLATE": model.ReasonUnsupportedConstruct,
	// a tree javac made for code it could not parse
	"ERRONEOUS": model.ReasonParseRecovery,
	"OTHER":     model.ReasonUnsupportedConstruct,
}

// declarationOnly are the kinds that declare or name types: no operation of a body is theirs.
var declarationOnly = map[string]bool{
	"ANNOTATED_TYPE": true, "ANNOTATION": true, "TYPE_ANNOTATION": true, "ARRAY_TYPE": true, "COMPILATION_UNIT": true,
	"IMPORT": true, "MODIFIERS": true, "PACKAGE": true, "PRIMITIVE_TYPE": true, "PARAMETERIZED_TYPE": true,
	"UNION_TYPE": true, "INTERSECTION_TYPE": true, "TYPE_PARAMETER": true, "UNBOUNDED_WILDCARD": true,
	"EXTENDS_WILDCARD": true, "SUPER_WILDCARD": true, "MODULE": true, "EXPORTS": true, "OPENS": true,
	"PROVIDES": true, "REQUIRES": true, "USES": true, "CLASS": true, "INTERFACE": true, "ENUM": true, "RECORD": true,
	"ANNOTATION_TYPE": true,
}

// Context rows: a kind in a context that changes its meaning, numbered from contextRow.
const (
	contextRow = 1000 + iota
	rowUnresolved
	rowGenerated
	rowInitBlock
	rowImplicitMember
	rowLocalClassCapture
	rowStringSwitch
	rowAssertBuild
	rowFieldInit
	rowMonitor
	rowClassLiteral
	rowLibraryRecord
	rowCheck
	rowAnnotations
)

var contextRows = []translate.Row{
	{No: rowUnresolved, Name: "name · a declaration javac could not find (a dependency the checkout does not hold)",
		Status: translate.StatusNotModeled, Reason: model.ReasonMissingDependency},
	{No: rowGenerated, Name: "member · one an annotation processor would generate (it does not run)",
		Status: translate.StatusNotModeled, Reason: model.ReasonUnsupportedConstruct},
	{No: rowAnnotations, Name: "annotations · what a framework registers by them, stated as calls no one makes", Status: translate.StatusModeled},
	{No: rowInitBlock, Name: "class · its static initialisers and static field initialisers, in source order", Status: translate.StatusModeled},
	{No: rowImplicitMember, Name: "member · declared by the language (a default constructor, a record's accessors)", Status: translate.StatusModeled},
	{No: rowLocalClassCapture, Name: "local or anonymous class · a local of the enclosing method its body names",
		Status: translate.StatusModeled},
	{No: rowStringSwitch, Name: "switch · over a String, compared by equals", Status: translate.StatusModeled},
	{No: rowAssertBuild, Name: "assert · runs only with assertions enabled (-ea)", Status: translate.StatusNotModeled,
		Reason: model.ReasonBuildModeDependent},
	{No: rowFieldInit, Name: "field · its initialiser, run by the constructors that call super", Status: translate.StatusModeled},
	{No: rowMonitor, Name: "synchronized · the monitor entered before the body and exited on every way out", Status: translate.StatusModeled},
	{No: rowClassLiteral, Name: "class literal · the Class object, which no source declares", Status: translate.StatusNotModeled,
		Reason: model.ReasonUnsupportedConstruct},
	{No: rowLibraryRecord, Name: "record pattern · a library record's component, whose accessor the index does not hold",
		Status: translate.StatusNotModeled, Reason: model.ReasonUnsupportedConstruct},
	{No: rowCheck, Name: "call · of a library's check (checkArgument, requireNonNull), which throws where its argument does not hold",
		Status: translate.StatusModeled},
}

// table is the construct table: one row per JDK 21 tree kind, numbered by its line, then the context rows.
type table struct {
	rows  []translate.Row
	byK   map[string]uint16
	kinds []string
}

func newTable() (*table, error) {
	t := &table{byK: map[string]uint16{}}
	for _, line := range strings.Split(kindList, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 {
			return nil, fmt.Errorf("kind list line %q", line)
		}
		no := uint16(len(t.rows) + 1)
		r := translate.Row{No: no, Name: f[0], Status: translate.StatusModeled}
		if why, ok := notModeled[f[0]]; ok {
			r.Status, r.Reason = translate.StatusNotModeled, why
		} else if declarationOnly[f[0]] {
			r.Status = translate.StatusDeclarationOnly
		}
		t.rows = append(t.rows, r)
		t.byK[f[0]] = no
		t.kinds = append(t.kinds, f[0])
	}
	t.rows = append(t.rows, contextRows...)
	return t, nil
}

// row is the row of kind k (0 when the table has none: the emitter names such a file's first in its document).
func (t *table) row(k string) uint16 { return t.byK[k] }
