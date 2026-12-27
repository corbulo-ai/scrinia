package catalog

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestPlainValue: by hand from YAML 1.2's core schema and .NET's format G15.
func TestPlainValue(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"1.10": "1.1", "3.0": "3", "0123456": "123456", "12e4": "120000", "0x1F": "31", "0o17": "15", ".5": "0.5", "+7": "7", "-0.50": "-0.5",
		"True": "true", "FALSE": "false", "1e15": "1E+15", "0.00001": "1E-05", "0.0001": "0.0001", "12345678901234567": "1.23456789012346E+16",
		"14": "14", "true": "true", "v1.10": "v1.10", "1.2.30": "1.2.30", "1_000": "1_000", "0x": "0x", "0x-1": "0x-1", "": "", "yes": "yes", "e5": "e5", "1e999": "1e999",
	} {
		assert.Equal(t, want, PlainValue(text), text)
	}
}
