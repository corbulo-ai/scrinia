package gql

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// writeJSON writes the standard GraphQL response: data in selection order, then errors, then the hints under extensions. It is written compact: JSON
// is the programs' format (people and agents read Text), and indenting it cost 1.33–1.38 times the bytes of a flat
// answer and more of a nested one, in a second copy of the whole answer.
func writeJSON(res *out, errs []gqlError, hints []string) (string, error) {
	var b bytes.Buffer
	b.WriteString(`{"data":`)
	if err := writeValue(&b, res); err != nil {
		return "", err
	}
	if len(errs) > 0 {
		e, err := json.Marshal(errs)
		if err != nil {
			return "", fmt.Errorf("gql: writing errors: %w", err)
		}
		b.WriteString(`,"errors":`)
		b.Write(e)
	}
	if len(hints) > 0 {
		e, err := json.Marshal(map[string][]string{"hints": hints})
		if err != nil {
			return "", fmt.Errorf("gql: writing hints: %w", err)
		}
		b.WriteString(`,"extensions":`)
		b.Write(e)
	}
	b.WriteString("}")
	return b.String(), nil
}

func writeValue(b *bytes.Buffer, v any) error {
	switch t := v.(type) {
	case *out:
		if t == nil {
			b.WriteString("null")
			return nil
		}
		b.WriteString("{")
		for i, k := range t.keys {
			if i > 0 {
				b.WriteString(",")
			}
			kb, err := json.Marshal(k)
			if err != nil {
				return err
			}
			b.Write(kb)
			b.WriteString(":")
			if err := writeValue(b, t.vals[k]); err != nil {
				return err
			}
		}
		b.WriteString("}")
	case []*out:
		b.WriteString("[")
		for i, o := range t {
			if i > 0 {
				b.WriteString(",")
			}
			if err := writeValue(b, o); err != nil {
				return err
			}
		}
		b.WriteString("]")
	default:
		j, err := json.Marshal(t)
		if err != nil {
			return fmt.Errorf("gql: writing a value: %w", err)
		}
		b.Write(j)
	}
	return nil
}

// writeErrors answers a document that did not run: its errors only.
func writeErrors(errs []gqlError, f Format) (string, error) {
	if f == JSON {
		b, err := json.Marshal(map[string]any{"errors": errs})
		if err != nil {
			return "", fmt.Errorf("gql: writing errors: %w", err)
		}
		return string(b), nil
	}
	lines := make([]string, len(errs))
	for i, e := range errs {
		lines[i] = "error: " + e.Message
	}
	return strings.Join(lines, "\n"), nil
}
