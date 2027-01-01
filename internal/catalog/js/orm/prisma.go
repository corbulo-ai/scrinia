// Package orm is the catalogue of the TypeScript/JavaScript ORMs the indexed repositories use: Prisma
// (npm:@prisma/client) and TypeORM (npm:typeorm): their database operations (a store effect, StoreOp), their
// transactions (callbacks run inside one) and, for TypeORM, the decorated entity class's table (W12, ModelMap,
// keyed on the resolved decorator).
//
// Prisma's client is what `prisma generate` writes into node_modules/.prisma/client: @prisma/client's entry only
// re-exports it (`export * from '.prisma/client/default'`, whose `export * from './index'` declares
// PrismaClient), so PrismaClient's members are keyed on npm:.prisma/client. Its model delegates
// (prisma.user.findMany) are members of the generated types: absent from the checkout, so a call of one is Open
// (GeneratedCodeAbsent) until the schema file (schema.prisma, a data file) is read — not stated here. A generator
// with a custom output path makes the client a module of the checkout, which these keys do not name.
package orm

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"prisma", "typeorm"}

const prisma = "npm:.prisma/client"

// Package is the ORM catalogue package.
var Package = &c.Package{ID: 48, Name: "orm", Entries: append(prismaEntries(), typeormEntries()...)}

// tx is a transaction around the callback at fn, called only when it is a function value: begun before it runs
// (now), committed when its promise fulfils, rolled back when it rejects; the callee's promise settles as the
// callback's.
func tx(n uint8, client, fn c.Endpoint) *s.S {
	return s.Sig(n).Fresh().Calls(c.Callback{Function: fn, When: c.WhenNow, Params: []c.Passed{c.Made()}, Results: s.Ret(s.P(s.R0.Elem())), Awaited: true,
		If: c.Arity(fn, c.FormFunction)}).
		Catches().Event(c.EventTxBegin, client).Event(c.EventTxEnd, client).Label(model.LabelTransaction)
}

func prismaEntries() []c.Entry {
	pc := "PrismaClient"
	store := func() *s.S { return s.AsyncMade(2).Variadic().Label(model.LabelStore) }
	with := func(e c.Entry, a c.Access) c.Entry {
		e.Access = []c.Access{a}
		return e
	}
	// the operations on a model, and a query written as a template: lang/typescript puts the statement that the call sends on it
	// (generated_client_calls.go), with the values of its parameters
	text, values := c.Named(200, "sends statement"), c.Named(201, "sends values")
	sent := func(e c.Entry) c.Entry {
		e.Access = []c.Access{c.ByStatement(model.LabelStore, text)}
		e.Roles = append(e.Roles, c.OperandRole{Role: model.EffectQuery, At: text}, c.OperandRole{Role: model.EffectQueryParam, At: values})
		e.RolesComplete = true
		return e
	}
	var out []c.Entry
	for _, name := range Operations {
		out = append(out, c.Rule(c.M(prisma, "ModelDelegate", name), sent(store().Entry())))
	}
	return append(out, []c.Entry{
		c.Rule(c.M(prisma, pc, "constructor"), s.Sig(1).Void().Entry()),
		c.Rule(c.M(prisma, pc, "$connect"), s.AsyncMade(0).Label(model.LabelNetwork, model.LabelStore).Entry()),
		c.Rule(c.M(prisma, pc, "$disconnect"), s.AsyncMade(0).Label(model.LabelNetwork, model.LabelStore).Entry()),
		// $transaction(fn, options) runs fn in an interactive transaction; $transaction([...]) calls nothing and
		// resolves to the array of the queries' results (the queries carry their own store effect)
		c.Rule(c.M(prisma, pc, "$transaction"), tx(2, s.Self, s.A0).Into(s.R0.Elem().Elem(), s.A0.Elem().Elem()).Entry()),
		// $executeRaw runs a statement and resolves to the count of rows it changed (a write); $queryRaw runs a query
		// and resolves to its rows: its SQL's verb decides (the Unsafe form's argument 0 is the text; the tagged
		// template form's is its strings, which state no text a literal reads)
		c.Rule(c.M(prisma, pc, "$queryRaw"), sent(store().Entry())),
		c.Rule(c.M(prisma, pc, "$executeRaw"), sent(store().Entry())),
		// an extended client is the client, as far as what its calls send
		c.Rule(c.M(prisma, pc, "$extends"), s.Sig(1).Alias(s.Self).Entry()),
		with(c.Rule(c.M(prisma, pc, "$queryRawUnsafe"), store().Entry()), c.ByStatement(model.LabelStore, s.A0)),
		with(c.Rule(c.M(prisma, pc, "$executeRawUnsafe"), store().Entry()), c.Write(model.LabelStore)),
		c.Rule(c.M(prisma, pc, "$on"), s.Listener(2, 0, 1, c.WhenRepeated).Entry()),
		c.Rule(c.M(prisma, pc, "$use"), s.Sig(1).Void().Calls(c.Callback{Function: s.A0, When: c.WhenRepeated, Params: []c.Passed{c.Made(), c.Made()}}).Entry()),
	}...)
}

// Operations are the methods of a model's delegate.
var Operations = []string{"findUnique", "findUniqueOrThrow", "findFirst", "findFirstOrThrow", "findMany", "create", "createMany", "createManyAndReturn", "update", "updateMany",
	"updateManyAndReturn", "upsert", "delete", "deleteMany", "count", "aggregate", "groupBy"}
