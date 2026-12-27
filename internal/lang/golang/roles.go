package golang

import (
	"go/ast"
	"strings"
	"unicode"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// testRoles are the go test runner's entry prefixes and the role each gives.
var testRoles = []struct {
	prefix string
	role   model.CallableRole
}{{"Test", model.RoleTestEntry}, {"Benchmark", model.RoleBenchmark}, {"Fuzz", model.RoleFuzz}, {"Example", model.RoleExample}}

// role is the role of a function declaration of this file: a test, benchmark, fuzz target or example of a test
// file (a function whose name is the prefix, or the prefix and a name not starting lower-case: TestX, Test, but
// not Testify), main.main outside a test file, an init function.
func (d *declTrans) role(fd *ast.FuncDecl, kind model.CallableKind) model.CallableRole {
	name := fd.Name.Name
	switch {
	case kind == model.CallableInitFunc:
		return model.RoleInit
	case kind != model.CallableFunction:
		return model.RoleNone
	case d.fb.Fragment().Header.Class == model.CodeClassTest:
		for _, r := range testRoles {
			if rest, ok := strings.CutPrefix(name, r.prefix); ok && (rest == "" || !unicode.IsLower(rune(rest[0]))) {
				return r.role
			}
		}
	case name == "main" && d.f.Name.Name == "main":
		return model.RoleMain
	}
	return model.RoleNone
}
