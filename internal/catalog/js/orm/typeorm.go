package orm

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const typeorm = "npm:typeorm"

// reads are the find operations of a Repository and an EntityManager; one resolves to an entity or null.
var reads = []struct {
	name  string
	maybe bool
}{{"find", false}, {"findBy", false}, {"findAndCount", false}, {"findOne", true}, {"findOneBy", true},
	{"findOneOrFail", false}, {"findOneByOrFail", false}, {"count", false}, {"countBy", false}, {"exist", false},
	{"exists", false}, {"existsBy", false}, {"sum", false}, {"average", false}, {"minimum", false}, {"maximum", false}}

// writes are the write operations, and query (raw SQL: its statement's verb decides its direction); save and remove
// resolve to the entity they were given.
var writes = []string{"insert", "update", "upsert", "delete", "softDelete", "restore", "increment", "decrement", "clear", "query"}

func typeormEntries() []c.Entry {
	var out []c.Entry
	read, write := []c.Access{c.Read(model.LabelStore)}, []c.Access{c.Write(model.LabelStore)}
	with := func(e c.Entry, a []c.Access) c.Entry {
		e.Access = a
		return e
	}
	for _, recv := range []string{"Repository", "EntityManager"} {
		for _, r := range reads {
			e := s.AsyncMade(2).Label(model.LabelStore)
			if r.maybe {
				e.Open() // the fulfilled value may be null: a part's nullishness has no slot in a result contract
			}
			out = append(out, with(ruleAt(c.M(typeorm, recv, r.name), e), read))
		}
		for _, w := range writes {
			a := write
			if w == "query" {
				a = []c.Access{c.ByStatement(model.LabelStore, s.A0)} // raw SQL: its verb decides
			}
			out = append(out, with(ruleAt(c.M(typeorm, recv, w), s.AsyncMade(3).Label(model.LabelStore)), a))
		}
		// save and remove write the columns the database generates (id, timestamps, version; remove clears the id)
		// into the entity given and resolve to it
		out = append(out,
			with(ruleAt(c.M(typeorm, recv, "save"), s.Sig(2).Fresh().Into(s.R0.Elem(), s.A0).Clears(s.A0.Elem()).Label(model.LabelStore)), write),
			with(ruleAt(c.M(typeorm, recv, "remove"), s.Sig(2).Fresh().Into(s.R0.Elem(), s.A0).Clears(s.A0.Elem()).Label(model.LabelStore)), write),
			ruleAt(c.M(typeorm, recv, "create"), s.Sig(1).Fresh().DeriveInto(s.R0.Elem(), s.A0.Elem())),
			ruleAt(c.M(typeorm, recv, "createQueryBuilder"), s.Sig(2).Fresh()),
		)
	}
	qb := "SelectQueryBuilder"
	for _, name := range []string{"getMany", "getOne", "getRawMany", "getRawOne", "getCount", "getManyAndCount", "stream"} {
		out = append(out, with(ruleAt(c.M(typeorm, qb, name), s.AsyncMade(0).Label(model.LabelStore)), read))
	}
	for _, name := range []string{"where", "andWhere", "orWhere", "leftJoinAndSelect", "innerJoinAndSelect", "orderBy", "skip", "take",
		"limit", "offset", "select", "addSelect", "groupBy"} {
		out = append(out, ruleAt(c.M(typeorm, qb, name), s.Sig(2).Alias(s.Self).DeriveInto(s.Self, s.A0, s.A1)))
	}
	// execute and setParameter(s) are the base QueryBuilder's (SelectQueryBuilder inherits them)
	out = append(out, ruleAt(c.M(typeorm, "QueryBuilder", "execute"), s.AsyncMade(0).Label(model.LabelStore)))
	for _, name := range []string{"setParameter", "setParameters"} {
		out = append(out, ruleAt(c.M(typeorm, "QueryBuilder", name), s.Sig(2).Alias(s.Self).DeriveInto(s.Self, s.A0, s.A1)))
	}
	return append(out,
		c.Rule(c.M(typeorm, "DataSource", "initialize"), s.AsyncMade(0).Label(model.LabelNetwork, model.LabelStore).Entry()),
		c.Rule(c.M(typeorm, "DataSource", "destroy"), s.AsyncMade(0).Label(model.LabelNetwork, model.LabelStore).Entry()),
		with(c.Rule(c.M(typeorm, "DataSource", "query"), s.AsyncMade(2).Label(model.LabelStore).Entry()),
			[]c.Access{c.ByStatement(model.LabelStore, s.A0)}),
		// getRepository returns the data source's cached repository: the same object every call
		c.Rule(c.M(typeorm, "DataSource", "getRepository"), s.Sig(1).Entry()),
		// transaction(fn) and transaction(isolationLevel, fn): the work is the last argument
		c.Rule(c.M(typeorm, "DataSource", "transaction"), tx(2, s.Self, c.LastFunc()).Entry()),
		c.Rule(c.M(typeorm, "EntityManager", "transaction"), tx(2, s.Self, c.LastFunc()).Entry()),
		// @Entity(name) maps the decorated class to its table; without a name the table is named after the class
		c.Rule(c.Fn(typeorm, "Entity"), s.Sig(2).Fresh().Wire(c.Wiring{Kind: c.WireModel, Path: s.P(s.A0), Target: true}).Entry()),
	)
}

// ruleAt is a rule for callee from a contract built in a loop (its source is the loop's line).
//
//go:noinline
func ruleAt(callee c.Callee, sh *s.S) c.Entry {
	e := sh.Entry()
	e.Callee, e.Source = callee, c.Here()
	return e
}
