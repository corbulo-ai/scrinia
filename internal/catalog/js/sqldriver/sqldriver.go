// Package sqldriver is the catalogue of the TypeScript/JavaScript SQL drivers: node-postgres (npm:pg) and mysql2
// (npm:mysql2, its promise API npm:mysql2/promise). A query call runs the statement text it is given (argument 0)
// with the parameters of its values list (argument 1: $1, ? bound in order to the list's elements) and resolves to
// the result: a store effect whose direction the statement's verb decides, and the operands the persisted-data run
// reads the statement and its parameters from.
package sqldriver

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"mysql2"}

// Package is the SQL-driver catalogue package.
var Package = &c.Package{ID: 320, Name: "sqldriver", Entries: entries()}

// query is a driver's query(text, values): node-postgres lib/client.js Client.prototype.query (pg@8.11.3: a text
// config's values are the parameters, the promise resolves to the Result), lib/pool.js Pool.prototype.query (on a
// client it acquires: the same), mysql2 lib/base/connection.js query/execute (sql, values) and their promise
// wrappers (promise.js).
func query() c.Entry {
	return s.AsyncMade(2).Label(model.LabelStore).Role(model.EffectQuery, c.Arg(0)).Role(model.EffectQueryParam, c.Arg(1)).
		Access(c.ByStatement(model.LabelStore, c.Arg(0))).Entry()
}

func entries() []c.Entry {
	var out []c.Entry
	for _, recv := range []string{"Pool", "Client", "PoolClient"} {
		out = append(out, c.Rule(c.M("npm:pg", recv, "query"), query()))
	}
	for _, pkg := range []string{"npm:mysql2", "npm:mysql2/promise"} {
		for _, recv := range []string{"Connection", "Pool", "PoolConnection"} {
			for _, m := range []string{"query", "execute"} {
				out = append(out, c.Rule(c.M(pkg, recv, m), query()))
			}
		}
	}
	return out
}
