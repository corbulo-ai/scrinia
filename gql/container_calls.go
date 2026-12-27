package gql

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The images that programs and commands build, and the containers they start (query.ContainerCall).

// containerOf is a call, and the program or the command it is of.
type containerOf struct {
	of caller
	query.ContainerCall
}

func containersOf(of caller, calls []query.ContainerCall) []containerOf {
	out := make([]containerOf, 0, len(calls))
	for _, c := range calls {
		out = append(out, containerOf{of, c})
	}
	return out
}

// containersOfProgram are the calls of program p, and, of a step, those of its commands.
func containersOfProgram(p *query.Program) []containerOf {
	out := containersOf(caller{p.Name, p.Path, p.Line}, p.Containers)
	for _, c := range p.Commands {
		out = append(out, containersOf(ofCommand(&c), c.Containers)...)
	}
	return out
}

// containerCalls answers the calls that build an image, start a container or run a command in one. A question for one service, stage, image
// or container leaves out the calls of which that is not known: a gap says how many.
func (e *Engine) containerCalls(ctx context.Context, a map[string]any) (any, error) {
	ps, err := e.rn.rd.Programs(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the containers the programs and commands start: %w", err)
	}
	var all []containerOf
	for _, c := range ps.Unstarted() {
		all = append(all, containersOf(ofCommand(&c), c.Containers)...)
	}
	for i := range ps.Rows {
		all = append(all, containersOfProgram(&ps.Rows[i])...)
	}
	in, does, named := strArg(a, "in"), strArg(a, "does"), strArg(a, "named")
	var rows []containerOf
	open := 0
	for _, c := range all {
		if !strings.HasPrefix(c.Path, in) {
			continue
		}
		unsaid := false
		if does != "" && c.Does != does {
			if unsaid = c.Does == "Unknown"; !unsaid {
				continue
			}
		}
		if named != "" && c.Name != named && c.Of != named && c.Image != named {
			if !mayBe(&c.ContainerCall) {
				continue
			}
			unsaid = true
		}
		if unsaid {
			open++
			continue
		}
		rows = append(rows, c)
	}
	gaps := notFollowed(ps, in, ps.ImageContainers, "it builds an image, or starts or enters a container, and no list tells that of a command run in an image, nor of one make runs for what it prints")
	if open > 0 {
		gaps = append(gaps, buildGap("Configuration", "", fmt.Sprintf("%d more calls may be of these: what is asked for is not known of them (containerCalls without that argument)", open)))
		gaps[len(gaps)-1].vals["place"] = nil
	}
	return pagedList("ContainerCallList", rows, gaps, e.containerRow), nil
}

// mayBe reports a call of whose service, stage or image not all is known, so that it may be of any name; an image that no build here makes is
// none of the repository's.
func mayBe(c *query.ContainerCall) bool {
	return slices.ContainsFunc(c.Gaps, func(g query.ContainerGap) bool {
		switch g.Of {
		case "Does", "Files":
			return c.Of == ""
		case "Program":
			return c.Of == "" && g.Reason != "OutsideCode"
		case "Image":
			return c.Image == ""
		}
		return false
	})
}

func (e *Engine) containerRows(calls []containerOf) []*obj {
	out := []*obj{}
	for _, c := range calls {
		out = append(out, e.containerRow(c))
	}
	return out
}

func (e *Engine) containerRow(c containerOf) *obj {
	o := newObj("ContainerCall")
	o.vals["of"], o.vals["ofPlace"], o.vals["place"], o.vals["does"] = e.withoutKeys(c.of.text), fmt.Sprintf("%s:%d", c.of.path, c.of.line), fmt.Sprintf("%s:%d", c.Path, c.Line), c.Does
	o.vals["program"], o.vals["declared"], o.vals["image"], o.vals["name"] = nilIfEmpty(c.Of), nilIfEmpty(c.Declared), nilIfEmpty(c.Image), nilIfEmpty(c.Name)
	o.vals["runs"], o.vals["neededBy"] = nilIfEmpty(c.Runs), nilIfEmpty(c.For)
	files, sets, gaps := []*obj{}, []*obj{}, []*obj{}
	for _, f := range c.Files {
		x := newObj("ContainerFile")
		x.vals["path"], x.vals["use"] = f.Path, f.Use
		files = append(files, x)
	}
	for _, s := range c.Sets {
		x := newObj("ContainerVariable")
		x.vals["name"], x.vals["value"], x.vals["is"] = s.Name, nil, s.Is
		if s.Is == "Literal" || s.Value != "" {
			x.vals["value"] = s.Value
		}
		sets = append(sets, x)
	}
	for _, g := range c.Gaps {
		x := newObj("ContainerGap")
		x.vals["fact"], x.vals["reason"], x.vals["place"], x.vals["read"] = g.Of, g.Reason, g.Place, g.Read
		gaps = append(gaps, x)
	}
	o.vals["files"], o.vals["sets"], o.vals["gaps"] = files, sets, gaps
	return o
}
