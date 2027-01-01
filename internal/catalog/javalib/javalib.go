// Package javalib is the catalogue of what Java programs call most of libraries that are not the JDK's: Guava's Preconditions and SLF4J's
// loggers. That both call toString of what is put into a message is not stated. Each method has a rule by its full name as javac gives it, with its parameter
// types, and one by its name alone, as lang/java names a call by the file's imports where the library is not there.
package javalib

import (
	"slices"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the catalogue package.
var Package = &c.Package{ID: 380, Name: "javalib", Entries: entries()}

const (
	guava = "com.google.guava:guava 33.4 com/google/common/base/Preconditions.java"
	slf4j = "org.slf4j:slf4j-api 2.0.17 org/slf4j/Logger.java, LoggerFactory.java"
	jdk   = "Java 21 java.util.Objects"
)

func entries() []c.Entry {
	a0 := c.Arg(0)
	same := c.Summary{Params: 1, Variadic: true, NResults: 1, Panics: true, Flows: []c.Flow{{From: a0, To: c.Res(0), How: c.HowCopy}},
		Results: []c.Result{{Slot: 0, Alias: &a0, Nil: c.NilNever}}}
	index := same // checkElementIndex gives back the index, a number
	index.Results = nil
	flag := c.Summary{Params: 1, Variadic: true, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Nil: c.NilNever}}}
	var out []c.Entry
	add := func(pkg, class, source string, s c.Summary, names ...string) {
		for _, n := range names {
			own := s
			if _, in, ok := strings.Cut(strings.TrimSuffix(n, ")"), "("); ok {
				own.Variadic, own.Params = false, 0
				if in != "" {
					own.Params = uint8(strings.Count(in, ",") + 1)
				}
			}
			if own.Params == 0 && !own.Variadic && len(own.Flows) > 0 {
				continue
			}
			out = append(out, c.Rule(c.M("java:"+pkg, class, n), c.Entry{Source: source, Summary: &own}))
		}
	}
	const base = "com.google.common.base"
	add(base, "Preconditions", guava, c.Summary{Params: 1, Variadic: true, Complete: true, Panics: true}, slices.Concat(messages("checkArgument", "boolean"), messages("checkState", "boolean"))...)
	add(base, "Preconditions", guava, same, messages("checkNotNull", "java.lang.Object")...)
	add(base, "Preconditions", guava, index, "checkElementIndex", "checkElementIndex(int,int)", "checkElementIndex(int,int,java.lang.String)",
		"checkPositionIndex", "checkPositionIndex(int,int)", "checkPositionIndex(int,int,java.lang.String)")
	add("java.util", "Objects", jdk, same, "requireNonNull(java.lang.Object)", "requireNonNull(java.lang.Object,java.lang.String)",
		"requireNonNull(java.lang.Object,java.util.function.Supplier)")
	made := c.Summary{Params: 1, Variadic: true, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}
	add("org.slf4j", "LoggerFactory", slf4j, made, "getLogger", "getLogger(java.lang.Class)", "getLogger(java.lang.String)")
	const text, object, marker = "java.lang.String", "java.lang.Object", "org.slf4j.Marker"
	for _, level := range strings.Fields("trace debug info warn error") {
		names := []string{level}
		for _, in := range [][]string{{text}, {text, object}, {text, object, object}, {text, object + "[]"}, {text, "java.lang.Throwable"}} {
			names = append(names, level+"("+strings.Join(in, ",")+")", level+"("+strings.Join(append([]string{marker}, in...), ",")+")")
		}
		first := len(out)
		add("org.slf4j", "Logger", slf4j, c.Summary{Params: 1, Variadic: true, Complete: true}, names...)
		for i := range out[first:] {
			e := &out[first+i]
			e.Labels, e.Contract = []model.LabelKind{model.LabelLog}, true
		}
	}
	for _, level := range strings.Fields("Trace Debug Info Warn Error") {
		n := "is" + level + "Enabled"
		add("org.slf4j", "Logger", slf4j, flag, n, n+"()", n+"(org.slf4j.Marker)")
	}
	add("org.slf4j", "Logger", slf4j, flag, "getName", "getName()")
	return out
}

// messages are the overloads of a method of Preconditions: what it checks, then nothing, a message, or a template and what is put into it.
func messages(name, checks string) []string {
	const object, text = "java.lang.Object", "java.lang.String"
	out := []string{name}
	add := func(more ...string) {
		out = append(out, name+"("+strings.Join(append([]string{checks}, more...), ",")+")")
	}
	add()
	add(object)
	add(text, object+"[]")
	one := []string{"char", "int", "long", object}
	for _, a := range one {
		add(text, a)
		for _, b := range one {
			add(text, a, b)
		}
	}
	add(text, object, object, object)
	add(text, object, object, object, object)
	return out
}
