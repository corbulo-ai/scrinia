// Package derive computes the per-function derived facts of the model (SPEC §7 D1): dominator
// and post-dominator trees, control dependence and guards with typed predicates, reaching definitions with merges
// at joins (every definition the analysis sees, exact or marked open with its reason), defers, recover, return
// origins, natural loops and induction variables, and metrics. It reads model types only: no language.
package derive
