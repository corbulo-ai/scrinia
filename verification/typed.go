package verification

import (
	"errors"
	"fmt"
	"reflect"
)

// member is a member of an object of the graph that the code itself reads. That the document does not ask it is kept
// apart from its null, and null from the zero value of T.
type member[T any] struct {
	asked bool
	value *T // null: nil
}

// The objects of the graph the code reads itself; all else it reads by the ways a row gives.
type (
	// identified is any object that may be a place.
	identified struct {
		ID member[string] `json:"id"`
	}
	// function is what a place's functions are called, and written in.
	function struct {
		Name     member[string] `json:"name"`
		Language member[string] `json:"language"`
	}
	located struct {
		Place member[string] `json:"place"`
	}
	// placed is a function, and where it is declared.
	placed struct {
		Name  member[string] `json:"name"`
		Place member[string] `json:"place"`
	}
	// coverage is what the graph looks for in a language.
	coverage struct {
		Language       member[string] `json:"language"`
		Effects        member[[]any]  `json:"effects"`
		Recorded       member[bool]   `json:"recorded"`
		Events         member[[]any]  `json:"events"`
		EventsRecorded member[bool]   `json:"eventsRecorded"`
	}
	// reach is what a function says of the impact of what is in it.
	reach struct {
		FileClass member[string] `json:"fileClass"`
		Reached   member[bool]   `json:"reached"`
		TestOnly  member[bool]   `json:"testOnly"`
	}
	sourceFile struct {
		Path     member[string] `json:"path"`
		Class    member[string] `json:"class"`
		Language member[string] `json:"language"`
	}
	group struct {
		Key   member[string]  `json:"key"`
		Count member[float64] `json:"count"`
	}
	gap struct {
		Kind   member[string] `json:"kind"`
		Reason member[string] `json:"reason"`
	}
)

// typed reads the object p as a T, a struct of members alone. A member the document does not ask is an error.
func typed[T any](p map[string]any) (T, error) {
	out, err := partly[T](p)
	if err != nil {
		return out, err
	}
	return out, allAsked(out)
}

// partly is typed where a member may be one the document does not ask.
func partly[T any](p map[string]any) (T, error) {
	var out T
	into := reflect.ValueOf(&out).Elem()
	for i := range into.NumField() {
		name := into.Type().Field(i).Tag.Get("json")
		v, asked := p[name]
		if !asked {
			continue
		}
		if err := into.Field(i).Addr().Interface().(interface{ set(v any) error }).set(v); err != nil {
			return out, fmt.Errorf("%s: %w", name, err)
		}
	}
	return out, nil
}

// allAsked reports the members of the struct v that the document does not ask.
func allAsked(v any) error {
	var err error
	of := reflect.ValueOf(v)
	for i := range of.NumField() {
		if !of.Field(i).Interface().(interface{ isAsked() bool }).isAsked() {
			err = errors.Join(err, fmt.Errorf("the document does not ask %s", of.Type().Field(i).Tag.Get("json")))
		}
	}
	return err
}

func (m member[T]) isAsked() bool { return m.asked }

func (m *member[T]) set(v any) error {
	m.asked = true
	if v == nil {
		return nil
	}
	if r, ok := v.(refused); ok {
		return r
	}
	value, ok := v.(T)
	if !ok {
		return fmt.Errorf("%v is not of the type %T", v, value)
	}
	m.value = &value
	return nil
}

// or is the value, or other where it is null.
func (m member[T]) or(other T) T {
	if m.value == nil {
		return other
	}
	return *m.value
}

// is reports whether the value is v: null is no value.
func is[T comparable](m member[T], v T) bool { return m.value != nil && *m.value == v }
