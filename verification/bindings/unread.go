package bindings

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
)

// unread are the answers of the graph as they count for code of one language and class. A file that could not be read lacks in every
// list of the graph, whoever is asked about; but it can say something only of code that may call what is in it, or be called from there.
// Nothing in the application calls a test, and a call into another language is a gap of its own where it is made. So the gaps at such
// files are left out before anything is made of an answer, and the answer says which these were.
type unread struct {
	is  file // one file of that code
	mu  sync.Mutex
	why map[string]string // of a file or a unit that a gap is at, why it does not count; "" where it does
}

// leftOut is the name under which an answer says what was left out of its gaps (list.LeftOut).
const leftOut = "leftOut"

// gapLists are the names under which an answer has the gaps of something, with that which says that there are none.
var gapLists = map[string]string{"gaps": "complete", "calleeGaps": "calleeComplete"}

// through is what asks and leaves these gaps out.
func (u *unread) through(ask Ask) Ask {
	return func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
		text, err := ask(ctx, document, operation, variables)
		if err != nil || !bytes.Contains(text, []byte(`aps":[{`)) && !bytes.Contains(text, []byte(onlyOthers+`":["`)) {
			return text, err
		}
		d := json.NewDecoder(bytes.NewReader(text))
		d.UseNumber()
		var all any
		if err := d.Decode(&all); err != nil {
			return nil, fmt.Errorf("the answer to %s: %w", operation, err)
		}
		if err := u.leaveOut(ctx, ask, all); err != nil {
			return nil, err
		}
		return json.Marshal(all)
	}
}

func (u *unread) leaveOut(ctx context.Context, ask Ask, in any) error {
	switch in := in.(type) {
	case []any:
		for _, v := range in {
			if err := u.leaveOut(ctx, ask, v); err != nil {
				return err
			}
		}
	case map[string]any:
		restsOnOthers(ctx, takesForWhole(in))
		for _, v := range in {
			if err := u.leaveOut(ctx, ask, v); err != nil {
				return err
			}
		}
		for list, whole := range gapLists {
			gaps, _ := in[list].([]any)
			var stay []any
			said, others := map[string]bool{}, 0
			for _, g := range gaps {
				if all := takenAt(in, list, g); len(all) > 0 {
					restsOnOthers(ctx, all)
					others++
					continue
				}
				why, err := u.gap(ctx, ask, g)
				if err != nil {
					return err
				}
				if why == "" {
					stay = append(stay, g)
				} else {
					said[why] = true
				}
			}
			if len(said) == 0 && others == 0 {
				continue
			}
			in[list] = stay
			if len(said) > 0 {
				in[leftOut] = slices.Sorted(maps.Keys(said))
			}
			if len(stay) == 0 {
				in[whole] = true
			}
		}
	}
	return nil
}

// gap is why the gap does not count, "" where it does. One of a whole file is at its line 0, and one of a whole unit is at no place.
func (u *unread) gap(ctx context.Context, ask Ask, g any) (string, error) {
	var is gap
	if err := readAgain(g, &is); err != nil {
		return "", fmt.Errorf("a gap: %w", err)
	}
	return u.gapAt(ctx, ask, is.Kind, is.Place, is.At)
}

func (u *unread) gapAt(ctx context.Context, ask Ask, kind, place, at string) (string, error) {
	path, ofFile := strings.CutSuffix(place, ":0")
	key := path
	switch {
	case ofFile:
	case place != "":
		return "", nil
	case at != "":
		key = "unit " + at
	default:
		key = "any " + kind
	}
	u.mu.Lock()
	why, known := u.why[key]
	u.mu.Unlock()
	if known {
		return why, nil
	}
	var err error
	switch {
	case ofFile:
		var of file
		of, err = fileAt(ctx, ask, path)
		why = u.apart([]file{of})
	case at != "":
		var of []file
		of, err = unitAt(ctx, ask, at)
		why = u.apart(of)
	default:
		why, err = u.anyOf(ctx, ask, kind)
	}
	if err != nil {
		return "", err
	}
	u.mu.Lock()
	u.why[key] = why
	u.mu.Unlock()
	return why, nil
}

// anyOf is why a gap of the kind does not count that says neither where it is nor of what: none does of all that the graph has of
// that kind.
func (u *unread) anyOf(ctx context.Context, ask Ask, kind string) (string, error) {
	var data struct {
		Files struct {
			Gaps []gap `json:"gaps"`
		} `json:"files"`
	}
	if err := read(ctx, ask, "absent", map[string]string{}, &data); err != nil {
		return "", fmt.Errorf("what could not be read: %w", err)
	}
	var all []string
	for _, g := range data.Files.Gaps {
		if g.Kind != kind || g.At == "" && g.Place == "" {
			continue
		}
		why, err := u.gapAt(ctx, ask, g.Kind, g.Place, g.At)
		if err != nil || why == "" {
			return "", err
		}
		if !slices.Contains(all, why) {
			all = append(all, why)
		}
	}
	return strings.Join(all, "; "), nil
}

// apart is why nothing of what could not be read counts, "" where some of it may, or where nothing is known of it.
func (u *unread) apart(of []file) string {
	own, _ := Of(Classes, u.is.Class)
	why := ""
	for _, f := range of {
		class, _ := Of(Classes, f.Class)
		switch {
		case class.Uncalled && !own.Uncalled:
			why = "files could not be read. " + class.Means
		case f.Language != "" && u.is.Language != "" && f.Language != u.is.Language:
			why = "files of another language than " + u.is.Language + " could not be read: a call into them is a gap where it is made"
		default:
			return ""
		}
	}
	return why
}

// file is what the graph says of a file; without a class or a language where it says none.
type file struct {
	Path     string `json:"path"`
	Class    string `json:"class"`
	Language string `json:"language"`
}

func fileAt(ctx context.Context, ask Ask, path string) (file, error) {
	var data struct {
		Files list[file] `json:"files"`
	}
	if err := read(ctx, ask, "file", map[string]string{"file": path}, &data); err != nil {
		return file{}, fmt.Errorf("what the file %s is: %w", path, err)
	}
	for _, f := range data.Files.Rows {
		if f.Path == path {
			return f, nil
		}
	}
	return file{}, nil
}

// unitAt has the language of the units of this name, none where there are none.
func unitAt(ctx context.Context, ask Ask, name string) (out []file, err error) {
	var data struct {
		Units list[struct {
			Name     string `json:"name"`
			Language string `json:"language"`
		}] `json:"units"`
	}
	if err := read(ctx, ask, "units", map[string]string{}, &data); err != nil {
		return nil, fmt.Errorf("what the unit %s is: %w", name, err)
	}
	for _, u := range data.Units.Rows {
		if u.Name == name {
			out = append(out, file{Language: u.Language})
		}
	}
	return out, nil
}
