package tlc

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/component"
)

// The messages of TLC that an answer is made of, by their number.
const (
	violated  = 2110 // the invariant is: a circle, and the way to it follows
	wayTo     = 2121
	state     = 2217 // a state of the way
	completed = 2193 // all is looked at
	counted   = 2199 // how many states were
	counting  = 2200 // how many are so far
)

// The classes of messages.
const (
	isError = 1
	isFatal = 2
)

var (
	message = regexp.MustCompile(`(?s)@!@!@STARTMSG (\d+):(\d+) @!@!@\n(.*?)\n?@!@!@ENDMSG \d+ @!@!@\n?`)
	said    = regexp.MustCompile(`(?s).\\ said = (.*?)(?:\n.\\ |$)`) // a state is a conjunction, one line of it for each variable
	looked  = regexp.MustCompile(`(\d+) distinct states found`)
	notAll  = regexp.MustCompile(`<<"not all", (\d+), (\d+)>>`)
)

// notes are what the module says of a case that was not all looked at, by the number it has there.
var notes = map[int]string{
	1: "a function that is in itself twice already calls itself again",
	2: "there are more states than are looked at",
	3: "it makes a difference whether two objects are one",
}

// readAnswers makes the answers of what TLC says. Where it was late, no case is known to be all looked at.
func readAnswers(output string, q *component.Question, late bool, tooLate string) (*component.Answers, error) {
	states, out := 0, make([]component.Answer, len(q.Cases))
	var way []stand
	var wrong []error
	whole := false
	end := func() error {
		if way == nil {
			return nil
		}
		n := way[len(way)-1].number
		if n < 1 || n > len(out) {
			return fmt.Errorf("a way of the case %d of %d", n, len(out))
		}
		c, err := circleOf(q, way, len(q.Cases[n-1].Places) > 0)
		if err != nil {
			return fmt.Errorf("the way of the case %d: %w", n, err)
		}
		out[n-1].Circles = append(out[n-1].Circles, c)
		way = nil
		return nil
	}
	for _, m := range message.FindAllStringSubmatch(output, -1) {
		code, err := strconv.Atoi(m[1])
		if err != nil {
			return nil, err
		}
		switch class := m[2]; {
		case code == violated:
			if err := end(); err != nil {
				return nil, err
			}
		case code == state:
			s, err := standOf(m[3])
			if err != nil {
				return nil, err
			}
			way = append(way, s)
		case code == completed:
			whole = true
		case code == counted || code == counting:
			if n := looked.FindStringSubmatch(strings.ReplaceAll(m[3], ",", "")); n != nil {
				if states, err = strconv.Atoi(n[1]); err != nil {
					return nil, err
				}
			}
		case code != wayTo && (class == strconv.Itoa(isError) || class == strconv.Itoa(isFatal)):
			wrong = append(wrong, errors.New(m[3]))
		}
	}
	if err := errors.Join(wrong...); err != nil {
		return nil, err
	}
	if late { // the last way may not be all told
		way = nil
	}
	if err := end(); err != nil {
		return nil, err
	}
	if !whole && !late {
		return nil, errors.New("it does not say that it is done")
	}
	cut := map[int]string{}
	for _, m := range notAll.FindAllStringSubmatch(output, -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return nil, err
		}
		what, err := strconv.Atoi(m[2])
		if err != nil {
			return nil, err
		}
		cut[n-1] = notes[what]
	}
	for i := range out {
		if !slices.ContainsFunc(q.Cases[i].Locks, func(l int) bool { return out[i].Of(l) == nil }) &&
			!slices.ContainsFunc(q.Cases[i].Places, func(p component.Position) bool { return out[i].At(p) == nil }) {
			continue
		}
		if out[i].Cut = cut[i]; late && out[i].Cut == "" {
			out[i].Cut = tooLate
		}
	}
	if late { // what it said last is of long before
		states = 0
	}
	return &component.Answers{Cases: out, States: states}, nil
}

// stand is what a state says: the case, the actor that has just moved, 0 for none, for each actor the steps it is at, the last
// one the innermost, and for each whom it waits for, and where it took each lock that it holds.
type stand struct {
	number int
	mover  int
	at     [][][2]int
	waits  [][]int
	held   [][][3]int
}

// standOf reads a state. What it says is numbers in sequences, which are JSON but for their brackets.
func standOf(text string) (stand, error) {
	m := said.FindStringSubmatch(text)
	if m == nil {
		return stand{}, fmt.Errorf("a state that does not say where the actors are: %q", text)
	}
	var s stand
	parts := []any{&s.number, &s.mover, &s.at, &s.waits, &s.held}
	if err := json.Unmarshal([]byte(strings.NewReplacer("<<", "[", ">>", "]").Replace(m[1])), &parts); err != nil {
		return stand{}, fmt.Errorf("the state %q: %w", m[1], err)
	}
	if len(parts) != 5 || s.mover < 0 || s.mover > len(s.at) || len(s.at) == 0 || len(s.at) != len(s.waits) || len(s.at) != len(s.held) {
		return stand{}, fmt.Errorf("the state %q is not of a case, a mover, the places, the waits and the locks", m[1])
	}
	return s, nil
}

func position(of [2]int) component.Position {
	return component.Position{Function: of[0] - 1, Step: of[1] - 1}
}

func reaches(those []bool, is func(int) bool) bool {
	for i, in := range those {
		if in && is(i) {
			return true
		}
	}
	return false
}

// circleOf makes the circle of the way to it. The actor that has moved to a state has made the step that it was at in the one
// before, or has begun. Those that wait for one of the circle are told where behind is asked for.
func circleOf(q *component.Question, way []stand, behind bool) (component.Circle, error) {
	var out component.Circle
	for i := 1; i < len(way); i++ {
		if a := way[i].mover; a > 0 && len(way[i-1].at[a-1]) > 0 {
			before := way[i-1].at[a-1]
			out.Moves = append(out.Moves, component.Move{Actor: a, At: position(before[len(before)-1]), Depth: len(before)})
		}
	}
	last := way[len(way)-1]
	waitsFor := func(a int) []bool { // by others or not
		seen := make([]bool, len(last.waits))
		for work := []int{a}; len(work) > 0; {
			b := work[0]
			work = work[1:]
			for c, is := range last.waits[b] {
				if is == 1 && !seen[c] {
					seen[c] = true
					work = append(work, c)
				}
			}
		}
		return seen
	}
	round := func(a int) bool { return waitsFor(a)[a] }
	told := func(a int) bool {
		return round(a) || behind && reaches(waitsFor(a), round)
	}
	for a, waits := range last.waits {
		if !told(a) || len(last.at[a]) == 0 {
			continue
		}
		w := component.Wait{Actor: a + 1, At: position(last.at[a][len(last.at[a])-1]), Depth: len(last.at[a])}
		for b, is := range waits {
			if is == 1 && told(b) {
				w.For = append(w.For, b+1)
			}
		}
		if w.At.Function >= len(q.Functions) || w.At.Step >= len(q.Functions[w.At.Function].Steps) {
			return out, fmt.Errorf("an actor waits at a step that is not of the question: %+v", w.At)
		}
		if !round(a) {
			out.Behind = append(out.Behind, w)
		} else {
			if lock := q.Functions[w.At.Function].Steps[w.At.Step].Lock; !slices.Contains(out.Locks, lock) {
				out.Locks = append(out.Locks, lock)
			}
			out.Waits = append(out.Waits, w)
		}
		for _, h := range last.held[a] {
			out.Held = append(out.Held, component.Held{Actor: a + 1, Lock: h[0], At: position([2]int{h[1], h[2]})})
		}
	}
	if len(out.Waits) == 0 {
		return out, errors.New("it leads to no circle")
	}
	slices.Sort(out.Locks)
	return out, nil
}
