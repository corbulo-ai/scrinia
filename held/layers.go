package held

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Layer names the calls of a program that are a layer over its store: an adapter of its own, or an object mapper that no rule describes.
type Layer struct {
	// Call is the name of what is called, by its last parts: "Adapter.deleteMany". "*" is any text without a separator.
	Call string `json:"call"`
	// Mode is what the call does: Read, Insert, Update or Delete.
	Mode string `json:"mode"`
	// Table is where the call has the name of the table: an argument, by its number from 0 or by its keyword, and the way into it:
	// "0", "table", "0.model".
	Table string `json:"table"`
	// Keys is where it has the fields that choose the rows: "0.where[].field" is the property field of each element of the list where;
	// "1.*" are the names of the properties of the second argument. "" for none.
	Keys string `json:"keys,omitempty"`
	// Fields is where it has the fields that are written, or that are read.
	Fields string `json:"fields,omitempty"`
}

var layerModes = map[string]model.StoreMode{"Read": model.StoreModeRead, "Insert": model.StoreModeInsert, "Update": model.StoreModeUpdate, "Delete": model.StoreModeDelete}

// ReadLayers reads a file of layers: {"store": [{"call": "Adapter.deleteMany", "mode": "Delete", "table": "0.model", "keys": "0.where[].field"}]}.
func ReadLayers(text []byte) ([]Layer, error) {
	var file struct {
		Store []Layer `json:"store"`
	}
	d := json.NewDecoder(bytes.NewReader(text))
	d.DisallowUnknownFields()
	if err := d.Decode(&file); err != nil {
		return nil, fmt.Errorf("it is no list of layers: %w", err)
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("it has more than one list of layers")
	}
	if len(file.Store) == 0 {
		return nil, errors.New(`it names no layer: want {"store": [{"call": …, "mode": …, "table": …}]}`)
	}
	_, err := storeLayers(file.Store)
	return file.Store, err
}

// storeLayers reads layers as the graph is held with them. An error says which is wrong, and how.
func storeLayers(ls []Layer) ([]memgraph.StoreLayer, error) {
	out := make([]memgraph.StoreLayer, len(ls))
	for i, l := range ls {
		if strings.Trim(l.Call, "*. ") == "" {
			return nil, fmt.Errorf("call %q: want the name of what is called, as in Adapter.deleteMany", l.Call)
		}
		mode, ok := layerModes[l.Mode]
		if !ok {
			return nil, fmt.Errorf("call %s: mode %q: want Read, Insert, Update or Delete", l.Call, l.Mode)
		}
		out[i] = memgraph.StoreLayer{Call: l.Call, Mode: mode, Name: regexp.MustCompile(`(^|[./:])` + strings.ReplaceAll(regexp.QuoteMeta(l.Call), `\*`, `[^./:]*`) + `$`)}
		var err error
		for _, p := range []struct {
			to   **memgraph.LayerPath
			text string
		}{{&out[i].Table, l.Table}, {&out[i].Keys, l.Keys}, {&out[i].Fields, l.Fields}} {
			if *p.to, err = layerPath(p.text); err != nil {
				return nil, fmt.Errorf("call %s: %w", l.Call, err)
			}
		}
		if out[i].Table == nil {
			return nil, fmt.Errorf("call %s: want where the call has its table, as in 0.model", l.Call)
		}
	}
	return out, nil
}

// layerPart is one part of a path between its dots: a name, or *, and [] for each list it goes into.
var layerPart = regexp.MustCompile(`^(\*|[\pL\pN_$-]+)((?:\[\])*)$`)

// layerPath reads a path: "1" is the second argument, "model" the one given by that keyword; "0.where[].field" is the property field of each
// element of the list in the property where of the first; "0.data.*" are the names of the properties of data. "" is none.
func layerPath(text string) (*memgraph.LayerPath, error) {
	if text == "" {
		return nil, nil
	}
	p := &memgraph.LayerPath{Argument: -1}
	for i, part := range strings.Split(text, ".") {
		m := layerPart.FindStringSubmatch(part)
		switch {
		case m == nil || i == 0 && m[1] == "*":
			return nil, fmt.Errorf("the path %q: want an argument's number or keyword, then property names, as in 0.where[].field", text)
		case len(p.Steps) > 0 && p.Steps[len(p.Steps)-1].Names:
			return nil, fmt.Errorf("the path %q: * is the names of the properties there, so it stands last", text)
		case i > 0:
			p.Steps = append(p.Steps, memgraph.LayerStep{Property: m[1], Names: m[1] == "*"})
		default:
			if n, err := strconv.Atoi(m[1]); err == nil {
				p.Argument = n
			} else {
				p.Keyword = m[1]
			}
		}
		for range strings.Count(m[2], "[]") {
			if len(p.Steps) > 0 && p.Steps[len(p.Steps)-1].Names {
				return nil, fmt.Errorf("the path %q: * is the names of the properties there, so it stands last", text)
			}
			p.Steps = append(p.Steps, memgraph.LayerStep{Each: true})
		}
	}
	return p, nil
}
