package typescript

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
)

// The planned libraries of a run (lang.LibraryPlanner): every package version the resolve plan looked for in the
// held directory (libraries.hold), held or not, with what its lock entry states. The versions not held are what the
// run's caller fetches before the resolve step runs.

// LibraryEcosystems is npm: every version the plan names is a package of it (lang.LibraryPlanner).
func (s *steps) LibraryEcosystems() []string { return []string{npm.Ecosystem} }

// PlannedLibraries are the package versions the resolve plan looked for in the held directory
// (lang.LibraryPlanner).
func (s *steps) PlannedLibraries(context.Context) ([]lang.PlannedLibrary, error) {
	if s.plan == nil {
		return nil, nil
	}
	return s.plan.m.lib.planned.Sorted(), nil
}
