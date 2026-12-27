package model

// EnumNames is one enum or bit set of the model with the name of each of its values: what a generation stores of
// the enums whose numbers it holds, so that a reader maps a stored number to its own value by name.
type EnumNames struct {
	Name  string   // the type's name
	Zero  any      // the type's zero value (its Go type identifies the columns that hold it)
	Bits  bool     // a bit set: Names is indexed by bit position
	Names []string // the value names without the type's prefix, indexed by value (an enum) or by bit position (a bit set; "" for a bit the set does not define)
}

// enumNames is the table Enums returns; the generated file fills it.
var enumNames []EnumNames

// Enums returns every enum and bit set of the model in declaration order.
func Enums() []EnumNames { return enumNames }
