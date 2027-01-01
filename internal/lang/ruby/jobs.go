package ruby

import "github.com/corbulo-ai/scrinia/internal/kit/ctree"

// Work a class method hands over and another process, or a later moment, runs with an object of the class: Sidekiq's jobs
// (sidekiq 7 lib/sidekiq/job.rb: perform_async pushes the class's name and the arguments; a worker calls perform with
// them), Active Job's (activejob enqueuing.rb, execution.rb) and Action Mailer's messages (actionmailer base.rb,
// method_missing: Mailer.welcome(user) is a message whose welcome runs as it is delivered).

// jobKind is a library's class of such objects: the class or modules that make a class one, and the class methods that
// hand the work over (catalog/railsjobs has their rules).
type jobKind struct {
	of    []string
	owner string
	calls map[string]bool
}

var jobKinds = []jobKind{
	{of: []string{"Sidekiq::Job", "Sidekiq::Worker"}, owner: "Sidekiq::Job::ClassMethods", calls: map[string]bool{"perform_async": true,
		"perform_in": true, "perform_at": true, "perform_inline": true, "perform_sync": true, "perform_bulk": true}},
	{of: []string{"ActiveJob::Base"}, owner: "#<Class:ActiveJob::Base>", calls: map[string]bool{"perform_later": true, "perform_now": true}},
}

const mailer = "ActionMailer::Base"

func (u *unit) jobKind(c *ns) *jobKind {
	if c == nil || c.module {
		return nil
	}
	libs := u.libAncestors(c)
	for i, k := range jobKinds {
		for _, of := range k.of {
			if libs[of] {
				return &jobKinds[i]
			}
		}
	}
	return nil
}

// readJobs notes each job class as run by its library.
func (u *unit) readJobs() {
	for _, c := range u.order {
		if len(c.bodies) == 0 || len(c.methods["perform"]) != 1 || u.jobKind(c) == nil {
			continue
		}
		m := c.methods["perform"][0]
		for _, b := range c.bodies {
			if m.file == b.f && m.node.within(b.n) {
				w := u.webAt(b.n)
				w.later = append(w.later, later{owner: "Sidekiq::Job", name: "register_job", m: m})
				break
			}
		}
	}
}

// namedClass is the class that receiver r of a call is as written: a constant, or self in a class method (nil: neither).
func (x *fn) namedClass(r *Node) *ns {
	switch {
	case r == nil || r.T == "SelfNode":
		if c := x.selfType(); c != nil {
			return c.of
		}
	case r.T == "CallNode" && r.Str("name") == "class" && (r.N("receiver") == nil || r.N("receiver").T == "SelfNode"):
		if x.self == selfInstance && x.cls != nil && x.cls.of == nil { // or of a class below it, which runs its own
			return x.cls
		}
	case r.T == "ConstantReadNode" || r.T == "ConstantPathNode":
		return x.u.resolve(x.lex, r).ns
	}
	return nil
}

// jobCall is call n where it hands work of a class of the program over (nil: it doesn't): the library's call, passed the
// method that does the work as its block, then the arguments.
func (x *fn) jobCall(n *Node) *ctree.Expr {
	name, r := n.Str("name"), n.N("receiver")
	for r != nil && r.T == "CallNode" && r.Str("name") == "set" { // W.set(queue: "low").perform_async(1)
		r = r.N("receiver")
		if r == nil {
			return nil
		}
	}
	c := x.namedClass(r)
	if c == nil || c.module || blockOf(n) != nil {
		return nil
	}
	var m *method
	owner := ""
	if k := x.u.jobKind(c); k != nil {
		if !k.calls[name] || x.u.lookup(c.meta, name, 0, true).m != nil { // the program's own, which calls the library's
			return nil
		}
		owner, m = k.owner, x.u.runs(c, "perform")
	} else if r != nil && r.T != "SelfNode" && x.u.libAncestors(c)[mailer] && x.u.lookup(c.meta, name, 0, true).m == nil {
		owner, m = metaName(mailer), x.u.runs(c, name)
		name = "message"
	}
	if m == nil {
		return nil
	}
	at := site(n)
	pos, kws := x.arguments(callArgs(n))
	return x.libCall(at, x.recvOf(r).e, owner, name, append([]*ctree.Expr{methodRef(at, m)}, pos...), kws, unknown())
}
