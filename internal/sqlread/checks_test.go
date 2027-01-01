package sqlread

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestChecks: what a check says of the columns, however it is written; what isn't read is said to be so, with the text.
func TestChecks(t *testing.T) {
	names := map[CheckKind]string{CheckUnread: "unread", CheckFilled: "filled", CheckExactlyOne: "one of", CheckAtLeastOne: "at least one of",
		CheckAtMostOne: "at most one of", CheckAllOrNone: "all or none of", CheckAllowed: "allowed"}
	for condition, want := range map[string]string{
		"num_nonnulls(a, b) = 1":                                         "one of a b",
		"(num_nonnulls(a, b, c) = 1)":                                    "one of a b c",
		"1 = num_nonnulls(a, b)":                                         "one of a b",
		"(a IS NULL) <> (b IS NULL)":                                     "one of a b",
		"(a IS NULL) != (b IS NULL)":                                     "one of a b",
		"(a IS NULL) = (b IS NOT NULL)":                                  "one of a b",
		"(a IS NOT NULL AND b IS NULL) OR (a IS NULL AND b IS NOT NULL)": "one of a b",
		"(a IS NOT NULL)::integer + (b IS NOT NULL)::integer = 1":        "one of a b",
		"num_nulls(a, b) = 1":                                            "one of a b",
		"a IS NOT NULL":                                                  "filled a",
		"a IS NOT NULL AND b IS NOT NULL":                                "filled a b",
		"a IS NOT NULL AND num_nonnulls(b, c) = 1":                       "filled a; one of b c",
		"num_nonnulls(a, b) >= 1":                                        "at least one of a b",
		"num_nonnulls(a, b) > 0":                                         "at least one of a b",
		"a IS NOT NULL OR b IS NOT NULL":                                 "at least one of a b",
		"num_nonnulls(a, b) <= 1":                                        "at most one of a b",
		"NOT (a IS NOT NULL AND b IS NOT NULL)":                          "at most one of a b",
		"(a IS NULL) = (b IS NULL)":                                      "all or none of a b",
		"num_nonnulls(a, b, c) IN (0, 3)":                                "unread a b c",
		"num_nonnulls(a,b,c,d,e,f,g,h,i,j,k,l,m,n) = 1":                  "one of a b c d e f g h i j k l m n",
		"state IN ('open', 'closed')":                                    "allowed state = open closed",
		"state IS NULL OR state IN ('open', 'closed')":                   "allowed state = open closed",
		"state = ANY (ARRAY['open'::text, 'closed'::text])":              "allowed state = open closed",
		"state IN ('open', 'closed') AND a IS NOT NULL":                  "allowed state = open closed; filled a",
		"char_length(name) <= 255":                                       "unread name",
		"a IS NOT NULL OR state = 'open'":                                "unread a state",
		"a IS NULL AND char_length(name) > 1":                            "unread a; unread name", // nobody may fill a: no form has that name
		"(a IS NULL AND b IS NULL) OR (a IS NOT NULL AND b IS NOT NULL AND c IS NOT NULL)": "unread a b c",
	} {
		t.Run(condition, func(t *testing.T) {
			st := ReadOne("CREATE TABLE t (\n  a int,\n  CONSTRAINT k CHECK (" + condition + ") NOT VALID\n)")
			require.Len(t, st.Table.Constraints, 1)
			c := st.Table.Constraints[0]
			var said []string
			for _, k := range c.Checks {
				s := names[k.Kind] + " " + strings.Join(k.Columns, " ")
				if k.Allowed != nil {
					s += " = " + strings.Join(k.Allowed, " ")
				}
				said = append(said, s)
			}
			require.Equal(t, want, strings.Join(said, "; "))
			require.Equal(t, condition, strings.TrimSpace(c.Condition))
			require.True(t, c.NotValid)
			require.Equal(t, 2, c.Line, fmt.Sprint(c))
		})
	}
}
