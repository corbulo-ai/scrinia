package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubyJobs: a job's perform is a way in and is run, with the arguments, by what hands the job over; a mailer's method
// by the message of its name.
func TestRubyJobs(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"all.rb": `module Common
  include Sidekiq::Worker
end
class Write
  include Common
  def perform(path, late) = File.write(path, "x")
  def again = self.class.perform_in(9, 1, 2)
end
class Mail < ActionMailer::Base
  def welcome(user) = File.read(user)
end
class Plain
  def perform(x) = 1
end
def one(id) = Write.perform_async(id, 1)
def two(id) = Write.set(queue: "low").perform_in(5, id, 1)
def three(id) = Mail.welcome(id).deliver_later
def four(id) = Plain.perform_async(id)
`,
	})
	require.Empty(t, h.Failed)
	var got struct {
		Entries gqlRows[struct {
			Kind    string
			Handler *struct{ Name string }
		}]
		Write, Read gqlRows[originsAt]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ entries(kind: [Consumer]) { total rows { kind handler { name } } }
		write: ops(callee: ["#<Class:File>.write"]) { total rows { origins(argument: 1) { total rows { kind at { place } } } } }
		read: ops(callee: ["#<Class:File>.read"]) { total rows { origins(argument: 1) { total rows { kind at { place } } } } } }`, &got)
	require.Len(t, got.Entries.Rows, 1)
	require.Equal(t, "ruby/program.Write.perform", got.Entries.Rows[0].Handler.Name)
	places := func(rows []originsAt) []string {
		require.Len(t, rows, 1)
		var out []string
		for _, o := range rows[0].Origins.Rows {
			out = append(out, o.At.Place)
		}
		return out
	}
	// what a worker is given may also come from a queue the program doesn't fill, and from code outside
	require.ElementsMatch(t, []string{"all.rb:6", "all.rb:7", "all.rb:15", "all.rb:16"}, places(got.Write.Rows))
	require.ElementsMatch(t, []string{"all.rb:10", "all.rb:17"}, places(got.Read.Rows))
	calls := callsOf(t, h, "")
	require.Equal(t, []string{"Sidekiq::Job::ClassMethods.perform_in"}, calls["Object#two"])
	require.Contains(t, calls["Write.again"], "Sidekiq::Job::ClassMethods.perform_in")
	require.Equal(t, []string{"perform_async"}, calls["Object#four"], "a class that is no job has none")
}

// originsAt are where a value comes from.
type originsAt struct {
	Origins gqlRows[struct {
		Kind string
		At   *struct{ Place string }
	}]
}
