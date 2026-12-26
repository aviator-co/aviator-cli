package main

import (
	"fmt"
	"text/tabwriter"
	"time"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/drafts"
	"github.com/spf13/cobra"
)

const checkInstructions = `
Go back through this conversation and the branch's diff. Add any decision a
reviewer could ask "why?" about that isn't above, fix the ones that no longer
read true, and remove duplicates and routine steps. Then show the user the list
and ask which to post once the PR has a review:
  aviator decisions draft submit r/<n> <number>...
`

func newDraftCheckCmd(target *draftTarget) *cobra.Command {
	return &cobra.Command{
		Use:   "check",
		Short: "Look over this branch's drafts before opening its PR",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if session := agentSession(); session != "" {
				if err := drafts.Prompted(session, drafts.BeforePR); err != nil {
					return errors.Wrap(err, "could not note the check")
				}
			}
			if err := newDraftListCmd(target).RunE(cmd, args); err != nil || decisionsFlags.JSON {
				return err
			}
			_, err := fmt.Fprint(cmd.OutOrStdout(), checkInstructions)
			return err
		},
	}
}

var momentLabels = map[drafts.Moment]string{
	drafts.DuringWork:  "during the work",
	drafts.AfterCommit: "after a commit reminder",
	drafts.BeforePR:    "at the check before a PR",
	drafts.Unknown:     "not known",
	drafts.Imported:    "imported",
}

func newDraftStatsCmd() *cobra.Command {
	var days int
	cmd := &cobra.Command{
		Use:   "stats",
		Short: "Count when decisions were recorded, and how many were posted or removed",
		Long: "Count the decisions recorded on this machine, over every repository and\n" +
			"branch. One counts as following a commit reminder or the check before a PR\n" +
			"when it's recorded within three minutes of it. Nothing is sent anywhere.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if days < 1 {
				return errors.New("--days must be at least 1")
			}
			counts, err := drafts.Stats(time.Now().AddDate(0, 0, -days))
			if err != nil {
				return err
			}
			if decisionsFlags.JSON {
				return writeJSON(cmd.OutOrStdout(), map[string]any{"days": days, "counts": counts})
			}
			if len(counts) == 0 {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "No decisions recorded in the last %d days.\n", days)
				return err
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "RECORDED\tTOTAL\tPOSTED\tNOT POSTED\tREMOVED")
			var total drafts.Count
			row := func(label string, c drafts.Count) {
				fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%d\n", label, c.Recorded, c.Posted, c.Waiting, c.Removed)
			}
			for _, m := range drafts.Moments {
				c, ok := counts[m]
				if !ok {
					continue
				}
				row(momentLabels[m], c)
				total.Recorded += c.Recorded
				total.Posted += c.Posted
				total.Waiting += c.Waiting
				total.Removed += c.Removed
			}
			row("all", total)
			return w.Flush()
		},
	}
	cmd.Flags().IntVar(&days, "days", 7, "how many days back to count")
	return cmd
}
