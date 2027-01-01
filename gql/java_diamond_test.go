package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestJava_diamondOfAMissingType: a class without a name that derives from a type whose library is not there, by new T<>() {…}, says nothing of
// its arguments: the file is read all the same, and so is what stands beside it.
func TestJava_diamondOfAMissingType(t *testing.T) {
	h := heldfixture.HoldJava(t, map[string]string{"p/Reader.java": `package p;
import com.absent.TypeReference;
import com.absent.Getter;

class Reader {
  Object read(String s) { return parse(s, new TypeReference<>() { }); }
  Getter<String> getter() { return new Getter<>() { public String get(String k) { return trimmed(k); } }; }
  Object parse(String s, Object type) { return trimmed(s); }
  static String trimmed(String s) { return s.trim(); }
}
`})
	var d struct {
		Ops struct {
			Rows []struct{ Place string }
		}
	}
	askHeld(t, h, `{ ops(callee: ["Reader.trimmed"]) { rows { place } } }`, &d)
	require.Len(t, d.Ops.Rows, 2)
}
