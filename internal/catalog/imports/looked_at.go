package imports

import "strings"

// lookedAt are the functions of a language's own library that call none but the language's own methods of what they are given (the text of a
// value, its length, its hash), by package.
var lookedAt = map[string]map[string]bool{
	// https://docs.python.org/3/library/functions.html
	"py:builtins": {"isinstance": true, "issubclass": true, "id": true, "type": true, "callable": true, "hasattr": true, "len": true, "hash": true,
		"repr": true, "str": true, "bool": true, "int": true, "float": true, "print": true, "format": true, "ascii": true, "iter": true, "next": true,
		"list": true, "tuple": true, "set": true, "frozenset": true, "enumerate": true, "zip": true, "reversed": true, "sum": true, "any": true,
		"all": true, "abs": true, "super": true},
	// TypeScript's own declarations (lib.es5, es2015.core, es2022.object, dom): those whose result has nothing of what they are given in it.
	// Object.freeze, assign, values and entries give the object or its parts back. Some call methods of the object all the same, by names
	// of the language (toJSON, toString, valueOf, [inspect.custom]): the front end states those on their declarations (model.DeclLanguageCalls).
	"globalThis": {"String": true, "Number": true, "Boolean": true, "ArrayConstructor.isArray": true,
		"ObjectConstructor.keys": true, "ObjectConstructor.getOwnPropertyNames": true, "ObjectConstructor.getOwnPropertySymbols": true,
		"ObjectConstructor.hasOwn": true, "ObjectConstructor.is": true, "ObjectConstructor.isFrozen": true, "ObjectConstructor.isSealed": true,
		"ObjectConstructor.isExtensible": true, "NumberConstructor.isFinite": true, "NumberConstructor.isInteger": true,
		"NumberConstructor.isNaN": true, "NumberConstructor.isSafeInteger": true, "Console.assert": true, "Console.debug": true, "Console.dir": true,
		"Console.dirxml": true, "Console.error": true, "Console.group": true, "Console.groupCollapsed": true, "Console.info": true,
		"Console.log": true, "Console.table": true, "Console.timeLog": true, "Console.trace": true, "Console.warn": true},
}

// lookedAtFirst are those that call a function they are given beside it: of the first argument alone they call no method.
var lookedAtFirst = map[string]map[string]bool{
	"globalThis": {"JSON.stringify": true}, // its replacer is called
}

// LookedAt reports whether function name of package pkg (with the type it is declared in: Console.log) calls no method by a name of the
// program's on what it is given; first: on its first argument, what it is given beside it aside.
func LookedAt(pkg, name string) (all, first bool) {
	return lookedAt[pkg][name], lookedAtFirst[pkg][name]
}

// GivesNothingBack reports whether the functions of package pkg that LookedAt knows have a result with nothing of what it is given in it, at any
// depth: so of TypeScript's. Python's list, iter and zip give back what the value they are given holds.
func GivesNothingBack(pkg string) bool { return pkg == "globalThis" }

// languageCalls are the names of the methods that JavaScript calls itself: by JSON.stringify, the conversions to a string and to a number, and await.
var languageCalls = map[string]bool{"toJSON": true, "toString": true, "toLocaleString": true, "valueOf": true, "then": true}

// LanguageCalls reports whether JavaScript calls a method of this name itself.
func LanguageCalls(name string) bool { return languageCalls[name] }

// proxyTraps are the methods that a Proxy calls on its handler (ProxyHandler in lib.es2015.proxy).
var proxyTraps = []string{"apply", "construct", "defineProperty", "deleteProperty", "get", "getOwnPropertyDescriptor", "getPrototypeOf", "has",
	"isExtensible", "ownKeys", "preventExtensions", "set", "setPrototypeOf"}

// CallsAlone are the methods that function name of package pkg (with the type it is declared in) calls on its argument at position at, counted
// from 0, where its declaration says that it calls no other: nil where that is not said.
func CallsAlone(pkg, name string, at int) []string {
	switch {
	case pkg != "globalThis" || at != 1:
		return nil
	case name == "Proxy.constructor":
		return proxyTraps
	case strings.HasSuffix(name, ".addEventListener"), strings.HasSuffix(name, ".removeEventListener"): // of EventTarget and all that are one (EventListenerObject in lib.dom)
		return []string{"handleEvent"}
	}
	return nil
}
