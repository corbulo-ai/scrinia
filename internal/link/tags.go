package link

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// EachTags calls f with every link unit's catalogue struct tags and their string pool (links[i] is unit i's link
// result), unit by unit; a failed unit is passed with nil tables and its failure's reason (its tags are unknown).
func EachTags(ctx context.Context, rd store.Reader, links []run.Result, f func(tags *model.OutputTags, s *model.Strings, failed model.Reason)) error {
	for _, r := range links {
		if r.State == run.StateFailed {
			f(nil, nil, r.Err.Reason)
			continue
		}
		o, err := readOutput(r.Output)
		if err != nil {
			return fmt.Errorf("%s: %w", r.ID.Name, err)
		}
		v, err := openPortions(ctx, rd, o.Portions)
		if err != nil {
			return fmt.Errorf("%s: %w", r.ID.Name, err)
		}
		if v.tables == nil {
			return errors.Join(fmt.Errorf("%w: link portion blob of %s without its tables", store.ErrCorrupt, r.ID.Name), v.close())
		}
		f(&v.tables.Tags, &v.tables.Strings, model.ReasonInvalid)
		if err := v.close(); err != nil {
			return err
		}
	}
	return nil
}
