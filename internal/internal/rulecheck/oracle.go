package main

import (
	"fmt"
	"strconv"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// oracleRow is one line of an oracle table: what a library function is known to do, structurally. Input -1 is the
// receiver.
type oracleRow struct {
	target                      string
	complete                    bool
	carries, notCarries         [][2]int
	writes, notWrites, neverNil []int
	normal, panics              bool
}

// parseOracles reads the oracle table format: target|complete|carries in,res;...|notCarries|writes|notWrites|normal|
// panics|results never nil.
func parseOracles(data string) ([]oracleRow, error) {
	var out []oracleRow
	for _, line := range strings.Split(strings.TrimSpace(data), "\n") {
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) != 9 {
			return nil, fmt.Errorf("oracle line %q has %d columns, not 9", line, len(f))
		}
		r := oracleRow{target: f[0], complete: f[1] == "1", normal: f[6] == "1", panics: f[7] == "1"}
		var err error
		if r.carries, err = pairs(f[2]); err != nil {
			return nil, fmt.Errorf("oracle %s: %w", f[0], err)
		}
		if r.notCarries, err = pairs(f[3]); err != nil {
			return nil, fmt.Errorf("oracle %s: %w", f[0], err)
		}
		for i, dst := range []*[]int{&r.writes, &r.notWrites, &r.neverNil} {
			if *dst, err = ints(f[[]int{4, 5, 8}[i]]); err != nil {
				return nil, fmt.Errorf("oracle %s: %w", f[0], err)
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// oracleFailure is one oracle row a summary does not satisfy.
type oracleFailure struct{ target, what string }

// judge checks every row against the summary find returns, exactly: the summary states what the oracle states.
// With sound set it skips rows whose summary is open or absent and accepts a summary that claims less than the oracle.
func judge(rows []oracleRow, find func(c.Callee) *c.Summary, sound bool) (int, []oracleFailure) {
	pass := 0
	var fails []oracleFailure
	for _, r := range rows {
		s := lookup(find, r.target)
		if sound && (s == nil || !s.Complete) {
			continue
		}
		if s == nil {
			fails = append(fails, oracleFailure{r.target, "no summary"})
			continue
		}
		var bad []string
		check := func(ok bool, what string) {
			if !ok {
				bad = append(bad, what)
			}
		}
		check(r.complete == s.Complete || sound && !s.Complete, "complete")
		for _, pr := range r.carries {
			check(carries(s, pr[0], pr[1]), fmt.Sprintf("carries %d→%d", pr[0], pr[1]))
		}
		for _, pr := range r.notCarries {
			check(sound || s.Complete && !carries(s, pr[0], pr[1]), fmt.Sprintf("does not carry %d→%d", pr[0], pr[1]))
		}
		for _, a := range r.writes {
			check(writes(s, a), fmt.Sprintf("writes %d", a))
		}
		for _, a := range r.notWrites {
			check(sound || s.Complete && !writes(s, a), fmt.Sprintf("does not write %d", a))
		}
		check(r.normal == !s.NoReturn || sound && !r.normal, "normal exit")
		check(r.panics == s.Panics || sound && s.Panics, "panics")
		for _, x := range r.neverNil {
			check(sound || never(s, x), fmt.Sprintf("result %d never nil", x))
		}
		if len(bad) > 0 {
			fails = append(fails, oracleFailure{r.target, strings.Join(bad, "; ")})
			continue
		}
		pass++
	}
	return pass, fails
}

// targetCallee is the callee an oracle target "go:import:<pkg>[.<Type>]#<name>" names: the method form when its last
// path element names a type. The first form is a function of package left; the second a method.
func targetCallee(target string) (plain, method c.Callee, ok bool) {
	left, name, ok := strings.Cut(strings.TrimPrefix(target, "go:import:"), "#")
	if !ok {
		return c.Callee{}, c.Callee{}, false
	}
	plain = c.Callee{Pkg: left, Name: name}
	slash, dot := strings.LastIndex(left, "/"), strings.LastIndex(left, ".")
	if dot > slash {
		method = c.Callee{Pkg: left[:dot], Recv: left[dot+1:], Name: name}
	}
	return plain, method, true
}

func lookup(by func(c.Callee) *c.Summary, target string) *c.Summary {
	plain, method, ok := targetCallee(target)
	if !ok {
		return nil
	}
	if s := by(plain); s != nil {
		return s
	}
	if method.Name != "" {
		return by(method)
	}
	return nil
}

func endpointIs(e c.Endpoint, in int) bool {
	if in < 0 {
		return e.Kind == model.PositionReceiver
	}
	return e.Kind == model.PositionArg && int(e.Index) == in
}

// covers reports whether endpoint e names input in, the variadic parameter naming every argument from its index.
func covers(s *c.Summary, e c.Endpoint, in int) bool {
	if endpointIs(e, in) {
		return true
	}
	return in >= 0 && s.Variadic && e.Kind == model.PositionArg && int(e.Index) == int(s.Params)-1 && in > int(e.Index)
}

func carries(s *c.Summary, in, res int) bool {
	for _, f := range s.Flows {
		if covers(s, f.From, in) && f.To.Kind == model.PositionResult && int(f.To.Index) == res {
			return true
		}
	}
	return false
}

func writes(s *c.Summary, in int) bool {
	for _, f := range s.Flows {
		if f.To.Kind != model.PositionResult && covers(s, f.To, in) {
			return true
		}
	}
	for _, w := range s.Writes {
		if covers(s, w, in) {
			return true
		}
	}
	return false
}

func never(s *c.Summary, slot int) bool {
	for _, r := range s.Results {
		if int(r.Slot) == slot && r.Nil == c.NilNever {
			return true
		}
	}
	return false
}

func pairs(s string) ([][2]int, error) {
	var out [][2]int
	for _, p := range strings.Split(s, ";") {
		if p == "" {
			continue
		}
		a, b, ok := strings.Cut(p, ",")
		if !ok {
			return nil, fmt.Errorf("pair %q", p)
		}
		x, err := strconv.Atoi(a)
		if err != nil {
			return nil, err
		}
		y, err := strconv.Atoi(b)
		if err != nil {
			return nil, err
		}
		out = append(out, [2]int{x, y})
	}
	return out, nil
}

func ints(s string) ([]int, error) {
	var out []int
	for _, p := range strings.Split(s, ",") {
		if p == "" {
			continue
		}
		x, err := strconv.Atoi(p)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}
