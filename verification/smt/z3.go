package smt

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/verification/function"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// Engine is the program Z3. Ask starts it for the question alone, and Keep once for all that one asks.
type Engine struct {
	Path   string        // the program
	Time   time.Duration // the most one question may take
	Memory int64         // the most memory one question may take, in bytes
}

// mega is the engine's unit of memory.
const mega = 1 << 20

// Ask puts the question to a process of its own. A bound that is reached leaves it undecided; what the engine says beside sat,
// unsat and that is an error.
func (e Engine) Ask(ctx context.Context, q function.Question) (function.Answer, error) {
	k, end := e.Keep()
	out, err := k.Ask(ctx, q)
	if ended := end(); err == nil && ended != nil {
		return function.Answer{}, fmt.Errorf("the engine on the question about %s: %w", q.Place.Place, ended)
	}
	return out, err
}

// Keep gives the engine with one process for all that it is asked, one question after another, and what ends it: to start the
// program takes many times as long as most questions do.
func (e Engine) Keep() (one function.Engine, end func() error) {
	k := &kept{Engine: e}
	return k, k.end
}

// kept is a process of the program, or none yet. It is not for several at once.
type kept struct {
	Engine
	is       *Process
	thorough bool // it tries all the ways that the engine has
}

// quick has the engine decide with its one general way. By itself it first tries which of its ways suits the question, and that takes
// most of the time of a small one: 3238 questions of one folder took 31.5 s so, and 5.3 s with this, with the same answers.
const quick = "tactic.default_tactic=smt"

// Ask puts the question to the process. One that did not answer is ended, and the next question has a new one. What the quick way
// does not decide is asked again of all the ways, in a process of its own.
func (k *kept) Ask(ctx context.Context, q function.Question) (function.Answer, error) {
	out, err := k.put(ctx, q)
	if err != nil {
		return function.Answer{}, fmt.Errorf("the engine on the question about %s: %w", q.Place.Place, err)
	}
	if out.Verdict != function.Undecided || out.Room {
		return out, nil
	}
	if err := k.end(); err != nil { // two of them would take more than one may
		return out, err
	}
	all := &kept{Engine: k.Engine, thorough: true}
	out, err = all.put(ctx, q)
	if err = errors.Join(err, all.end()); err != nil {
		return function.Answer{}, fmt.Errorf("the engine on the question about %s: %w", q.Place.Place, err)
	}
	return out, nil
}

func (k *kept) put(ctx context.Context, q function.Question) (function.Answer, error) {
	before := k.is != nil
	if !before {
		start := k.Start
		if k.thorough {
			start = k.all
		}
		is, err := start(context.WithoutCancel(ctx)) // the next question may come with another context
		if err != nil {
			return function.Answer{}, err
		}
		k.is = is
	}
	is := k.is
	stop := context.AfterFunc(ctx, func() { is.stop(ctx.Err()) })
	answer, err := is.Ask(q)
	stop()
	if err == nil && is.running.Err() == nil {
		return answer, nil
	}
	ended := k.end()
	switch {
	case ctx.Err() != nil:
		return function.Answer{}, ctx.Err()
	case errors.Is(context.Cause(is.running), errLate):
		return function.Answer{Verdict: function.Undecided, Why: "no answer in " + k.Time.String()}, nil
	case errors.Is(err, errMemory), err != nil && strings.Contains(is.complaint.String(), noMemory):
		if before { // what the questions before it left there may have taken it
			return k.put(ctx, q)
		}
		return function.Answer{Verdict: function.Undecided, Room: true, Why: "no answer in " + strconv.FormatInt(k.Memory/mega, 10) + " MiB"}, nil
	}
	return function.Answer{}, errors.Join(err, ended, errorOf(is.complaint.String()))
}

func (k *kept) end() error {
	if k.is == nil {
		return nil
	}
	is := k.is
	k.is = nil
	return is.End()
}

// Process is the engine running. It is asked one question after another, and forgets each before the next one, unless that is the same
// with less given. After an error it is asked nothing more.
type Process struct {
	engine    Engine
	running   context.Context // until it has ended, or a question took too long (errLate)
	stop      context.CancelCauseFunc
	cmd       *exec.Cmd
	in        io.WriteCloser
	stdout    io.ReadCloser
	out       *bufio.Reader
	complaint strings.Builder // read once it has ended
	asked     bool
	of        *function.Question // the last question, where it can be asked again with less given
}

// late is how much longer than its time a question may take until its process is ended: the engine looks at the time between
// steps, and one step may be long.
func late(t time.Duration) time.Duration { return t + t }

// Start starts the engine, which decides with its one general way. Whoever starts it ends it.
func (e Engine) Start(ctx context.Context) (*Process, error) { return e.start(ctx, quick) }

// all is as Start, and the engine tries all the ways that it has.
func (e Engine) all(ctx context.Context) (*Process, error) { return e.start(ctx) }

func (e Engine) start(ctx context.Context, ways ...string) (*Process, error) {
	if e.Path == "" || e.Time < time.Millisecond || e.Memory < mega {
		return nil, fmt.Errorf("it has no program, time or memory: %q, %v, %d bytes", e.Path, e.Time, e.Memory)
	}
	p := &Process{engine: e}
	p.running, p.stop = context.WithCancelCause(ctx)
	args := append([]string{"-in", "-smt2", "-memory:" + strconv.FormatInt(e.Memory/mega, 10), "-t:" + strconv.FormatInt(e.Time.Milliseconds(), 10)}, ways...)
	p.cmd = exec.CommandContext(p.running, e.Path, args...)
	p.cmd.Stderr = &p.complaint
	var err error
	if p.in, err = p.cmd.StdinPipe(); err == nil {
		if p.stdout, err = p.cmd.StdoutPipe(); err == nil {
			err = p.cmd.Start()
		}
	}
	if err != nil {
		p.stop(err)
		return nil, err
	}
	p.out = bufio.NewReader(p.stdout)
	return p, nil
}

// bound ends the process if what is asked of it now takes too long; what it gives is called when it is done. While the process is
// asked nothing it may wait.
func (p *Process) bound() (done func()) {
	asked, cancel := context.WithTimeout(p.running, late(p.engine.Time))
	stop := context.AfterFunc(asked, func() {
		if errors.Is(asked.Err(), context.DeadlineExceeded) {
			p.stop(errLate)
		}
	})
	return func() {
		stop()
		cancel()
	}
}

// Ask puts the question. Of several ways in which something is possible it may name another than a new process, and what a bound left
// undecided may be decided by one. Of the question before it with less given only that is said again.
func (p *Process) Ask(q function.Question) (function.Answer, error) {
	if p.of != nil && less(q, *p.of) && len(q.Given) > 0 {
		out, err := p.put(&printer{Question: q, reasons: true})
		if err != nil || out.Verdict != function.Undecided { // else what it kept of those before may have been in its way
			return out, err
		}
	}
	of, err := script(q)
	if err != nil {
		return function.Answer{}, fmt.Errorf("its text: %w", err)
	}
	p.of = nil
	if of.reasons {
		p.of = &of.Question
	}
	if p.asked {
		if _, err := io.WriteString(p.in, "(reset)\n"); err != nil {
			return function.Answer{}, err
		}
	}
	p.asked = true
	return p.put(of)
}

// put sends what is printed and reads the answer.
func (p *Process) put(of *printer) (function.Answer, error) {
	defer p.bound()()
	return of.converse(p.in, p.out)
}

// End ends the process.
func (p *Process) End() error {
	done := p.bound()
	closing := p.in.Close()
	_, rest := io.Copy(io.Discard, p.stdout) // the process ends when all it says is read
	ended := p.cmd.Wait()
	done()
	p.stop(nil)
	return errors.Join(closing, rest, ended)
}

var errLate = errors.New("the question took too long")

func errorOf(text string) error {
	if text == "" {
		return nil
	}
	return errors.New(text)
}

// noMemory is what the engine says, as an answer or beside it, when its memory is used up.
const noMemory = "out of memory"

var errMemory = errors.New("the engine's memory is used up")

// converse sends the question and reads the answer.
func (p *printer) converse(in io.Writer, out *bufio.Reader) (function.Answer, error) {
	answer := function.Answer{Values: map[int]string{}, Ways: map[int]int{}}
	// A process that has ended takes no more, and has said why: that is read first.
	_, sent := io.WriteString(in, p.out.String()+check(p.Question, p.reasons))
	said, err := expression(out)
	if err != nil {
		return answer, errors.Join(sent, err)
	}
	switch {
	case said.word == "unsat":
		answer.Verdict = function.Impossible
		if !p.reasons || sent != nil {
			return answer, sent
		}
		var of bool
		if answer.RestsOn, of, err = p.restsOn(in, out); err == nil && !of {
			// What is taken for granted cannot be so with these values: then it fails in every way, and in none.
			answer = function.Answer{Verdict: function.Undecided, Why: "the operations before it cannot all succeed with what is known"}
		}
		return answer, err
	case said.word == "unknown":
		_, sent := io.WriteString(in, "(get-info :reason-unknown)\n")
		why, err := expression(out)
		if err != nil {
			return answer, errors.Join(sent, err)
		}
		answer.Verdict, answer.Why = function.Undecided, "the engine does not decide it: "+why.last()
		return answer, nil
	case said.word != "sat":
		return answer, errors.Join(sent, failure(said))
	}
	answer.Verdict = function.Possible
	if p.Always { // that it need not fail is the answer
		return answer, sent
	}
	names := []string{}
	for _, at := range p.free {
		names = append(names, p.values[at].names()...)
	}
	for _, block := range p.ways {
		names = append(names, "way"+strconv.Itoa(block))
	}
	is, err := ask(in, out, names)
	if err != nil {
		return answer, errors.Join(sent, err)
	}
	for _, at := range p.free {
		if answer.Values[at], err = read(is, p.values[at]); err != nil {
			return answer, fmt.Errorf("the value %d: %w", at, err)
		}
	}
	for _, block := range p.ways {
		if answer.Ways[block], err = strconv.Atoi(is["way"+strconv.Itoa(block)].last()); err != nil {
			return answer, fmt.Errorf("the way into the block %d: %w", block, err)
		}
	}
	return answer, nil
}

// restsOn are the values given that the engine names as the reason for its answer; of says that what is asked is one too.
func (p *printer) restsOn(in io.Writer, out *bufio.Reader) (rests []int, of bool, err error) {
	if _, err := io.WriteString(in, "(get-unsat-core)\n"); err != nil {
		return nil, false, err
	}
	said, err := expression(out)
	if err != nil {
		return nil, false, err
	}
	if said.list == nil {
		return nil, false, failure(said)
	}
	rests = []int{}
	for _, name := range said.list {
		if name.word == asked {
			of = true
			continue
		}
		number, named := strings.CutPrefix(name.word, reasonOf)
		v, err := strconv.Atoi(number)
		if !named || err != nil {
			return nil, false, failure(said)
		}
		rests = append(rests, v)
	}
	return rests, of, nil
}

// saying are the truths of the value that say it is no number of the engine's, each with what it is then.
func (t term) saying() [3]struct{ truth, is, says string } {
	return [3]struct{ truth, is, says string }{{t.empty, "true", model.Nothing}, {t.number, "false", function.NoNumberAtAll}, {t.none, "true", function.NotANumber}}
}

// names is what the engine is asked for to read the value.
func (t term) names() []string {
	out := []string{t.is}
	for _, no := range t.saying() {
		if no.truth != "" && no.truth != "true" && no.truth != "false" {
			out = append(out, no.truth)
		}
	}
	return out
}

// read is what the engine's answer has for the value t.
func read(is map[string]sexpr, t term) (string, error) {
	for _, no := range t.saying() {
		truth := no.truth
		if said, asked := is[truth]; asked {
			truth = said.last()
		}
		if truth != "" && truth == no.is {
			return no.says, nil
		}
	}
	if t.kind == function.Truth {
		return is[t.is].last(), nil
	}
	n, err := is[t.is].number()
	if err != nil {
		return "", err
	}
	if t.bits > 0 && t.signed && n.Num().BitLen() == t.bits {
		n.Sub(n, new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(1), uint(t.bits))))
	}
	return n.RatString(), nil
}

// ask is the engine's value of each name.
func ask(in io.Writer, out *bufio.Reader, names []string) (map[string]sexpr, error) {
	is := map[string]sexpr{}
	if len(names) == 0 {
		return is, nil
	}
	if _, err := io.WriteString(in, "(get-value ("+strings.Join(names, " ")+"))\n"); err != nil {
		return nil, err
	}
	said, err := expression(out) // ((name value) ...)
	if err != nil {
		return nil, err
	}
	if len(said.list) != len(names) {
		return nil, failure(said)
	}
	for i, of := range said.list {
		if len(of.list) != 2 {
			return nil, failure(said)
		}
		is[names[i]] = of.list[1]
	}
	return is, nil
}

// failure is the error that the engine says, or that what it says is no answer.
func failure(said sexpr) error {
	if len(said.list) == 2 && said.list[0].word == "error" {
		if strings.Contains(said.list[1].word, noMemory) {
			return errMemory
		}
		return errors.New(said.list[1].word)
	}
	return fmt.Errorf("it says %q", said.String())
}

// sexpr is an expression the engine says: a word or a list.
type sexpr struct {
	word string
	list []sexpr
}

func (s sexpr) String() string {
	if s.list == nil {
		return s.word
	}
	parts := make([]string, len(s.list))
	for i, x := range s.list {
		parts[i] = x.String()
	}
	return "(" + strings.Join(parts, " ") + ")"
}

// last is the word, or the last one of a list.
func (s sexpr) last() string {
	for len(s.list) > 0 {
		s = s.list[len(s.list)-1]
	}
	return s.word
}

// number is the number: 7, 1.5, #x1f, #b01, one below 0 as a list of a minus and it, or a quotient as a list of its sign
// and two, the only list of two numbers that is a value.
func (s sexpr) number() (*big.Rat, error) {
	args := make([]*big.Rat, 0, len(s.list))
	if len(s.list) > 1 {
		for _, x := range s.list[1:] {
			n, err := x.number()
			if err != nil {
				return nil, err
			}
			args = append(args, n)
		}
	}
	switch {
	case len(args) == 1 && s.list[0].word == "-":
		return args[0].Neg(args[0]), nil
	case len(args) == 2 && s.list[0].word != "-" && args[1].Sign() != 0:
		return args[0].Quo(args[0], args[1]), nil
	case len(s.list) > 0:
	case strings.HasPrefix(s.word, "#x"), strings.HasPrefix(s.word, "#b"):
		base := map[byte]int{'x': 16, 'b': 2}[s.word[1]]
		if n, ok := new(big.Int).SetString(s.word[2:], base); ok {
			return new(big.Rat).SetInt(n), nil
		}
	default:
		if n, ok := new(big.Rat).SetString(s.word); ok {
			return n, nil
		}
	}
	return nil, fmt.Errorf("%q is no number", s.String())
}

// expression reads the next expression the engine says.
func expression(out *bufio.Reader) (sexpr, error) {
	for {
		r, _, err := out.ReadRune()
		if err != nil {
			return sexpr{}, fmt.Errorf("its answer ends: %w", err)
		}
		switch r {
		case ' ', '\n', '\t', '\r':
			continue
		case '(':
			s := sexpr{list: []sexpr{}}
			for {
				x, err := expression(out)
				if err != nil {
					return s, err
				}
				if x.word == ")" {
					return s, nil
				}
				s.list = append(s.list, x)
			}
		case ')':
			return sexpr{word: ")"}, nil
		case '"':
			text, err := out.ReadString('"')
			return sexpr{word: strings.TrimSuffix(text, `"`)}, err
		}
		return word(string(r), out)
	}
}

// word reads the rest of a word, which ends where another thing begins or the answer does.
func word(begun string, out *bufio.Reader) (sexpr, error) {
	for {
		r, _, err := out.ReadRune()
		switch {
		case errors.Is(err, io.EOF):
			return sexpr{word: begun}, nil
		case err != nil:
			return sexpr{}, err
		case strings.ContainsRune(" \n\t\r()", r):
			return sexpr{word: begun}, out.UnreadRune()
		}
		begun += string(r)
	}
}
