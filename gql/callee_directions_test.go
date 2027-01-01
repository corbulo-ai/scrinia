package gql_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestOpsByCallee_asCalleeSays: a call that lists a function among its callees is among the calls that the function's name finds, and no other is: for a
// function that a library runs, a method that printing runs, and one of the program's types behind a library's interface.
func TestOpsByCallee_asCalleeSays(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n\nrequire github.com/labstack/echo/v4 v4.11.4\n", "main.go": `package main

import (
	"fmt"
	"slices"

	"github.com/labstack/echo/v4"
)

func less(a, b int) int { return a - b }

type bad struct{}

func (bad) Error() string { return "" }

type box struct{ E bad }

type safe struct{ echo.Context }

func (s safe) Param(name string) string { return "" }

func h(c echo.Context) error { c.Param("a"); return nil }

func main() {
	slices.SortFunc([]int{1}, less)
	fmt.Println(bad{})
	fmt.Printf("%v", box{})
	fmt.Println(1)
	e := echo.New()
	e.GET("/", h)
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc { return func(c echo.Context) error { return next(safe{c}) } })
}
`})
	require.Empty(t, h.Failed)
	var all struct {
		Ops struct {
			Rows []struct {
				Place  string
				Callee []struct{ Name string }
			}
		}
	}
	askHeld(t, h, `{ ops(op: [Call], in: "main.go") { rows(first: 200) { place callee { name } } } }`, &all)
	for _, name := range []string{"example.com/m.less", "example.com/m.bad.Error", "example.com/m.safe.Param"} {
		var want []string
		for _, o := range all.Ops.Rows {
			for _, c := range o.Callee {
				if c.Name == name {
					want = append(want, o.Place)
				}
			}
		}
		require.NotEmpty(t, want, name)
		var got struct {
			Ops struct{ Rows []struct{ Place string } }
		}
		askHeld(t, h, `{ ops(op: [Call], callee: ["`+name+`"]) { rows(first: 200) { place } } }`, &got)
		var found []string
		for _, o := range got.Ops.Rows {
			found = append(found, o.Place)
		}
		assert.ElementsMatch(t, want, found, name)
	}
}
