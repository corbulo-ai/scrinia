package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStatementAccess: the verb class of a statement's first keyword, every answer read from the SQL grammar.
func TestStatementAccess(t *testing.T) {
	const no = AccessInvalid
	for _, tc := range []struct {
		text string
		want EffectAccess
	}{
		{"SELECT password FROM users WHERE username=$1", AccessRead},
		{"\n\t\tSELECT\n\t\t\tid\n\t\tFROM feeds", AccessRead},
		{"select count(*) from entries", AccessRead},
		{"  -- the user's row\n  SELECT 1", AccessRead},
		{"/* hint */ SELECT 1", AccessRead},
		{"(SELECT a FROM t) UNION (SELECT b FROM u)", AccessRead},
		{"SELECT id FROM t FOR UPDATE", AccessRead},
		{"SHOW server_version", AccessRead},
		{"VALUES (1), (2)", AccessRead},
		{"INSERT INTO users (username) VALUES ($1) RETURNING id", AccessWrite},
		{"update users set last_login_at=now() where id=$1", AccessWrite},
		{"DELETE FROM sessions WHERE token=$1", AccessWrite},
		{"REPLACE INTO kv VALUES (?, ?)", AccessWrite},
		{"UPSERT INTO t VALUES (1)", AccessWrite},
		{"MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN UPDATE SET v = s.v", AccessWrite},
		{"CREATE TABLE t (id int)", AccessWrite},
		{"ALTER TABLE t ADD COLUMN c int", AccessWrite},
		{"DROP INDEX i", AccessWrite},
		{"TRUNCATE entries", AccessWrite},
		{"WITH recent AS (SELECT id FROM e ORDER BY id DESC LIMIT 10) SELECT * FROM recent", AccessRead},
		{"WITH RECURSIVE t(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM t WHERE n < 5) SELECT n FROM t", AccessRead},
		{"WITH a AS (SELECT 1), b AS MATERIALIZED (SELECT 2) SELECT * FROM a, b", AccessRead},
		{"WITH gone AS (DELETE FROM e WHERE read RETURNING id) SELECT count(*) FROM gone", AccessWrite},
		{"WITH s AS (SELECT id FROM e) UPDATE e SET read = true WHERE id IN (SELECT id FROM s)", AccessWrite},
		{"EXPLAIN SELECT * FROM t", AccessRead},
		{"EXPLAIN QUERY PLAN SELECT * FROM t", AccessRead},
		{"EXPLAIN DELETE FROM t", AccessRead},
		{"EXPLAIN ANALYZE DELETE FROM t", AccessWrite},
		{"EXPLAIN (ANALYZE, BUFFERS) SELECT 1", AccessRead},
		{"EXPLAIN (ANALYZE false) DELETE FROM t", no},
		{"SELECT * INTO backup FROM t", no},
		{"SELECT 'INSERT' AS verb", AccessRead},
		{"PRAGMA foreign_keys = ON", no},
		{"SET search_path TO app", no},
		{"BEGIN", no},
		{"CALL refresh()", no},
		{"COPY t FROM STDIN", no},
		{"", no},
		{"   ", no},
		{"WITH x AS (SELECT ", no},
		{"/* unterminated", no},
		{"\"SELECT\" FROM t", no},
		{"%s FROM t", no},
	} {
		got, ok := StatementAccess(tc.text)
		require.Equal(t, tc.want != no, ok, "%q", tc.text)
		require.Equal(t, tc.want, got, "%q", tc.text)
	}
}

// TestOpenFlagsAccess: the POSIX access mode bits (O_RDONLY 0, O_WRONLY 1, O_RDWR 2; Linux O_CREAT 0x40, O_TRUNC
// 0x200, O_APPEND 0x400, O_CLOEXEC 0x80000).
func TestOpenFlagsAccess(t *testing.T) {
	for _, tc := range []struct {
		flags uint64
		want  EffectAccess
		ok    bool
	}{
		{0, AccessRead, true},
		{1, AccessWrite, true},
		{2, AccessWrite, true},
		{1 | 0x40 | 0x200, AccessWrite, true},
		{2 | 0x400, AccessWrite, true},
		{0x40, AccessInvalid, false},    // O_RDONLY|O_CREATE: creates the file, a platform bit
		{0x80000, AccessInvalid, false}, // O_RDONLY|O_CLOEXEC: a read, a platform bit
		{3, AccessInvalid, false},
	} {
		got, ok := OpenFlagsAccess(tc.flags)
		require.Equal(t, tc.ok, ok, "%#x", tc.flags)
		require.Equal(t, tc.want, got, "%#x", tc.flags)
	}
}

// TestOpenModeAccess: fopen-style modes and Node's fs flags (node fs.md "File system flags").
func TestOpenModeAccess(t *testing.T) {
	for _, tc := range []struct {
		mode string
		want EffectAccess
		ok   bool
	}{
		{"r", AccessRead, true},
		{"rs", AccessRead, true},
		{"rb", AccessRead, true},
		{"r+", AccessWrite, true},
		{"rs+", AccessWrite, true},
		{"w", AccessWrite, true},
		{"wx", AccessWrite, true},
		{"w+", AccessWrite, true},
		{"a", AccessWrite, true},
		{"ax+", AccessWrite, true},
		{"as", AccessWrite, true},
		{"", AccessInvalid, false},
		{"utf8", AccessInvalid, false},
		{"s", AccessInvalid, false},
	} {
		got, ok := OpenModeAccess(tc.mode)
		require.Equal(t, tc.ok, ok, "%q", tc.mode)
		require.Equal(t, tc.want, got, "%q", tc.mode)
	}
}
