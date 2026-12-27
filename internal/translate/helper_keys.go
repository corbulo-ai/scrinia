package translate

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// DuplicateKeyError is two declarations of one build unit with one stable key. Translate refuses the unit rather
// than let link merge them into one node (Identity: a member keys with its owner type; two declarations
// with one key are refused, never merged).
type DuplicateKeyError struct {
	Key           model.KeyHash
	First, Second string // "<file>: <kind> <name>" of each declaration
}

func (e *DuplicateKeyError) Error() string {
	return fmt.Sprintf("two declarations with stable key %x: %s and %s", e.Key[:8], e.First, e.Second)
}

// namedKinds are the declaration kinds other code names by stable key: link resolves symbols to them and stores
// their keys as nodes. Imports, parameters, result slots and type parameters are named through their callable or
// file, never by their own key.
var namedKinds = map[model.DeclKind]bool{model.DeclCallable: true, model.DeclField: true, model.DeclVariable: true,
	model.DeclTypeDecl: true}

// CheckDeclKeys returns a *DuplicateKeyError when two declarations of the named kinds in a build unit's files
// share a stable key; paths[i] is the path of files[i].
func CheckDeclKeys(files []*model.FileFragment, paths []string) error {
	seen := map[model.KeyHash]string{}
	for i, f := range files {
		d := &f.Decls
		for di, k := range d.Kind {
			if !namedKinds[k] {
				continue
			}
			name := ""
			if x := d.Name[di]; x != model.NoStr && int(x) < f.Strings.Len() {
				name = f.Strings.At(x)
			}
			at := fmt.Sprintf("%s: %v %s", paths[i], k, name)
			if first, ok := seen[d.Key[di]]; ok {
				return &DuplicateKeyError{Key: d.Key[di], First: first, Second: at}
			}
			seen[d.Key[di]] = at
		}
	}
	return nil
}
