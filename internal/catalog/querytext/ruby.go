package querytext

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Ruby are the rules for Ruby's net-ldap: construct makes a filter of its text, and eq puts its value in as it is, so that a * in it matches
// anything (0.20.0 lib/net/ldap/filter.rb:340, :64, as the ticket on the role Query cites them; the gem is not read here). equals, begins, ends and
// contains escape what they are given (:148-172) and have no role. Argument 0 is a call's block.
var Ruby = &c.Package{ID: 386, Name: "querytextrb", Entries: inRuby()}

func inRuby() []c.Entry {
	filter := func(name string, at uint8) c.Entry {
		return c.Rule(c.M("ruby", "#<Class:Net::LDAP::Filter>", name), c.Entry{Source: "net-ldap 0.20.0 lib/net/ldap/filter.rb:64, 148-172, 340",
			Roles: []c.OperandRole{{Role: model.EffectQueryPart, At: c.Arg(at)}}})
	}
	return []c.Entry{filter("construct", 1), filter("eq", 2)}
}
