package golang

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLanguage_Runtime(t *testing.T) {
	tests := []struct {
		pkg  string
		want bool
	}{
		{"runtime", true},
		{"internal/runtime/atomic", true},
		{"internal/runtime/maps", true},
		{"runtime/internal/sys", true},
		{"runtime/debug", false},
		{"runtime/pprof", false},
		{"internal/runtimex", false},
		{"sync", false},
		{"example.com/runtime", false},
	}
	l := &Language{}
	for _, tt := range tests {
		t.Run(tt.pkg, func(t *testing.T) {
			assert.Equal(t, tt.want, l.Runtime(tt.pkg))
		})
	}
}
