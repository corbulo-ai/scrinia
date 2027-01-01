package golang

import (
	"go/ast"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// streamWrites are the methods of os.File that write to it (os/file.go).
var streamWrites = map[string]bool{"Write": true, "WriteString": true, "WriteAt": true, "ReadFrom": true}

// effectOn is what label l of a rule of os.File's method m is where the method runs on value a: a write to the file that is the
// process's standard output or standard error (os.Stdout, os.Stderr) is a log write, as a print to it is
// (model.LabelLog), and touches no file of the program's choice. Any other label, method or value keeps l.
func (w *walk) effectOn(l model.LabelKind, a ast.Expr, m string) model.LabelKind {
	if l != model.LabelFile || a == nil || !streamWrites[m] {
		return l
	}
	var id *ast.Ident
	switch x := ast.Unparen(a).(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		id = x.Sel
	default:
		return l
	}
	v, ok := w.info.Uses[id].(*types.Var)
	if ok && v.Pkg() != nil && v.Pkg().Path() == "os" && v.Parent() == v.Pkg().Scope() && (v.Name() == "Stdout" || v.Name() == "Stderr") {
		return model.LabelLog
	}
	return l
}
