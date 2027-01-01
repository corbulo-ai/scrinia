package bindings

import (
	"context"
	"encoding/json"
	"fmt"
)

// WithRoles is ask of a graph whose reader has a table of what a call is to security (gql.Config.CallRoles), which Scrinia's own has
// not: the models then have a check at each call that a text from outside would do harm in. Without it the graph refuses the
// question, so it is not asked.
func WithRoles(ask Ask) Ask {
	return func(ctx context.Context, of, operation string, variables []byte) ([]byte, error) {
		if of != document && of != fromDocument || operation != "code" && operation != "from" {
			return ask(ctx, of, operation, variables)
		}
		asked := map[string]any{}
		if err := json.Unmarshal(variables, &asked); err != nil {
			return nil, fmt.Errorf("the variables of %s: %w", operation, err)
		}
		asked["roles"] = true
		given, err := json.Marshal(asked)
		if err != nil {
			return nil, fmt.Errorf("the variables of %s: %w", operation, err)
		}
		return ask(ctx, of, operation, given)
	}
}
