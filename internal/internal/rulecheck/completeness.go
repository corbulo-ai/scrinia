package main

import (
	"fmt"
	"go/ast"

	"github.com/corbulo-ai/scrinia/internal/catalog/record"
)

// checkComplete reports result slots a complete rule leaves unstated: a slot is stated by a flow into it, an external
// source of it, a result row marked fresh, with a nil contract, an alias or a bound object, or, for an error or
// bool slot, by any result row. A value the library makes from no input and does not allocate (a zero-size struct in
// an interface) is stated by its nil contract; one of a type that can be neither nil nor fresh (a string the linker
// sets) by a bare result row, the only contract its type admits. A bare row of a slot that can be nil leaves it
// unstated. Without the declaration (reported by the declaration check) a slot's type is not known and any result row
// states it; a slot the declaration does not have is the signature check's.
func checkComplete(r record.Record, d decl) []string {
	s := r.Summary
	if s == nil || !s.Complete {
		return nil
	}
	var bad []string
	for k := 0; k < s.Results; k++ {
		var t slotType
		if d != nil {
			var ok bool
			if t, ok = d.slot(record.Endpoint{Kind: "res", Index: k}); !ok {
				continue
			}
		}
		stated := false
		for _, f := range s.Flows {
			stated = stated || f.To.Kind == "res" && f.To.Index == k
		}
		for _, x := range s.Externals {
			stated = stated || x.To.Kind == "res" && x.To.Index == k
		}
		for _, x := range s.Result {
			if x.Slot != k {
				continue
			}
			stated = stated || x.Fresh || x.Nil != "" || x.Alias != nil || x.Bound != nil || t == nil || t.errorOrBool() || plainValue(t)
		}
		if !stated {
			bad = append(bad, fmt.Sprintf("complete rule leaves result %d unstated", k))
		}
	}
	return bad
}

// plainValue reports a result type that can be neither nil nor hold a pointer (a string, a number): no fresh and no
// nil contract can be stated of it.
func plainValue(t slotType) bool {
	return t.nilable() == no && t.pointerLike() == no
}

func errorOrBool(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && (id.Name == "error" || id.Name == "bool")
}
