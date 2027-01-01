package gql_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// rubyLoops are methods of Ruby and, of each call a to f in one, the calls that can be the next one to run ("" none).
var rubyLoops = []struct{ name, body, next string }{
	{"next in loop", `
		loop do
		  a
		  if q
		    b
		    next
		  end
		  c
		end`, "a: b c, b: a, c: a"},
	{"next if, then a call", `
		loop do
		  a
		  next if q
		  c
		end`, "a: a c, c: a"},
	{"next with a value", `
		loop do
		  a
		  next 1 if q
		  c
		end`, "a: a c, c: a"},
	{"next unless, break and return beside it", `
		loop do
		  a
		  next unless q
		  break if q
		  b
		  return 1 if q
		  c
		end
		d`, "a: a b d, b: c, c: a, d:"},
	{"break with a value", `
		x = loop do
		  a
		  break 1 if q
		  next if q
		  b
		end
		c(x)`, "a: a b c, b: a, c:"},
	{"break alone", `
		loop do
		  a
		  break
		  b
		end
		c`, "a: c, c:"},
	{"next under ensure", `
		loop do
		  begin
		    a
		    next if q
		    b
		  ensure
		    c
		  end
		  d
		end`, "a: b c, b: c, c: a d, d: a"},
	{"next in a rescue", `
		loop do
		  begin
		    a
		  rescue ArgumentError
		    b
		    next
		  end
		  c
		end`, "b: a, c: a"},
	{"a loop in a loop", `
		loop do
		  a
		  loop do
		    b
		    next if q
		    break if q
		    c
		  end
		  d
		  next if q
		  e
		end`, "a: b, b: b c d, c: b, d: a e, e: a"},
	{"a while in a loop", `
		loop do
		  a
		  while q
		    b
		    next if q
		    c
		  end
		  next
		  d
		end`, "a: a b, b: a b c, c: a b"},
	{"a loop in a while", `
		while q
		  a
		  loop do
		    b
		    next if q
		    break
		  end
		  next if q
		  c
		end
		d`, "a: b, b: a b c d, c: a d, d:"},
	{"until", `
		until q
		  a
		  next if q
		  break if q
		  b
		end
		c`, "a: a b c, b: a c, c:"},
	{"begin end while", `
		begin
		  a
		  next if q
		  b
		end while q
		c`, "a: a b c, b: a c, c:"},
	{"for", `
		for x in q
		  a
		  next if q
		  break if q
		  b
		end
		c`, "a: a b c, b: a c, c:"},
	{"redo in loop", `
		loop do
		  a
		  if q
		    b
		    redo
		  end
		  next if q
		  c
		end`, "a: a b c, b: a, c: a"},
	{"redo in a while, whose condition is not asked again", `
		while f
		  a
		  redo if q
		  b
		end
		c`, "a: a b, b: f, c:, f: a c"},
	{"redo beside next and break in for", `
		for x in q
		  a
		  redo if q
		  next if q
		  break if q
		  b
		end
		c`, "a: a b c, b: a c, c:"},
	{"retry in the begin of a rescue", `
		begin
		  a
		rescue ArgumentError
		  begin
		    b
		    retry if q
		    c
		  ensure
		    d
		  end
		end
		e`, "b: c d, c: d, d: a e, e:"},
	{"retry in a loop of a rescue", `
		begin
		  a
		rescue ArgumentError
		  while q
		    b
		    retry if q
		    next if q
		    c
		  end
		end
		e`, "b: a b c e, c: b e, e:"},
	{"retry of a rescue modifier", `
		a
		b rescue (c; retry)
		d`, "a: b, b: d, c: b, d:"},
	{"retry in a loop do of a rescue", `
		begin
		  a
		rescue ArgumentError
		  loop do
		    b
		    retry if q
		    next if q
		    c
		    break
		  end
		end
		e`, "b: a b c, c: e, e:"},
	{"a while whose begin retries and goes on", `
		while f
		  begin
		    a
		    next if q
		    b
		  rescue ArgumentError
		    c
		    retry if q
		    break if q
		  end
		  d
		end
		e`, "c: a d e, d: f, f: a e, e:"},
	{"next, break and return leave a value", `
		loop do
		  x = q || next
		  a(x)
		  y = (q ? 1 : break)
		  b(y)
		end
		c`, "a: b c, b: a, c:"},
	{"next in the arms of a case", `
		loop do
		  case q
		  when 1 then a; next
		  when 2 then b; break
		  else c
		  end
		  d
		end
		e`, "a: a b c, b: e, c: d, d: a b c, e:"},
}

// rubyBlocks are methods whose block, lambda or proc (one a method) holds the calls.
var rubyBlocks = []struct{ name, body, next string }{
	{"next in a block", `
		q.each do |x|
		  a
		  next if q
		  b
		end`, "a: b, b:"},
	{"next with a value in a block", `
		q.map do |x|
		  a
		  next 1 if q
		  b
		end`, "a: b, b:"},
	{"break in a block", `
		q.each do |x|
		  a
		  break 1 if q
		  b
		end`, "a: b, b:"},
	{"return in a block", `
		q.each do |x|
		  a
		  return 1 if q
		  b
		end`, "a: b, b:"},
	{"redo in a block", `
		q.each do |x|
		  a
		  redo if q
		  b
		end`, "a: a b, b:"},
	{"a loop in a block", `
		q.each do |x|
		  a
		  loop do
		    b
		    next if q
		    break if q
		    c
		  end
		  next if q
		  d
		end`, "a: b, b: b c d, c: b, d:"},
	{"next, break and return in a lambda", `
		lambda do |x|
		  a
		  next 1 if q
		  break 2 if q
		  return 3 if q
		  b
		end`, "a: b, b:"},
	{"next in an arrow lambda, in its loop", `
		->(x) {
		  loop do
		    a
		    next if q
		    return 1 if q
		    b
		  end
		}`, "a: a b, b: a"},
	{"next in a proc", `
		proc do |x|
		  a
		  next 1 if q
		  b
		end`, "a: b, b:"},
	{"next in a block in a loop", `
		loop do
		  q.each do |x|
		    a
		    next if q
		    b
		  end
		  next if q
		end`, "a: b, b:"},
}

// TestRubyLoops: next, break, redo, retry and return go where Ruby sends them, in every loop and block, and no file
// is lost to one.
func TestRubyLoops(t *testing.T) {
	t.Parallel()
	marks := []string{"a", "b", "c", "d", "e", "f"}
	files := map[string]string{"marks.rb": "def a(x = nil) = 1\ndef b(x = nil) = 1\ndef c(x = nil) = 1\ndef d(x = nil) = 1\ndef e(x = nil) = 1\ndef f(x = nil) = 1\n"}
	cases := slices.Concat(rubyLoops, rubyBlocks)
	for i, c := range cases {
		files[fmt.Sprintf("m%02d.rb", i)] = fmt.Sprintf("def m%02d(q)%s\nend\n", i, c.body)
	}
	h := heldfixture.HoldRuby(t, files)
	require.Empty(t, h.Failed)
	then := ""
	for _, m := range marks {
		others := slices.DeleteFunc(slices.Clone(marks), func(o string) bool { return o == m })
		then += fmt.Sprintf(` %s: then(callee: ["Object#%s"], claim: SomePath, before: {callee: ["Object#%s"]}, assume: [OutsideReturns]) { result }`,
			m, m, strings.Join(others, `", "Object#`))
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var got struct {
				Ops gqlRows[map[string]any]
			}
			askGQL(t.Context(), t, h.Reader, newSession(t), fmt.Sprintf(
				`{ ops(in: "m%02d.rb", callee: ["Object#a", "Object#b", "Object#c", "Object#d", "Object#e", "Object#f"]) { total rows { callee { name }%s } } }`, i, then), &got)
			next := map[string]map[string]bool{}
			for _, r := range got.Ops.Rows {
				name := strings.TrimPrefix(r["callee"].([]any)[0].(map[string]any)["name"].(string), "ruby/program.Object#")
				if next[name] == nil {
					next[name] = map[string]bool{}
				}
				for _, m := range marks {
					if r[m].(map[string]any)["result"] == "Holds" {
						next[name][m] = true
					}
				}
			}
			for _, want := range strings.Split(c.next, ", ") {
				from, to, _ := strings.Cut(want, ":")
				have := []string{}
				for _, m := range marks {
					if next[from][m] {
						have = append(have, m)
					}
				}
				require.NotNil(t, next[from], "the call of %s", from)
				require.Equal(t, strings.Fields(to), have, "after %s", from)
			}
		})
	}
}
