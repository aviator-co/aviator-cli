package drafts

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
)

// Submit posts the numbered drafts to a review in one request and returns the
// ones it posted. Drafts with nothing new are skipped, so repeating a submit
// is safe, including one that failed without saying whether it was recorded.
func Submit(ctx context.Context, client *api.Client, b Branch, review int, numbers []int) ([]Draft, error) {
	var sent []Draft
	err := Update(ctx, b, func(list *List, save func() error) error {
		var picked []*Draft
		for _, n := range numbers {
			d, err := list.Find(n)
			if err != nil {
				return err
			}
			if d.Posted != nil && d.Posted.Review != review {
				return errors.Errorf("draft %d is already on r/%d", n, d.Posted.Review)
			}
			if !slices.Contains(picked, d) {
				picked = append(picked, d)
			}
		}
		if err := settleUncertain(ctx, client, list, picked); err != nil {
			return err
		}
		if err := save(); err != nil {
			return err
		}
		for _, d := range picked {
			if d.Posted != nil && d.Posted.Review != review {
				return errors.Errorf("an earlier submit already put draft %d on r/%d", d.Number, d.Posted.Review)
			}
		}
		picked = slices.DeleteFunc(picked, func(d *Draft) bool { return !d.Unposted() })
		if len(picked) == 0 {
			return nil
		}

		items := make([]map[string]any, len(picked))
		for i, d := range picked {
			items[i] = payload(d)
			d.SendingTo = review
		}
		body, err := json.Marshal(map[string]any{"decisions": items})
		if err != nil {
			return err
		}
		if err := save(); err != nil {
			return err
		}
		resp, err := client.ApplyDecisions(ctx, review, body)
		if err != nil {
			var apiErr *api.Error
			if errors.As(err, &apiErr) && apiErr.Status < http.StatusInternalServerError {
				for _, d := range picked {
					d.SendingTo = 0
				}
				return errors.Append(err, save())
			}
			return errors.WithMessage(err, "it's not clear whether the drafts were posted; run the same submit again to check and finish")
		}
		if len(resp.Decisions) != len(picked) {
			return errors.Errorf("sent %d drafts but the review returned %d; run the same submit again to check",
				len(picked), len(resp.Decisions))
		}
		for i, d := range picked {
			markPosted(d, review, resp.Decisions[i].ID)
			sent = append(sent, *d)
		}
		return nil
	})
	return sent, err
}

func markPosted(d *Draft, review, id int) {
	d.Posted = &Posted{Review: review, ID: id, At: time.Now().UTC(), Comments: len(d.Comments)}
	d.Changed = nil
	d.SendingTo = 0
}

func payload(d *Draft) map[string]any {
	fields := map[string]any{"title": d.Title, "type": d.Type, "author": d.Author}
	if d.Summary != "" {
		fields["summary"] = d.Summary
	}
	if d.Outcome != "" {
		fields["outcome"], fields["resolution"] = d.Outcome, d.Resolution
	}
	if d.Anchor != nil {
		fields["anchor"] = d.Anchor
	}
	comments := d.Comments
	if d.Posted != nil {
		comments = comments[d.Posted.Comments:]
		changed := map[string]any{"id": d.Posted.ID}
		for _, field := range d.Changed {
			changed[field] = fields[field]
			changed["author"] = d.Author
			if field == "outcome" {
				changed["resolution"] = d.Resolution
			}
		}
		// Without this, the server reopens a settled decision on any comment.
		if d.Outcome != "" && len(comments) > 0 {
			changed["reopen"] = false
		}
		fields = changed
	}
	if len(comments) > 0 {
		fields["comments"] = comments
	}
	return fields
}

// settleUncertain works out whether drafts left over from a submit that never
// heard back are on their review, since posting those again would repeat them.
func settleUncertain(ctx context.Context, client *api.Client, list *List, picked []*Draft) error {
	claimed := map[[2]int]bool{}
	for i := range list.Drafts {
		if p := list.Drafts[i].Posted; p != nil {
			claimed[[2]int{p.Review, p.ID}] = true
		}
	}
	onReview := map[int][]api.Decision{}
	for _, d := range picked {
		review := d.SendingTo
		if review == 0 {
			continue
		}
		if d.Posted != nil {
			remote, err := client.GetDecision(ctx, review, d.Posted.ID)
			if err != nil {
				return err
			}
			if changeArrived(d, remote) {
				markPosted(d, review, d.Posted.ID)
			}
			d.SendingTo = 0
			continue
		}
		if _, ok := onReview[review]; !ok {
			all, err := listAll(ctx, client, review)
			if err != nil {
				return err
			}
			onReview[review] = all
		}
		d.SendingTo = 0
		for _, remote := range onReview[review] {
			if remote.Title == d.Title && remote.Type == d.Type && !claimed[[2]int{review, remote.ID}] {
				claimed[[2]int{review, remote.ID}] = true
				markPosted(d, review, remote.ID)
				break
			}
		}
	}
	return nil
}

// changeArrived checks one part of the change, since the server records all of
// it or none.
func changeArrived(d *Draft, remote *api.Decision) bool {
	if len(d.Comments) > d.Posted.Comments {
		last := d.Comments[len(d.Comments)-1].Body
		return slices.ContainsFunc(remote.Comments, func(c api.DecisionComment) bool { return c.Body == last })
	}
	for _, field := range d.Changed {
		switch {
		case field == "outcome" && (remote.Outcome != d.Outcome || remote.Resolution != d.Resolution),
			field == "title" && remote.Title != d.Title,
			field == "summary" && remote.Summary != d.Summary,
			field == "type" && remote.Type != d.Type:
			return false
		}
	}
	return true
}

func listAll(ctx context.Context, client *api.Client, review int) ([]api.Decision, error) {
	var all []api.Decision
	for page := 1; ; page++ {
		resp, err := client.ListDecisions(ctx, review, api.ListDecisionsParams{Page: page, PerPage: 100})
		if err != nil {
			return nil, err
		}
		all = append(all, resp.Decisions...)
		if !resp.HasMore {
			return all, nil
		}
	}
}
