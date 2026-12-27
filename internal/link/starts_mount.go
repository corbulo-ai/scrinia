package link

import (
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// startMount is a path of a container where something from outside its image is put: at target, from source, of the
// kind the file names ("" for none).
type startMount struct {
	target, source, kind startWord
}

// startMounts are the mounts a scope states, by the item of the list stating each, in order.
type startMounts struct {
	items []string
	by    map[string]*startMount
}

// add adds the word at key, below an item of the list (volumes[0].target), or the item itself (volumes[0]): one line,
// source:target:options, or a target alone.
func (m *startMounts) add(key string, w startWord) {
	item, member := key, ""
	if i := strings.LastIndexByte(key, ']'); i >= 0 {
		item, member = key[:i+1], strings.TrimPrefix(key[i+1:], ".")
	}
	if m.by == nil {
		m.by = map[string]*startMount{}
	}
	x := m.by[item]
	if x == nil {
		x = &startMount{}
		m.by[item], m.items = x, append(m.items, item)
	}
	switch member {
	case "":
		x.target, x.source = w, startWord{at: w.at}
		parts := strings.Split(w.text, ":")
		for i := len(parts) - 1; i >= 0; i-- {
			if path.IsAbs(parts[i]) {
				x.target.text, x.target.exact = parts[i], !shellline.Varies(parts[i])
				x.source.text = strings.Join(parts[:i], ":")
				break
			}
		}
		if name, _, _ := strings.Cut(key, "["); name == "tmpfs" { // the option of its own: what is there is empty at the start
			x.kind = startWord{text: "tmpfs", exact: true, at: w.at}
		}
	case "target":
		x.target = w
	case "source":
		x.source = w
	case "type":
		x.kind = w
	}
}

// over is what a mount of scope sc makes of the program at path at: hidden when it is not the image's file that runs,
// in doubt when it may not be. A directory of the machine, a file of it or an empty one hides what the image holds there;
// a volume with a name, or with none, starts with it, and keeps what an earlier image held.
func (m *startMounts) over(at string) (hidden *startGap, doubts []startGap) {
	for _, item := range m.items {
		x := m.by[item]
		if x.target.at.path == "" {
			continue // an item with no target states no path
		}
		if !x.target.exact {
			doubts = append(doubts, startGap{model.ReasonUnexpandedMacro, x.target.at, "whether what is mounted here takes the place of " + at})
			continue
		}
		if _, covers := below(at, path.Clean(x.target.text)); !covers {
			continue
		}
		outside := x.kind.text == "bind" || x.kind.text == "tmpfs"
		if s := x.source.text; x.kind.text == "" && s != "" {
			outside = strings.IndexByte("./~", s[0]) >= 0
		}
		if outside {
			return &startGap{model.ReasonOutsideCode, x.target.at, "the program " + at + ": what is mounted here, from outside the image, takes its place"}, nil
		}
		doubts = append(doubts, startGap{model.ReasonConfiguration, x.target.at, "whether " + at + " is this image's: the volume mounted here keeps what it held before"})
	}
	return nil, doubts
}

// brings is what a mount of a scope, stated in a file of directory dir of the checkout, puts at path at: a directory of the
// checkout is followed into it. mounted is false where what the image holds there stays. Of two mounts that cover the path
// the deeper one is what is there. doubts are the mounts that may take its place.
func (m *startMounts) brings(at, dir string, t *tree) (w startWay, mounted bool, doubts []startGap) {
	var of *startMount
	deepest, rel := "", ""
	for _, item := range m.items {
		x := m.by[item]
		if x.target.at.path == "" {
			continue // an item with no target states no path
		}
		if !x.target.exact {
			doubts = append(doubts, startGap{model.ReasonUnexpandedMacro, x.target.at, "whether what is mounted here takes the place of " + at})
			continue
		}
		to := path.Clean(x.target.text)
		if r, covers := below(at, to); covers && len(to) >= len(deepest) {
			of, deepest, rel = x, to, r
		}
	}
	if of == nil {
		return w, false, doubts
	}
	s := of.source.text
	switch {
	case of.kind.text == "tmpfs":
		return startWay{none: true, gap: startGap{model.ReasonConfiguration, of.target.at, at + ": what is mounted here is empty when the program starts"}}, true, doubts
	case of.kind.text != "bind" && (of.kind.text != "" || s == "" || strings.IndexByte("./~", s[0]) < 0):
		return w, false, append(doubts, startGap{model.ReasonConfiguration, of.target.at, "whether " + at + " is this image's: the volume mounted here keeps what it held before"})
	}
	gap := startGap{model.ReasonOutsideCode, of.target.at, at + ": what is mounted here is from outside the image, and the checkout does not hold it"}
	from := path.Join(dir, s)
	if s == "" || s[0] == '/' || s[0] == '~' || shellline.Varies(s) || !t.dirs[from] && !t.files[from] {
		return startWay{gap: gap}, true, doubts
	}
	if p := path.Join(from, rel); t.holds(p) {
		return startWay{found: true, file: t.files[p], source: p, places: []startPlace{of.target.at}}, true, doubts
	}
	return startWay{none: true, gap: gap}, true, doubts
}
