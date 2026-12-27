package conformance

import (
	"go/types"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// notStored are the model types that are code-side helpers, never stored: builders, builder inputs, schema
// metadata and hash inputs. Every other exported type of the model is a stored record or a column element and
// must have a fixed-size, pointer-free layout. Generated view types (suffix View) are also helpers.
var notStored = map[string]string{
	"BodyBuilder":          "builder",
	"FileBuilder":          "builder",
	"UnitBuilder":          "builder",
	"SurfaceBuilder":       "builder",
	"SurfaceMethod":        "builder input",
	"Interner":             "builder helper (holds a map)",
	"OpHead":               "builder input",
	"TypeSpec":             "builder input",
	"MemberSpec":           "builder input",
	"Incoming":             "builder input and view result",
	"Succ":                 "builder input",
	"OpSchema":             "code-side op layout metadata",
	"OperandSlot":          "code-side op layout metadata",
	"Primitive":            "code-side catalogue metadata",
	"EnumNames":            "code-side enum metadata (what a generation's names section is written from)",
	"StableKey":            "hash input; KeyHash is what is stored",
	"SchemaStepSpec":       "builder input",
	"SchemaConstraintSpec": "builder input",
	"TypeKeys":             "hash helper (holds a memo map); KeyHash is what is stored",
}

// checkShape returns why t cannot be stored as typed columns read in place, or "".
func checkShape(t types.Type, inSlice bool) string {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch u.Kind() {
		case types.Uint8, types.Uint16, types.Uint32, types.Uint64, types.Int8, types.Int16, types.Int32, types.Int64:
			return ""
		}
		return "has basic type " + u.Name() + " (strings, bool and platform-width numbers are not fixed columns)"
	case *types.Array:
		return checkShape(u.Elem(), inSlice)
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if why := checkShape(u.Field(i).Type(), inSlice); why != "" {
				return "field " + u.Field(i).Name() + " " + why
			}
		}
		return ""
	case *types.Slice:
		if inSlice {
			return "is a slice inside a slice"
		}
		return checkShape(u.Elem(), true)
	}
	return "has a " + strings.TrimPrefix(sprintf("%T", t.Underlying()), "*types.") + " (not a fixed-size, pointer-free column)"
}

func TestStoredRecordShapes(t *testing.T) {
	_, model := loadTyped(t)
	scope := model.Scope()
	checked := 0
	for _, name := range scope.Names() {
		tn, ok := scope.Lookup(name).(*types.TypeName)
		if !ok || !tn.Exported() || tn.IsAlias() || strings.HasSuffix(name, "View") {
			continue
		}
		if _, skip := notStored[name]; skip {
			continue
		}
		checked++
		require.Empty(t, checkShape(tn.Type(), false), "model.%s", name)
	}
	require.Greater(t, checked, 80)
	for name := range notStored {
		require.NotNil(t, scope.Lookup(name), "notStored lists %s, which model no longer declares", name)
	}
}

func TestStoredRecordShapes_fire(t *testing.T) {
	str := types.Typ[types.String]
	u8 := types.Typ[types.Uint8]
	tests := []struct {
		name string
		typ  types.Type
		want string
	}{
		{"string column", types.NewSlice(str), "basic type string"},
		{"bag", types.NewMap(str, str), "Map"},
		{"pointer", types.NewPointer(u8), "Pointer"},
		{"slice of slices", types.NewSlice(types.NewSlice(u8)), "slice inside a slice"},
		{"platform int", types.Typ[types.Int], "basic type int"},
		{"fixed array", types.NewArray(u8, 16), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := checkShape(tt.typ, false)
			if tt.want == "" {
				require.Empty(t, got)
			} else {
				require.Contains(t, got, tt.want)
			}
		})
	}
}
