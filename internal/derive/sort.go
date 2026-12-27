package derive

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

func sortOps(xs []model.OpIx) { sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] }) }
