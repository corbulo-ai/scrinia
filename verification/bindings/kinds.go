package bindings

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/corbulo-ai/scrinia/verification/model"
)

//go:embed kinds.json
var kindsFile []byte

//go:embed nothing.json
var nothingFile []byte

// kinds are the kinds of the graph's basic types, as their lines say, and of the types that it names for a literal where it
// gives no basic one (kinds.json): nothing else in it tells the number 0 from the text "0" there.
var kinds = func() map[string]model.Kind {
	out := map[string]model.Kind{}
	if err := json.Unmarshal(kindsFile, &out); err != nil {
		panic(fmt.Sprintf("kinds.json: %v", err))
	}
	for _, b := range Table() {
		if b.List == BasicTypes && b.Is != "" {
			out[b.Entry] = b.Is
		}
	}
	return out
}()

// nothings are the texts that the graph gives of a literal that is no value (nothing.json): it does not say of a literal
// what it is, and gives no type for one of these, or a declared one.
var nothings = func() []string {
	var out []string
	if err := json.Unmarshal(nothingFile, &out); err != nil {
		panic(fmt.Sprintf("nothing.json: %v", err))
	}
	return out
}()

// KindOf is the kind of the values of a type by its name in the graph; false where it says nothing of that.
func KindOf(typeName string) (model.Kind, bool) {
	k, ok := kinds[typeName]
	return k, ok
}
