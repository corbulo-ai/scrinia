package ruby

import (
	_ "embed" // typeList
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

//go:embed prism_node_types.txt
var typeList string

// notModeled are the node types with no translation, and why: their expression children still evaluate.
var notModeled = map[string]model.Reason{
	// BEGIN { } and END { } blocks run before the file's code and at the interpreter's exit
	"PreExecutionNode": model.ReasonUnsupportedConstruct, "PostExecutionNode": model.ReasonUnsupportedConstruct,
	// a flip-flop keeps hidden state between evaluations
	"FlipFlopNode": model.ReasonUnsupportedConstruct,
	// a rational or imaginary literal: a library value the kit has no literal of
	"RationalNode": model.ReasonUnsupportedConstruct, "ImaginaryNode": model.ReasonUnsupportedConstruct,
	// a bare regular expression as a condition matches $_, the last line gets read
	"MatchLastLineNode": model.ReasonUnsupportedConstruct, "InterpolatedMatchLastLineNode": model.ReasonUnsupportedConstruct,
	// a match of a regular expression literal's named groups binds locals by the pattern's text
	"MatchWriteNode": model.ReasonEmbeddedLanguage,
	// a pattern of case/in, `=>` and `in` binds and tests by the value's shape: its test is open (patternTest)
	"MatchPredicateNode": model.ReasonUnsupportedConstruct, "MatchRequiredNode": model.ReasonUnsupportedConstruct,
	"CaseMatchNode": model.ReasonUnsupportedConstruct,
	// eval-like code and the program's own data
	"SourceFileNode": model.ReasonHostDependent, "SourceLineNode": model.ReasonHostDependent,
	"SourceEncodingNode": model.ReasonHostDependent,
	// $~ and its numbered and named groups: what the last match in the frame matched
	"BackReferenceReadNode": model.ReasonUnsupportedConstruct, "NumberedReferenceReadNode": model.ReasonUnsupportedConstruct,
	// `defined?` asks the interpreter whether an expression would resolve: its operand is not evaluated
	"DefinedNode": model.ReasonReflection,
	// `undef m` removes a method; alias of a global variable renames it
	"UndefNode": model.ReasonReflection, "AliasGlobalVariableNode": model.ReasonReflection,
	"MissingNode": model.ReasonParseRecovery,
}

// Context rows: a node in a context that changes its meaning, numbered from contextRow.
const (
	contextRow = 1000 + iota
	rowOpenCall
	rowSelfObject
	rowNonLocal
	rowDynamicSend
	rowCaseTest
	rowAttr
	rowAlias
	rowDefineMethod
	rowStructClass
	rowOuterLocal
	rowUnresolvedConst
	rowClassBody
	rowLibraryGlobal
	rowSymbolProc
)

var contextRows = []translate.Row{
	{No: rowOpenCall, Name: "CallNode · a method of a receiver whose class the source does not fix, called by its name",
		Status: translate.StatusNotModeled, Reason: model.ReasonOutsideCode},
	{No: rowSelfObject, Name: "SelfNode · the top level's main object, or self where no class holds it",
		Status: translate.StatusNotModeled, Reason: model.ReasonMissingType},
	{No: rowNonLocal, Name: "BreakNode, ReturnNode · in a block: ends the call or the method the block was written in",
		Status: translate.StatusNotModeled, Reason: model.ReasonUnsupportedConstruct},
	{No: rowDynamicSend, Name: "CallNode · send, method_missing, eval, instance_variable_get and kin with a name not written",
		Status: translate.StatusNotModeled, Reason: model.ReasonDynamicName},
	{No: rowCaseTest, Name: "WhenNode · the value tested by its ===, a method of the value's class",
		Status: translate.StatusNotModeled, Reason: model.ReasonOpenDispatch},
	{No: rowAttr, Name: "CallNode · attr_reader, attr_writer, attr_accessor: the methods they define", Status: translate.StatusModeled},
	{No: rowAlias, Name: "AliasMethodNode, alias_method · a method of a new name running the old one's body", Status: translate.StatusModeled},
	{No: rowDefineMethod, Name: "CallNode · define_method with a written name: its block is the method's body", Status: translate.StatusModeled},
	{No: rowStructClass, Name: "CallNode · Struct.new, Data.define: a class with the members written", Status: translate.StatusModeled},
	{No: rowOuterLocal, Name: "LocalVariableReadNode · a local of a scope the method's body does not close over (define_method's block)",
		Status: translate.StatusNotModeled, Reason: model.ReasonUnsupportedConstruct},
	{No: rowUnresolvedConst, Name: "ConstantPathNode · a constant below a repository namespace that no file defines",
		Status: translate.StatusNotModeled, Reason: model.ReasonDynamicCode},
	{No: rowClassBody, Name: "ClassNode, ModuleNode · the class body, run when the file is loaded", Status: translate.StatusModeled},
	{No: rowLibraryGlobal, Name: "GlobalVariableReadNode · one of the interpreter's own globals ($stdout, $0, …)", Status: translate.StatusModeled},
	{No: rowSymbolProc, Name: "BlockArgumentNode · &:name, a block calling method name of its argument", Status: translate.StatusModeled},
}

// table is the construct table: one row per Prism node type, then the context rows.
type table struct {
	rows   []translate.Row
	byName map[string]uint16
	types  []string // the node types, in row order: the emitter's (a node of any other type fails its file)
}

func newTable() (*table, error) {
	t := &table{byName: map[string]uint16{}}
	for _, line := range strings.Split(typeList, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.ContainsAny(line, " \t") {
			return nil, fmt.Errorf("node type list line %q", line)
		}
		no := uint16(len(t.rows) + 1)
		r := translate.Row{No: no, Name: line, Status: translate.StatusModeled}
		if why, ok := notModeled[line]; ok {
			r.Status, r.Reason = translate.StatusNotModeled, why
		}
		t.rows = append(t.rows, r)
		t.byName[line] = no
		t.types = append(t.types, line)
	}
	for name := range notModeled {
		if t.byName[name] == 0 {
			return nil, fmt.Errorf("not-modelled node type %s is in no row", name)
		}
	}
	t.rows = append(t.rows, contextRows...)
	return t, nil
}

// row is node type name's row (0: none, which the emitter never writes).
func (t *table) row(name string) uint16 { return t.byName[name] }

// reason is why row is not modelled (ReasonUnsupportedConstruct for a modelled row).
func (t *table) reason(row uint16) model.Reason {
	for _, r := range t.rows {
		if r.No == row && r.Reason != model.ReasonInvalid {
			return r.Reason
		}
	}
	return model.ReasonUnsupportedConstruct
}
