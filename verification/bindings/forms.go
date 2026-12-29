package bindings

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/verification/model"
)

const noCollection = "The value is no collection, or its form does not say that it is one."

var typeForms = of(TypeForms,
	Binding{Entry: "Slice", Means: "The elements have the numbers from 0 on.", Unsaid: "whether it keeps its length: no fact of the language says it yet", Form: model.SameObject, Numbered: true},
	Binding{Entry: "Array", Means: "The elements have the numbers from 0 on, and there are as many as when it was made.", Numbered: true, Follows: []Follow{KeepsLength}},
	Binding{Entry: "Map", Means: "The elements are found by a key, which need not be a number."},
	Binding{Entry: "Tuple", Means: "There are as many parts as the type says, each with a type of its own."},
	Binding{Entry: "Chan", Means: noCollection},
	Binding{Entry: "Func", Means: noCollection, IsFunction: true},
	Binding{Entry: "Struct", Means: noCollection},
	Binding{Entry: "Interface", Means: noCollection},
	Binding{Entry: "Named", Means: noCollection},
	Binding{Entry: "Pointer", Means: noCollection},
	Binding{Entry: "Param", Means: noCollection},
	Binding{Entry: "Instance", Means: noCollection},
	Binding{Entry: "Union", Means: noCollection},
	Binding{Entry: "Intersection", Means: noCollection},
	Binding{Entry: "Literal", Means: noCollection},
	Binding{Entry: "Meta", Means: noCollection},
	Binding{Entry: "MemberType", Means: noCollection},
	Binding{Entry: "Variant", Means: noCollection},
	Binding{Entry: "Unresolved", Open: "of what type the value is", Form: model.AValue},
)

const byNumber = "The loop comes to every element, and the key of each is its number, from 0 on."

var iterSources = of(IterSources,
	Binding{Entry: "Slice", Means: byNumber, Numbered: true},
	Binding{Entry: "Array", Means: byNumber, Numbered: true},
	Binding{Entry: "ArrayPointer", Means: byNumber, Numbered: true},
	Binding{Entry: "String", Means: "The loop comes to every character, and the key of each is where it begins in the text, below the length.", Numbered: true},
	Binding{Entry: "Integer", Means: "The keys are the whole numbers from 0 on that are below the operand.", Counted: true},
	Binding{Entry: "IntegerRange", Means: "The keys are whole numbers one after the other.", Unsaid: "from which on, and whether the last one is the operand", Form: model.AValue},
	Binding{Entry: "Map", Means: "The loop comes to every key that the collection has, in no order."},
	Binding{Entry: "Channel", Means: "The loop takes what is received until the channel is closed."},
	Binding{Entry: "Function", Means: "The loop takes what the function hands out."},
	Binding{Entry: "Protocol", Means: "The loop takes what the object hands out when it is asked for the next."},
	Binding{Entry: "AsyncProtocol", Means: "The loop takes what the object hands out when it is asked for the next, and waits for each."},
	Binding{Entry: "Keys", Means: "The loop comes to the names of the members of the object."},
	Binding{Entry: "Unknown", Open: "what the loop goes over", Form: model.AValue},
)

// form is the line of what the type of the operation is made as: that of a text is a basic type, which has a name.
func (o *placed) form() Binding {
	if o.TypeForm == "" {
		line, _ := Of(BasicTypes, o.Type)
		return line
	}
	line, _ := Of(TypeForms, o.TypeForm)
	return line
}

// keepsLength says whether what the operation gives has the same number of elements as long as it exists: its form says it.
func (o *placed) keepsLength() bool {
	line := o.form()
	return line.Numbered && slices.Contains(line.Follows, KeepsLength)
}

// lengths are the numbers that a length may be: those of the type that the operators have that give one in this function. The graph
// gives no type to the length that a check asks for.
func (b *builder) lengths() model.Domain {
	var out []model.Domain
	for _, o := range b.ops {
		if line := o.line(); o.Op == "Operator" && line.Does == model.Length && !line.Room {
			if is := b.domain(o); is.Kind == model.Whole && !slices.ContainsFunc(out, is.Same) {
				out = append(out, is)
			}
		}
	}
	if len(out) == 1 {
		return out[0]
	}
	return unbounded
}

// length is how many elements the collection has when control is at the operation. Of one that keeps its length each is the same
// number, wherever it is asked. Of any other two are only that where it cannot be changed in between: a question of what is done
// with it.
func (b *builder) length(in, at *placed) int {
	v, is := b.value(in), b.lengths()
	if of := b.domain(at); at.Op == "Operator" && of.Kind == model.Whole {
		is = of
	}
	args, room := []int{v}, at.Op == "Operator" && at.line().Room
	switch {
	case room:
	case in.ArrayLength != nil && in.form().Numbered && is.Holds(strconv.Itoa(*in.ArrayLength)):
		return b.constant(is, strconv.Itoa(*in.ArrayLength))
	case in.keepsLength():
		return b.make(model.Value{Of: in.subject(), Does: model.Length, Is: is, Args: args, Open: model.None})
	}
	if made := b.ops[b.is.Values[v].Of.ID]; made != nil && made.line().Filled && made.failsBy(func(l Binding) bool { return l.Fails != nil && slices.Contains(l.Fails.Of, sizes) }) {
		if size := b.ops[made.first(sizes)]; size != nil { // what is made with a size that may be too small has as many elements
			args = append(args, b.value(size))
		}
	}
	open := b.openAt(because{model.SameLength, "whether it can get more or fewer elements while the program has it in this variable or field"}.open(model.SameObject, in.subject()), fmt.Sprint("length ", v))
	return b.add(model.Value{Of: at.subject(), Does: model.Length, Is: is, Args: args, Open: open}, "length at "+at.ID)
}
