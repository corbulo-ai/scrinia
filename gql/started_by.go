package gql

import (
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// functionStarters are the programs and commands of the repository's files by the function they start, or have a test runner call.
type functionStarters struct {
	of   map[string][]starter // by the function's handle
	open int                  // those of which it is not known that they start nothing more
	ps   *query.Programs
}

type starter struct {
	program *query.Program
	command *query.StartedCommand
	through []string
	runner  bool // a test runner may call the function
}

// startersByFunction reads the starts of every program and command once for a document.
func (e *Engine) startersByFunction(ctx context.Context) (*functionStarters, error) {
	if e.starters != nil {
		return e.starters, nil
	}
	ps, err := e.rn.rd.Programs(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: what the programs of the configuration files start: %w", err)
	}
	s := &functionStarters{of: map[string][]starter{}, ps: ps}
	add := func(by starter, starts []query.ProgramStart, tests []query.TestRun, gaps []query.StartGap) {
		if len(gaps) > 0 {
			s.open++
		}
		for i := range starts {
			by.through = starts[i].Through
			s.of[starts[i].Function.Handle] = append(s.of[starts[i].Function.Handle], by)
		}
		by.runner = true
		for i := range tests {
			by.through = tests[i].Through
			for _, f := range tests[i].Functions {
				s.of[f.Handle] = append(s.of[f.Handle], by)
			}
		}
	}
	for i := range ps.Rows {
		p := &ps.Rows[i]
		add(starter{program: p}, p.Starts, p.Tests, p.StartGaps)
	}
	unstarted := ps.Unstarted()
	for i := range unstarted {
		c := &unstarted[i]
		add(starter{command: c}, c.Starts, c.Tests, c.StartGaps)
	}
	e.starters = s
	return s, nil
}

// startedBy are the programs and commands that start the function of handle h.
func (e *Engine) startedBy(ctx context.Context, h string, c call) (any, error) {
	if e.cfg.CallRoles == nil { // what of a command is a secret is not known
		return nil, errNoCallRoles
	}
	s, err := e.startersByFunction(ctx)
	if err != nil {
		return nil, err
	}
	return e.starterList(s.of[h], s.gaps(), c), nil
}

// gaps are why what starts a function, or a command, may be more than the rows say.
func (s *functionStarters) gaps() []*obj {
	gaps := notFollowed(s.ps, "", nil, "")
	if s.ps.NotRecorded {
		gaps = append(gaps, notRecorded("the generation does not record how the programs of its configuration files are run"))
	}
	if s.open > 0 {
		g := buildGap("Configuration", "", fmt.Sprintf("all that %d of the programs and commands start: programs and commands { starts { gaps } } say of each what is not known", s.open))
		g.vals["place"] = nil
		gaps = append(gaps, g)
	}
	return gaps
}

// commandStartedBy are the programs that run command cmd.
func (e *Engine) commandStartedBy(ctx context.Context, cmd *query.StartedCommand, c call) (any, error) {
	s, err := e.startersByFunction(ctx)
	if err != nil {
		return nil, err
	}
	gaps := s.gaps()
	var by []starter
	for _, r := range cmd.RunBy {
		i := slices.IndexFunc(s.ps.Rows, func(p query.Program) bool { return p.Path == r.Path && p.Scope == r.Scope })
		if i < 0 {
			gaps = append(gaps, buildGap("InternalFailure", "", "a program of "+r.Path+" that runs it: the part of the index holding it failed"))
			continue
		}
		p := &s.ps.Rows[i]
		by = append(by, starter{program: p, through: r.Through})
		if r.Perhaps {
			gaps = append(gaps, buildGap("UnexpandedMacro", fmt.Sprintf("%s:%d", p.Path, p.Line), "whether "+p.Name+" runs it: a condition on the way decides it, or a file that may be there"))
		}
	}
	return e.starterList(by, gaps, c), nil
}

func (e *Engine) starterList(rows []starter, gaps []*obj, c call) *obj {
	o := pagedList("StarterList", rows, gaps, func(by starter) *obj {
		o := newObj("Starter")
		o.vals["program"], o.vals["command"], o.vals["through"], o.vals["asTest"] = (*obj)(nil), (*obj)(nil), append([]string{}, by.through...), by.runner
		if by.program != nil {
			o.vals["program"] = e.programRow(*by.program)
		} else {
			o.vals["command"] = e.commandRow(*by.command)
		}
		return o
	})
	var programs []query.Program
	for _, by := range rows {
		if by.program != nil {
			programs = append(programs, *by.program)
		}
	}
	addProperties(o, c, "rows.program.", programs)
	return o
}
