package golang

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// row is one construct-table row: a go/ast node type in a context, what translation does with it, and the
// capability-ledger rows it carries. Row numbers are stable: a ConstructID stores them.
type row struct {
	translate.Row
	ID   string // table id (D01…, S02…, E01…, X01)
	Node string // go/ast node type(s) the row covers, comma-separated
	// Unrecognized marks a row whose recognition is itself what is not modeled: nothing detects its construct,
	// so it never fires (its fixture shows the absence).
	Unrecognized bool
}

func modeled(no uint16, id, node, name string, ledger ...string) row {
	return row{Row: translate.Row{No: no, Name: name, Status: translate.StatusModeled, Ledger: ledger}, ID: id, Node: node}
}

func declOnly(no uint16, id, node, name string, ledger ...string) row {
	return row{Row: translate.Row{No: no, Name: name, Status: translate.StatusDeclarationOnly, Ledger: ledger}, ID: id, Node: node}
}

func notModeled(no uint16, id, node, name string, r model.Reason, ledger ...string) row {
	return row{Row: translate.Row{No: no, Name: name, Status: translate.StatusNotModeled, Reason: r, Ledger: ledger}, ID: id, Node: node}
}

func unrecognized(r row) row {
	r.Unrecognized = true
	return r
}

// Row numbers by table id.
const (
	rD01 uint16 = 1 + iota
	rD02
	rD03
	rD04
	rD05
	rD06
	rD07
	rD08
	rD09
	rD10
	rD11
	rD12
	rD13
	rD14
)

const (
	rS02 uint16 = 22 + iota
	rS03
	rS04
	rS05
	rS06
	rS07
	rS08
	rS09
	rS10
	rS11
	rS12
	rS13
	rS14
	rS15
	rS16
	rS17
	rS18
	rS19
	rS20
)

const (
	rE01 uint16 = 41 + iota
	rE02
	rE03
	rE04
	rE05
	rE06
	rE07
	rE08
	rE09
	rE10
	rE11
	rE12
	rE13
	rE14
	rE15
	rE16
	rE17
	rE18
	rE19
	rE20
	rE21
	rE22
	rE23
	rE24
	rE25
	rE26
	rE27
	rE28
)

const (
	rX01 uint16 = 71
)

// table is the Go construct table.
var table = []row{
	modeled(rD01, "D01", "File", "File · package clause, whole file", "A-001", "A-002"),
	modeled(rD02, "D02", "Comment", "Comment · build constraint", "A-003"),
	modeled(rD03, "D03", "ImportSpec,GenDecl", "ImportSpec · plain / alias / dot / blank", "A-007", "A-008", "A-009", "A-010"),
	modeled(rD04, "D04", "ImportSpec", "ImportSpec · \"C\" (cgo)", "A-004"),
	modeled(rD05, "D05", "Comment,CommentGroup", "Comment · directive", "A-005", "A-141"),
	modeled(rD06, "D06", "CommentGroup", "Comment · generated header / doc comment", "A-143", "A-144"),
	modeled(rD07, "D07", "ValueSpec", "ValueSpec · package var with / without initialiser, tuple, blank", "A-011", "A-012", "A-017", "A-018"),
	modeled(rD08, "D08", "ValueSpec", "ValueSpec · const, typed / untyped, iota", "A-015", "A-016"),
	modeled(rD09, "D09", "TypeSpec,StructType,Field,FieldList", "TypeSpec · struct (fields, embedded, tags)", "A-019", "A-038"),
	modeled(rD10, "D10", "TypeSpec,InterfaceType", "TypeSpec · interface, constraint / type set", "A-020", "A-021"),
	modeled(rD11, "D11", "TypeSpec", "TypeSpec · defined, alias, generic, local", "A-022", "A-023", "A-024", "A-025"),
	modeled(rD12, "D12", "FuncDecl,FuncType,FieldList,Field", "FuncDecl · function, method, init, main, tests, exported, generic",
		"A-026", "A-027", "A-028", "A-029", "A-030", "A-031", "A-032", "A-034", "A-035", "A-036", "A-037"),
	notModeled(rD13, "D13", "FuncDecl", "FuncDecl · without body", model.ReasonDeclarationWithoutBody, "A-033"),
	modeled(rD14, "D14", "BadDecl,BadStmt,BadExpr,BlockStmt,EmptyStmt,DeclStmt", "Bad nodes; block, empty and type/const declaration statements", "A-006", "A-039", "A-041", "A-082"),
	modeled(rS02, "S02", "DeclStmt,ValueSpec", "DeclStmt · local var with / without value", "A-013", "A-014"),
	modeled(rS03, "S03", "ExprStmt", "ExprStmt", "A-040"),
	modeled(rS04, "S04", "LabeledStmt", "LabeledStmt", "A-042"),
	modeled(rS05, "S05", "SendStmt", "SendStmt", "A-043"),
	modeled(rS06, "S06", "IncDecStmt", "IncDecStmt · local / field / element / deref", "A-044", "A-054"),
	modeled(rS07, "S07", "AssignStmt", "AssignStmt · define, redeclaration", "A-045", "A-046"),
	modeled(rS08, "S08", "AssignStmt", "AssignStmt · = to local / global / field / element / map / deref / blank",
		"A-047", "A-052", "A-053", "A-055", "A-056", "A-057", "A-058", "A-059", "A-060"),
	modeled(rS09, "S09", "AssignStmt", "AssignStmt · op=", "A-048", "A-054"),
	modeled(rS10, "S10", "AssignStmt", "AssignStmt · tuple from a call, comma-ok, parallel", "A-049", "A-050", "A-051"),
	modeled(rS11, "S11", "GoStmt,DeferStmt", "GoStmt / DeferStmt", "A-061", "A-062"),
	modeled(rS12, "S12", "ReturnStmt", "ReturnStmt · values / call filling slots / bare", "A-063", "A-064", "A-065"),
	modeled(rS13, "S13", "BranchStmt", "BranchStmt · break / continue / goto / fallthrough", "A-066", "A-067", "A-068", "A-069"),
	modeled(rS14, "S14", "IfStmt", "IfStmt", "A-070"),
	modeled(rS15, "S15", "SwitchStmt,CaseClause", "SwitchStmt + CaseClause", "A-071", "A-072"),
	modeled(rS16, "S16", "TypeSwitchStmt,CaseClause", "TypeSwitchStmt + type CaseClause", "A-073", "A-074"),
	modeled(rS17, "S17", "SelectStmt,CommClause", "SelectStmt + CommClause", "A-075", "A-076"),
	modeled(rS18, "S18", "ForStmt", "ForStmt · three-clause / condition / infinite", "A-077"),
	modeled(rS19, "S19", "RangeStmt", "RangeStmt · slice / array / ptr-array / string / map / chan / int / func (a call of the function: key and element by yield position)", "A-078", "A-079", "A-080", "A-081"),
	modeled(rS20, "S20", "ReturnStmt,CallExpr,BlockStmt", "return / panic in a callable with a defer statement · cleanup, recovered return", "A-062", "A-065"),
	modeled(rE01, "E01", "Ident", "Ident · local / captured / named result", "A-083", "A-094"),
	modeled(rE02, "E02", "Ident", "Ident · package var / dot-imported var", "A-009", "A-086"),
	modeled(rE03, "E03", "Ident", "Ident · constant, true / false / nil, iota", "A-084", "A-085"),
	modeled(rE04, "E04", "Ident", "Ident · function as value, shadowed predeclared", "A-087", "A-088"),
	modeled(rE05, "E05", "BasicLit", "BasicLit · INT / FLOAT / IMAG / CHAR / STRING", "A-089", "A-090", "A-091", "A-092"),
	modeled(rE06, "E06", "FuncLit", "FuncLit", "A-093", "A-094", "A-095"),
	modeled(rE07, "E07", "CompositeLit", "CompositeLit · struct keyed / positional, &T{}", "A-096", "A-097"),
	modeled(rE08, "E08", "CompositeLit,KeyValueExpr", "CompositeLit · slice / array / map, elided types", "A-098", "A-099", "A-137"),
	modeled(rE10, "E10", "SelectorExpr", "SelectorExpr · field, promoted, through pointer, library field", "A-101", "A-104", "A-105", "A-106"),
	modeled(rE11, "E11", "SelectorExpr", "SelectorExpr · pkg.Name var / const / func", "A-102"),
	modeled(rE12, "E12", "SelectorExpr", "SelectorExpr · method value / method expression", "A-103"),
	modeled(rE13, "E13", "IndexExpr", "IndexExpr · slice / array / string / ptr-array / map", "A-107", "A-108"),
	modeled(rE14, "E14", "IndexExpr,IndexListExpr", "IndexExpr / IndexListExpr · instantiation", "A-109"),
	modeled(rE15, "E15", "SliceExpr", "SliceExpr · 2- / 3-index", "A-110", "A-111"),
	modeled(rE16, "E16", "TypeAssertExpr", "TypeAssertExpr", "A-112"),
	modeled(rE17, "E17", "CallExpr", "CallExpr · function / method / interface / function value / chain / callback", "A-113", "A-114", "A-115", "A-116", "A-125", "A-128"),
	modeled(rE18, "E18", "CallExpr", "CallExpr · builtin", "A-117", "A-118"),
	modeled(rE19, "E19", "CallExpr", "CallExpr · conversion", "A-119"),
	modeled(rE20, "E20", "CallExpr", "CallExpr · callee unresolved (opaque call)", "A-120"),
	modeled(rE21, "E21", "CallExpr", "CallExpr · generic call, spread", "A-121", "A-122"),
	modeled(rE22, "E22", "CallExpr", "CallExpr · library function / method", "A-123", "A-124"),
	modeled(rE23, "E23", "StarExpr", "StarExpr · dereference", "A-129"),
	modeled(rE24, "E24", "UnaryExpr", "UnaryExpr · - ! ^ +, address, receive", "A-130", "A-131", "A-132", "A-133"),
	modeled(rE25, "E25", "BinaryExpr", "BinaryExpr · arithmetic, shift, concat, comparison", "A-134", "A-135"),
	modeled(rE26, "E26", "BinaryExpr", "BinaryExpr · && / ||", "A-136"),
	modeled(rE28, "E28", "CallExpr", "CallExpr · arguments packed into a variadic parameter (an implicit slice; nil when none)", "A-035"),
	declOnly(rE27, "E27", "ParenExpr,Ellipsis,ArrayType,MapType,ChanType,FuncType,StructType,InterfaceType", "ParenExpr, Ellipsis, type expressions", "A-100", "A-138", "A-139", "A-140"),
	unrecognized(notModeled(rX01, "X01", "Comment", "Comment · numbered-spec citation", model.ReasonUnsupportedConstruct, "A-142")),
}

// rowByNo finds a row.
func rowByNo(no uint16) translate.Row {
	for _, r := range table {
		if r.No == no {
			return r.Row
		}
	}
	return translate.Row{No: no, Name: "unknown row", Status: translate.StatusInvalid}
}
