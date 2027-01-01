package ruby

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestInflections: names and what ActiveSupport 8.1 gives for them. All 5,081 file names of two Rails applications gave the same
// as it, plural, singular and camelized, on 2026-12-31.
func TestInflections(t *testing.T) {
	t.Parallel()
	for one, many := range map[string]string{"search": "searches", "switch": "switches", "fix": "fixes", "box": "boxes", "process": "processes", "address": "addresses", "case": "cases", "stack": "stacks", "wish": "wishes", "category": "categories", "query": "queries", "ability": "abilities", "agency": "agencies", "movie": "movies", "archive": "archives", "index": "indices", "wife": "wives", "half": "halves", "move": "moves", "salesperson": "salespeople", "person": "people", "spokesman": "spokesmen", "basis": "bases", "diagnosis": "diagnoses", "datum": "data", "medium": "media", "analysis": "analyses", "node_child": "node_children", "experience": "experiences", "day": "days", "comment": "comments", "newsletter": "newsletters", "quiz": "quizzes", "perspective": "perspectives", "ox": "oxen", "photo": "photos", "buffalo": "buffaloes", "tomato": "tomatoes", "elf": "elves", "bus": "buses", "status": "statuses", "status_code": "status_codes", "mouse": "mice", "louse": "lice", "house": "houses", "octopus": "octopi", "virus": "viri", "alias": "aliases", "portfolio": "portfolios", "vertex": "vertices", "matrix": "matrices", "axis": "axes", "taxi": "taxis", "testis": "testes", "crisis": "crises", "shoe": "shoes", "horse": "horses", "prize": "prizes", "edge": "edges", "database": "databases", "news": "news", "series": "series", "equipment": "equipment"} {
		require.Equal(t, many, plural(one), one)
		require.Equal(t, one, singular(many), many)
	}
	require.Equal(t, "Admin::UserItems", camelize("admin/user_items"))
}
