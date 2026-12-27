package link

import (
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// Names of images and services that lead to a program no rule follows yet: each is told where it would have been taken.

// stepImage is an image a step of a workflow has an action build: name holds for its name in full, where an expression stands for any text.
type stepImage struct {
	name *regexp.Regexp
	at   startPlace
}

// anyText stands for an expression in the name of an image.
const anyText = "\x01"

// stepImages are the images the steps of the workflows and actions read have an action build. One of which every part is an expression is left
// out: it may be any image, and says nothing of one.
func (x *starter) stepImages() []stepImage {
	if x.runner == nil {
		return nil
	}
	var out []stepImage
	of := func(st *startPart, read func(string) string) {
		uses, _, _ := strings.Cut(st.said[model.KeyRunUses].text, "@")
		for _, r := range x.runner.ImageInputs {
			w, given := st.inputs[r.Input]
			if !given || !strings.EqualFold(uses, r.Action) {
				continue
			}
			for text := range strings.FieldsFuncSeq(read(w.text), func(c rune) bool { return c == '\n' || c == ',' }) {
				if name := stepImageName(strings.TrimSpace(text), r.AnyTag); name != nil {
					out = append(out, stepImage{name, w.at})
				}
			}
		}
	}
	for _, j := range x.files.jobs {
		run := &jobRun{x: x, j: j}
		for _, st := range j.steps {
			of(st, func(text string) string { text, _ = run.expand(text, run.environment(st)); return text })
		}
	}
	for _, a := range x.files.acts {
		for _, st := range a.steps {
			of(st, func(text string) string { return text })
		}
	}
	slices.SortStableFunc(out, func(a, b stepImage) int {
		return cmp.Or(strings.Compare(a.at.path, b.at.path), cmp.Compare(a.at.line, b.at.line))
	})
	return out
}

// stepImageName is what the full names of the images text names match; nil where text states no part of the name.
func stepImageName(text string, anyTag bool) *regexp.Regexp {
	var b strings.Builder
	for {
		e, _, closed := shellline.NextExpression(text)
		if !closed {
			break
		}
		b.WriteString(text[:e.From] + anyText)
		text = text[e.To:]
	}
	b.WriteString(text)
	_, name, stated := strings.Cut(b.String(), "name=") // of a list of attributes
	if !stated {
		name = b.String()
	}
	if anyTag {
		name += ":" + anyText
	}
	if name = imageName(name); strings.Trim(name[:max(strings.LastIndexByte(name, ':'), 0)], anyText+"/.:") == "" {
		return nil
	}
	parts := strings.Split(name, anyText)
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	return regexp.MustCompile("^" + strings.Join(parts, ".*") + "$")
}

// byStep are the steps that have an action build an image of the name in full name, written text.
func (x *starter) byStep(text, name string) []startGap {
	var out []startGap
	for _, s := range x.byAction {
		if g := (startGap{model.ReasonNotBuilt, s.at, "what the image " + text + " holds: this step has an action build one of the name, or may, and what an action builds is not read"}); name != "" && s.name.MatchString(name) && !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out
}

// serviceAt says which service or container the host of address is the name of, "" for none known here.
func (r *scripter) serviceAt(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	host := u.Hostname()
	for _, c := range r.running {
		if c.name == host {
			return fmt.Sprintf("%s is a container started at %s:%d", host, c.at.path, c.at.line)
		}
	}
	for _, sc := range r.files.scopes {
		if sc.kind == model.DataScopeService && sc.name == host {
			return fmt.Sprintf("%s is a service of %s:%d", host, sc.at.path, sc.at.line)
		}
	}
	return ""
}
