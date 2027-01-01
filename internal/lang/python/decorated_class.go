package python

// What a decorated class's name stands for. A class is always declared; its name holds what the decorators return
// (Python Language Reference, "Class definitions"). A decorator documented to return the class it is handed, or a new class
// of the same name, bases and members, leaves the name the class (classSame); it may write methods into the class that its
// body does not show. After any other the name is not known to be the class (kDynamic).

// classDecorator is what is documented of a decorator that leaves a class's name the class: plain where the name itself is the
// decorator (@dataclass), made where a call of it is (@dataclass(frozen=True)), and the methods it may write, none over one
// the class's own body defines.
type classDecorator struct {
	plain, made bool
	writes      map[string]bool
}

// dataMethods are the methods dataclasses.dataclass and attrs write into a class from its fields.
var dataMethods = map[string]bool{"__init__": true, "__repr__": true, "__eq__": true, "__ne__": true, "__hash__": true, "__lt__": true,
	"__le__": true, "__gt__": true, "__ge__": true, "__setattr__": true, "__delattr__": true, "__getstate__": true, "__setstate__": true,
	"__replace__": true, "__attrs_init__": true}

// orderings are the methods functools.total_ordering completes a class with.
var orderings = map[string]bool{"__lt__": true, "__le__": true, "__gt__": true, "__ge__": true}

// classSame are those decorators:
//
//   - dataclasses.dataclass: "returns the same class that it is called on; no new class is created"; with slots=True a new
//     class of the same name, bases and members;
//   - functools.total_ordering: sets the missing orderings on the class and returns it;
//   - typing (and typing_extensions) final, runtime_checkable: each sets an attribute and returns its argument;
//   - django's method_decorator(d, name="m") on a class: puts d around the class's method m and returns the class;
//   - attrs' define, mutable, frozen and attr.s, attrs, dataclass: the class, or with slots a new one of the same members.
var classSame = map[string]classDecorator{
	"dataclasses.dataclass": {true, true, dataMethods}, "functools.total_ordering": {true, false, orderings},
	"django.utils.decorators.method_decorator": {made: true, writes: map[string]bool{"dispatch": true}},
	"typing.final": {plain: true}, "typing_extensions.final": {plain: true},
	"typing.runtime_checkable": {plain: true}, "typing_extensions.runtime_checkable": {plain: true},
	"attrs.define": {true, true, dataMethods}, "attrs.mutable": {true, true, dataMethods}, "attrs.frozen": {true, true, dataMethods},
	"attr.define": {true, true, dataMethods}, "attr.mutable": {true, true, dataMethods}, "attr.frozen": {true, true, dataMethods},
	"attr.s": {true, true, dataMethods}, "attr.attrs": {true, true, dataMethods}, "attr.dataclass": {true, true, dataMethods},
}

// classStaysItself reports class statement n of module m, bound once, whose every decorator leaves its name the class
// (classSame), and the methods they may write into it. specs are m's import statements, as for a def (staysItself).
func classStaysItself(m *module, specs func() map[string][]importSpec, n *Node) (writes map[string]bool, same bool) {
	for _, d := range n.List("decorator_list") {
		_, made := decoratorHead(d)
		k, ok := classSame[decoratorPath(m, specs(), d)]
		if !ok || made && !k.made || !made && !k.plain {
			return nil, false
		}
		for name := range k.writes {
			if writes == nil {
				writes = map[string]bool{}
			}
			writes[name] = true
		}
	}
	return writes, true
}
