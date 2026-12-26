package drafts

import (
	"context"
	"slices"

	"emperror.dev/errors"
)

// Move takes the numbered drafts off one branch's list and adds them to
// another's under new numbers. The source is saved last, so an interrupted
// move leaves a copy behind rather than losing a draft.
func Move(ctx context.Context, from, to Branch, numbers []int) ([]Draft, error) {
	var moved []Draft
	err := Update(ctx, from, func(src *List, _ func() error) error {
		for _, n := range numbers {
			d, err := src.Find(n)
			if err != nil {
				return err
			}
			if d.Posted != nil || d.SendingTo != 0 {
				return errors.Errorf("draft %d has already been submitted, so it can't move", n)
			}
		}
		err := Update(ctx, to, func(dst *List, _ func() error) error {
			for _, n := range slices.Compact(slices.Sorted(slices.Values(numbers))) {
				d, _ := src.Find(n)
				moved = append(moved, *dst.Add(*d))
			}
			return nil
		})
		if err != nil {
			return err
		}
		src.Drafts = slices.DeleteFunc(src.Drafts, func(d Draft) bool {
			return d.RemovedAt == nil && slices.Contains(numbers, d.Number)
		})
		return nil
	})
	return moved, err
}
