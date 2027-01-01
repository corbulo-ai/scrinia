package gql_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestUnimportedExport: what a file exports that no file of the repository imports may be called by whoever loads the file: a build tool, a
// script. The callers in the repository are all named, and the list says that only others can be missing. It is no entry and not said to be
// unreached. What such a file keeps to itself, and what a file exports that the repository does import, keep the certain answer.
func TestUnimportedExport(t *testing.T) {
	t.Parallel()
	files := map[string]string{"package.json": `{"name": "app", "private": true}`, "tsconfig.json": objectFunctionsConfig,
		"taskfile.js": `
export async function build(task) { await helper(task); } // callers: 1, others
async function helper(task) { return task; } // callers: 1, whole
function forgotten() { return 1; } // callers: 0, whole
export const clean = () => 2; // callers: 0, others
export class Loader {
  run() { return 3; } // callers: 0, others
}
export default function all() { build(null); } // callers: 0, others
`, "tool.cjs": `
function load(source) { return source; } // callers: 0, open
module.exports = load;
`, "lib.ts": `
export function used() { return 1; } // callers: 1, whole
export function unused() { return 2; } // callers: 0, whole
`, "template.ts": `
export * from "./passed";
export { one as two } from "./named";
`, "passed.ts": `
export function offered() { return 1; } // callers: 0, others
function kept() { return 1; } // callers: 0, whole
`, "named.ts": `
export function one() { return 1; } // callers: 0, others
export function another() { return 1; } // callers: 0, whole
`, "typed.ts": `
export interface Setup { id: string }
export function plugin() { return 1; } // callers: 0, others
`, "late.ts": `
export function later() { return 1; } // callers: 0, whole
`, "main.ts": `
import { used } from "./lib";
import type { Setup } from "./typed";
export const setup: Setup = { id: "a" };
used();
import("./late");
`}
	h := heldfixture.Hold(t, files)
	require.Empty(t, h.Failed, "every part is read")
	var v struct {
		Functions struct {
			Rows []struct {
				Name     string
				Place    string
				Reached  *bool
				Exported bool
				Entry    []string
				Callers  struct {
					Total            int
					Complete         bool
					OnlyOtherModules []string
					Gaps             []struct{ Reason string }
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t),
		`{ functions { rows(first: 100) { name place reached exported entry callers { total complete onlyOtherModules gaps { reason } } } } }`, &v)
	seen, want := 0, 0
	for _, f := range v.Functions.Rows {
		line := lineOf(t, files, f.Place)
		_, says, marked := strings.Cut(line, "// callers: ")
		if !marked {
			continue
		}
		seen++
		n, whole := 0, strings.HasSuffix(says, "whole")
		if strings.HasPrefix(says, "1") {
			n = 1
		}
		assert.Equal(t, n, f.Callers.Total, line)
		assert.Equal(t, whole, f.Callers.Complete, line)
		assert.False(t, f.Exported, "its parameters are no input: %s", line)
		assert.Empty(t, f.Entry, line)
		if whole {
			assert.Empty(t, f.Callers.OnlyOtherModules, line)
			continue
		}
		if strings.HasSuffix(says, "open") { // given to module.exports: who has the object is not followed
			continue
		}
		assert.Equal(t, []string{f.Name}, f.Callers.OnlyOtherModules, "only others can be missing: %s", line)
		if assert.Len(t, f.Callers.Gaps, 1, line) {
			assert.Equal(t, "OutsideCode", f.Callers.Gaps[0].Reason, line)
		}
		if f.Reached != nil {
			assert.True(t, *f.Reached, "not unreached: %s", line)
		}
	}
	for _, src := range files {
		want += strings.Count(src, "// callers: ")
	}
	require.Equal(t, want, seen, "every marked function is in the answer")
}
