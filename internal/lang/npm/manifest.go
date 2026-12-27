package npm

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// DependencyFields are the package.json fields that declare dependencies, in the order their entries are read.
var DependencyFields = []string{"dependencies", "devDependencies", "peerDependencies", "optionalDependencies"}

// Ranges are the versions package.json v declares of its dependencies, by name: the first field's where several name one,
// an address in one without credentials. An entry that is no string is left out; a field that is no object is an error,
// with the entries read before it.
func Ranges(v *Value) (map[string]string, error) {
	out := map[string]string{}
	for _, field := range DependencyFields {
		d, ok := v.Get(field)
		if !ok {
			continue
		}
		if d.Kind != KindObject {
			return out, fmt.Errorf("%q is not an object", field)
		}
		for i, k := range d.Keys {
			if d.Vals[i].Kind == KindString {
				if _, seen := out[k]; !seen {
					out[k] = withheld.WithoutCredentials(d.Vals[i].Str)
				}
			}
		}
	}
	return out, nil
}

// Resolutions is package.json v's "resolutions" (BerryLock.Resolutions), nil when it has none.
func Resolutions(v *Value) map[string]string {
	r, ok := v.Get("resolutions")
	if !ok || r.Kind != KindObject {
		return nil
	}
	out := map[string]string{}
	for i, k := range r.Keys {
		if r.Vals[i].Kind == KindString {
			out[withheld.WithoutCredentials(k)] = withheld.WithoutCredentials(r.Vals[i].Str)
		}
	}
	return out
}
