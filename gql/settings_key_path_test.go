package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// TestFileSettings_keyOfMap: the place of a key among others is shown, and nothing beside it is shown that was not.
func TestFileSettings_keyOfMap(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"metrics/deployments.yml": "key_path: counts_monthly.deployments\nother:\n  key_path: kqzjxw.fhwqpt\nprivate_key_path: counts_monthly.deployments\n" +
		"password: counts_monthly.deployments\napi_key_name: counts_monthly.deployments\nkey: counts_monthly.deployments\nkey_name: opensesame\n"})
	roles, err := gql.NewCallRoleTable(nil, withheld.Options{{Programs: []string{"forge"}, Flags: []string{"--private-key"}}})
	require.NoError(t, err)
	out, err := gql.Run(t.Context(), gql.Config{Reader: h.Reader, Session: newSession(t), CallRoles: roles}, `{ fileSettings(in: "metrics/") { total rows(first: 20) { place value withheld } } }`, gql.JSON)
	require.NoError(t, err)
	require.JSONEq(t, `{"data": {"fileSettings": {"total": 7, "rows": [
		{"place": "metrics/deployments.yml:1", "value": "counts_monthly.deployments", "withheld": false},
		{"place": "metrics/deployments.yml:3", "value": null, "withheld": true}, {"place": "metrics/deployments.yml:4", "value": null, "withheld": true},
		{"place": "metrics/deployments.yml:5", "value": null, "withheld": true}, {"place": "metrics/deployments.yml:6", "value": null, "withheld": true},
		{"place": "metrics/deployments.yml:7", "value": null, "withheld": true}, {"place": "metrics/deployments.yml:8", "value": null, "withheld": true}]}}}`, out)
}
