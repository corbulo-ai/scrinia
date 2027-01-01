package java

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStatement: a method's name as Spring Data reads it. A property that the class has not itself is left out, and a name that says nothing
// has no statement.
func TestStatement(t *testing.T) {
	fields := map[string]bool{"status": true, "createdAt": true, "orderId": true, "isIn": true}
	for name, want := range map[string]string{
		"findByStatus":                           "select * from Vote where status = ?",
		"findAll":                                "select * from Vote",
		"findFirstByStatusOrderByCreatedAtDesc":  "select * from Vote where status = ?",
		"findDistinctByStatusAndCreatedAtBefore": "select * from Vote where status = ? and createdAt < ?",
		"findByStatusOrOrderId":                  "select * from Vote where status = ? or orderId = ?",
		"findByIsIn":                             "select * from Vote where isIn = ?",
		"findByCardSetEntity_CardSetIdAndStatus": "select * from Vote where status = ?",
		"existsByOrderId":                        "select count(*) from Vote where orderId = ?",
		"countByStatusNotIn":                     "select count(*) from Vote where status not in (?)",
		"deleteByStatusIgnoreCase":               "delete from Vote where status = ?",
		"removeAllByStatus":                      "delete from Vote where status = ?",
		"finder":                                 "", "deleter": "", "confirm": "", "updateStatus": "",
	} {
		text, ok := statement(name, "Vote", fields)
		require.Equal(t, want != "", ok, name)
		require.Equal(t, want, text, name)
	}
}
