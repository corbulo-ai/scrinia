package fronts

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSays(t *testing.T) {
	for name, want := range map[string][2]bool{
		"tower-http.trace::TraceLayer":                                   {false, true},
		"tower-http.trace::layer::TraceLayer.new_for_http":               {false, true},
		"tower-http.validate_request::ValidateRequestHeaderLayer::basic": {true, true},
		"tower-http.trace::TraceLayerOfMine":                             {false, false},
		"mine.trace::TraceLayer":                                         {false, false},
		"django.contrib.auth.decorators.login_required":                  {true, true},
		"django.contrib.auth.decorators.login":                           {false, false},
		"":                                                               {false, false},
	} {
		refuses, known := Says(name)
		require.Equal(t, want, [2]bool{refuses, known}, name)
	}
}
