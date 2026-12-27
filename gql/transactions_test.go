package gql_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestStoreTransactions: a statement of a transaction names the call that began it, one on the pool runs outside any. Where another
// statement begins a transaction on a connection that is not known, neither is said: the list is empty and not complete.
func TestStoreTransactions(t *testing.T) {
	t.Parallel()
	const known = `package m

import (
	"context"
	"database/sql"
)

func In(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM memo WHERE id = 1"); err != nil {
		return err
	}
	return tx.Commit()
}

func Out(ctx context.Context) error {
	db, err := sql.Open("sqlite", "file")
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "DELETE FROM memo WHERE id = 2")
	return err
}
`
	const raw = `package m

import (
	"context"
	"database/sql"
)

func Raw(ctx context.Context, conn *sql.Conn) error {
	_, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE")
	return err
}

func Del(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, "DELETE FROM memo WHERE id = 3")
	return err
}
`
	ask := func(files map[string]string) string {
		files["go.mod"] = "module example.com/m\n\ngo 1.22\n"
		files["schema.sql"] = "CREATE TABLE memo (id INTEGER PRIMARY KEY);\n"
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Pin: pinned(t, files), Session: sess},
			`{ tx: ops(callee: ["sql.Tx.ExecContext"], op: [Call]) { rows { ...in } } db: ops(callee: ["sql.DB.ExecContext"], op: [Call]) { rows { ...in } } }
			fragment in on Op { place storeTransactions { complete rows { place } } storeTouches { outsideTransaction transactionKnown } }`, gql.JSON)
		require.NoError(t, err)
		return out
	}
	require.JSONEq(t, `{"data":{"tx":{"rows":[
		{"place":"m.go:13","storeTransactions":{"complete":true,"rows":[{"place":"m.go:9"}]},"storeTouches":[{"outsideTransaction":false,"transactionKnown":true}]}]},"db":{"rows":[
		{"place":"m.go:24","storeTransactions":{"complete":true,"rows":[]},"storeTouches":[{"outsideTransaction":true,"transactionKnown":true}]}]}}}`, ask(map[string]string{"m.go": known}))
	require.JSONEq(t, `{"data":{"tx":{"rows":[]},"db":{"rows":[
		{"place":"m.go:14","storeTransactions":{"complete":false,"rows":[]},"storeTouches":[{"outsideTransaction":false,"transactionKnown":false}]}]}}}`, ask(map[string]string{"m.go": raw}))
}
