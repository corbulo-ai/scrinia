package catalog

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// MatrixEntry is a text of a job's matrix: its key as the file has it (matrix.os[0], matrix.include[1].tag); Known is false for an expression.
type MatrixEntry struct {
	Key, Text string
	Known     bool
}

// MatrixRun is one of the jobs a matrix makes: what each path of it is there, by the path in lower case without the matrix's own name.
type MatrixRun struct {
	values map[string]MatrixEntry
	open   []string // the variables of which not every value is stated
}

// The parts of a matrix that are no variables of it, and what stands before all of them.
const (
	matrixName    = "matrix"
	matrixInclude = "include"
	matrixExclude = "exclude"
)

// matrixMost is how many jobs a matrix may make; a file that says more is refused.
const matrixMost = 256

// MatrixRuns are the jobs the matrix of entries makes, as actions/runner MatrixBuilder.cs does: every combination of its variables but those an item
// of exclude matches, each with what the items of include matching it add, then the items of include that match none. known is false where the
// file does not say which they are.
func MatrixRuns(entries []MatrixEntry) (runs []MatrixRun, known bool) {
	lists := map[string][]map[string]MatrixEntry{}
	var order, open []string
	for _, e := range entries {
		rest, is := strings.CutPrefix(strings.ToLower(e.Key), matrixName+".")
		if !is {
			return nil, false // an expression decides all of it
		}
		name, item, listed := strings.Cut(rest, "[")
		at, below, _ := strings.Cut(item, "]")
		i, err := strconv.Atoi(at)
		if !listed || err != nil || strings.Contains(name, ".") || i >= matrixMost {
			if name, _, _ = strings.Cut(name, "."); name == matrixInclude || name == matrixExclude {
				return nil, false
			}
			open = append(open, name)
			continue
		}
		if lists[name] == nil && name != matrixInclude && name != matrixExclude {
			order = append(order, name)
		}
		for len(lists[name]) <= i {
			lists[name] = append(lists[name], map[string]MatrixEntry{})
		}
		if name == matrixInclude || name == matrixExclude {
			below = strings.TrimPrefix(below, ".")
		} else {
			below = name + below
		}
		lists[name][i][below] = e
	}
	include, exclude := lists[matrixInclude], lists[matrixExclude]
	if len(open) > 0 && len(include)+len(exclude) > 0 {
		return nil, false
	}
	if len(order) > 0 {
		runs = []MatrixRun{{values: map[string]MatrixEntry{}, open: open}}
	} else if len(open) > 0 {
		return []MatrixRun{{open: open}}, true
	}
	for _, name := range order {
		var next []MatrixRun
		for _, r := range runs {
			for _, v := range lists[name] {
				values := maps.Clone(r.values)
				maps.Copy(values, v)
				next = append(next, MatrixRun{values, open})
			}
		}
		if runs = next; len(runs) > matrixMost {
			return nil, false
		}
	}
	// matches is whether item agrees with run r in what it states of the variables
	matches := func(item map[string]MatrixEntry, r MatrixRun) (is, known bool) {
		is = true
		for p, want := range item {
			if !slices.ContainsFunc(order, func(name string) bool { return within(p, name) }) {
				continue
			}
			text, has := r.Value(matrixName + "." + p)
			switch same, sure := alike(want.Text, text); {
			case !want.Known || !has || !sure:
				return false, false
			case !same:
				is = false
			}
		}
		return is, true
	}
	var kept []MatrixRun
	for _, r := range runs {
		out := false
		for _, item := range exclude {
			is, sure := matches(item, r)
			if !sure {
				return nil, false
			}
			out = out || is
		}
		if !out {
			kept = append(kept, r)
		}
	}
	matched := make([]bool, len(include))
	for _, r := range kept {
		extra := map[string]MatrixEntry{}
		for i, item := range include {
			is, sure := matches(item, r)
			if !sure {
				return nil, false
			}
			if !is {
				continue
			}
			matched[i] = true
			for _, p := range slices.Sorted(maps.Keys(item)) {
				if slices.ContainsFunc(order, func(name string) bool { return within(p, name) }) {
					continue
				}
				first := variableOf(p) // the whole variable takes the place of what an item before added
				maps.DeleteFunc(extra, func(q string, _ MatrixEntry) bool { _, own := item[q]; return within(q, first) && !own })
				extra[p] = item[p]
			}
		}
		maps.Copy(r.values, extra)
	}
	for i, item := range include {
		if !matched[i] {
			kept = append(kept, MatrixRun{values: item})
		}
	}
	return kept, true
}

// matrixPath is an expression that is a path of a matrix and nothing else.
var matrixPath = regexp.MustCompile(`(?i)^` + matrixName + `(\.[a-z_][a-z0-9_-]*|\[\d+\])*$`)

// OfMatrix reports that the expression is a path of a matrix and nothing else.
func OfMatrix(expression string) bool { return matrixPath.MatchString(expression) }

// Value is what the path name (matrix.os) is in the run, empty for one it does not have; known is false where the file does not say it, or it is no text.
func (r MatrixRun) Value(name string) (text string, known bool) {
	p := strings.TrimPrefix(strings.ToLower(name), matrixName+".")
	if v, is := r.values[p]; is {
		return v.Text, v.Known
	}
	for q, v := range r.values {
		if within(q, p) || within(p, q) && !v.Known {
			return "", false
		}
	}
	return "", p != matrixName && !slices.ContainsFunc(r.open, func(name string) bool { return within(p, name) })
}

// within reports that path p is name or lies in it.
func within(p, name string) bool {
	rest, is := strings.CutPrefix(p, name)
	return is && (rest == "" || rest[0] == '.' || rest[0] == '[')
}

// variableOf is the variable path p lies in.
func variableOf(p string) string {
	if i := strings.IndexAny(p, ".["); i >= 0 {
		return p[:i]
	}
	return p
}

// alike is whether two values with the texts a and b are equal; known is false where that takes knowing which of them is a number.
func alike(a, b string) (same, known bool) {
	if strings.EqualFold(a, b) {
		return true, true
	}
	n, is := numberOf(a)
	m, too := numberOf(b)
	return false, !is || !too || n != m
}

func numberOf(text string) (float64, bool) {
	switch strings.ToLower(text) {
	case "true":
		return 1, true
	case "false", "":
		return 0, true
	}
	n, err := strconv.ParseFloat(text, 64)
	return n, err == nil
}
