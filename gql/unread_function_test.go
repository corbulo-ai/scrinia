package gql_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestFunction_ofAFileNotRead: a function that is not found while a file was not read is not said to be absent: the answer is not complete
// and names the file, and one that asks for the function alone is told so. One that is found, or not found where all was read, is as before.
func TestFunction_ofAFileNotRead(t *testing.T) {
	read := "class Door\n  def turn = 1\nend\n"
	h := heldfixture.HoldRuby(t, map[string]string{"door.rb": read, "another.rb": "class Another\n  def (\n", "window.rb": "class Window\n  def shut(\n"})
	require.NotEmpty(t, h.Failed)
	asked := func(h *heldfixture.Held, name, fields string) ([]string, string) {
		hints, data := hinted(t, gql.Config{Reader: h.Reader, Session: newSession(t)}, `{ function(name: "`+name+`") { function { name } `+fields+` } }`)
		return hints, string(data["function"])
	}
	hints, data := asked(h, "Window.shut", "complete gaps { place }")
	require.Contains(t, data, `"complete":false`)
	require.Contains(t, data, "window.rb")
	require.Len(t, hints, 1)
	hints, _ = asked(h, "Window.shut", "")
	require.Equal(t, []string{"function: not found, but 2 files were not read, and it may be there: window.rb, another.rb. `gaps { place read }` says why"}, hints)
	hints, _ = asked(h, "Door.turn", "")
	require.Empty(t, hints)

	whole := heldfixture.HoldRuby(t, map[string]string{"door.rb": read})
	hints, data = asked(whole, "Window.shut", "complete")
	require.Empty(t, hints)
	var got struct{ Complete bool }
	require.NoError(t, json.Unmarshal([]byte(data), &got))
	require.True(t, got.Complete)
}

// TestLists_ofAFileNotRead: an empty list of types, tables, routes, fields or functions is not complete while a file was not read.
func TestLists_ofAFileNotRead(t *testing.T) {
	h := heldfixture.HoldRuby(t, map[string]string{"door.rb": "class Door\n  def turn = 1\nend\n", "widget.rb": "class WidgetsController\n  def (\n"})
	require.NotEmpty(t, h.Failed)
	for _, asked := range []string{`types(named: "Widget")`, `collections(named: "widgets")`, `routes(prefix: "/widgets")`, `fields(named: "Widget.name")`, `functions(named: "Widget.save")`} {
		_, data := hinted(t, gql.Config{Reader: h.Reader, Session: newSession(t)}, `{ l: `+asked+` { total complete gaps { place } } }`)
		require.Contains(t, string(data["l"]), `"total":0,"complete":false`, asked)
		require.Contains(t, string(data["l"]), "widget.rb", asked)
	}
}
