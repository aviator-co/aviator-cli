package main

import (
	"fmt"
	"strings"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/dustin/go-humanize/english"
	"github.com/spf13/cobra"
)

// errorUnconfirmed is the item error for a GitHub write that may have gone
// through, which must not be sent again.
const errorUnconfirmed = "unconfirmed"

var commentsApplyFlags struct {
	File string
}

var commentsApplyCmd = &cobra.Command{
	Use:   "apply <id>",
	Short: "Open, reply to, edit, and resolve comment threads from a JSON batch file",
	Long: "Apply a batch of thread changes from a JSON file (- reads stdin). The\n" +
		"file is sent as is and the server checks it. Each item commits on its\n" +
		"own and the rest still apply when one fails, except line comments (see\n" +
		"below). A failed item changes nothing, except on GitHub. An item sent\n" +
		"again applies again, so send only the failed items again.\n" +
		"\n" +
		"  {\"threads\": [\n" +
		"    {\"anchor\": {\"type\": \"criterion\", \"stable_key\": \"3f2a...\"},\n" +
		"     \"author\": {\"role\": \"coding_agent\", \"model\": \"claude-fable-5-1\", \"harness\": \"claude-code\"},\n" +
		"     \"comments\": [{\"body\": \"why this criterion can't pass yet\"}]},\n" +
		"    {\"anchor\": {\"type\": \"line\", \"pr_number\": 12, \"path\": \"src/app.py\",\n" +
		"                \"line\": 42, \"commit_sha\": \"9f1c...\"},\n" +
		"     \"author\": {\"role\": \"review_agent\"}, \"comments\": [{\"body\": \"this can be null\"}]},\n" +
		"    {\"id\": \"av_12\", \"author\": {\"role\": \"person\"},\n" +
		"     \"comments\": [{\"body\": \"a reply\"}, {\"id\": \"av_14\", \"body\": \"an edited comment\"}],\n" +
		"     \"resolved\": true},\n" +
		"    {\"id\": \"av_20\", \"author\": {\"role\": \"person\"}, \"outcome\": \"fixed\", \"resolution\": \"why\"},\n" +
		"    {\"id\": \"gh_301\", \"author\": {\"role\": \"coding_agent\"},\n" +
		"     \"comments\": [{\"body\": \"Fixed in abc1234.\"}], \"resolved\": true}\n" +
		"  ]}\n" +
		"\n" +
		"An item without an id opens a thread and needs an anchor and a first\n" +
		"comment; the rest of its comments are replies. An anchor has a type\n" +
		"(criterion, intent, scenario, step, evidence, line) and the one id that\n" +
		"type takes: a criterion's stable_key or baseline_invariant_id,\n" +
		"scenario_id, scenario_step_id, or evidence_id; intent takes none, and\n" +
		"line takes the fields below.\n" +
		"\n" +
		"A line anchor comments on a line of a pull request's diff, on GitHub as\n" +
		"you. commit_sha is the head commit of that diff. A removed line also takes\n" +
		"side: left and base_sha, the base commit GitHub gives for the pull request\n" +
		"(baseRefOid), not a local merge base, and its line is the old file's\n" +
		"number. The item takes one comment and no resolved.\n" +
		"\n" +
		"The line comments of a batch on the same pull request with the same\n" +
		"commit_sha and base_sha post as one GitHub review, so they apply or fail\n" +
		"together. To keep added and removed lines in one review, send the same\n" +
		"base_sha on all of them.\n" +
		"\n" +
		"Set an author on every line comment and GitHub reply an agent wrote:\n" +
		"without one it shows as your own. Aviator keeps the author; GitHub is\n" +
		"never told it.\n" +
		"\n" +
		"An item with an id changes the thread holding that comment, which can be\n" +
		"any of its comments. A comment without an id is a reply; one with an id\n" +
		"edits that comment of the thread and has only id and body. resolved:\n" +
		"true or false then resolves or reopens the thread. New comments without\n" +
		"an author take the item's, a role of person, coding_agent, or\n" +
		"review_agent with model, harness, and skills when you know them.\n" +
		"\n" +
		"A decision's thread can't be resolved: settle its decision with outcome\n" +
		"(fixed, intended, accepted_risk, follow_up, withdrawn, decided) and\n" +
		"resolution instead.\n" +
		"\n" +
		"A GitHub thread (gh_ ids) takes one reply, its author, and resolved,\n" +
		"nothing else. The reply and resolved go to GitHub as you, as a line\n" +
		"comment does, so your GitHub account must be connected to\n" +
		"Aviator. resolved goes first and stays if the reply then fails. A\n" +
		"conversation comment can't be resolved, and a reply to one starts a\n" +
		"new thread. At most 10 GitHub items, replies and line comments\n" +
		"together, go in one batch. An item that fails as unconfirmed may\n" +
		"already be on GitHub, and Aviator may not have it yet: look for it on\n" +
		"the pull request on GitHub before sending it again.\n" +
		"\n" +
		"Exits non-zero when any item failed. The server answers once the whole\n" +
		"batch has run, which can take minutes with GitHub items, and a gateway\n" +
		"can cut the request off first while the server may still be applying\n" +
		"it. If the request fails after sending, wait a minute, then check with\n" +
		"`aviator comments list` before resending.",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		runbookNumber, err := parseRunbookID(args[0])
		if err != nil {
			return err
		}
		body, err := readPayloadFile(commentsApplyFlags.File)
		if err != nil {
			return err
		}
		client, err := api.NewClient()
		if err != nil {
			return err
		}
		resp, err := client.ApplyComments(cmd.Context(), runbookNumber, body)
		if err != nil {
			return commentsApplyError(err)
		}
		if commentsFlags.JSON {
			if err := printJSON(newCommentResultsJSON(runbookNumber, resp.Results)); err != nil {
				return err
			}
		} else {
			fmt.Print(formatCommentResults(runbookNumber, resp.Results))
		}
		return commentResultsError(resp.Results)
	},
}

// formatCommentResults renders one line per item, in request order, with the
// thread's id when it applied and the error when it didn't.
func formatCommentResults(runbookNumber int, results []api.CommentResult) string {
	var b strings.Builder
	failed := countFailed(results)
	fmt.Fprintf(&b, "%s: %s applied, %d failed\n", formatRunbookID(runbookNumber),
		english.Plural(len(results)-failed, "item", ""), failed)
	for i := range results {
		r := &results[i]
		if r.OK && r.Thread != nil {
			fmt.Fprintf(&b, "  %s %d %s %s\n", colors.Success("✓"), i+1, r.Thread.ID,
				colors.Faint(formatCommentAnchor(&r.Thread.Anchor)))
			continue
		}
		fmt.Fprintf(&b, "  %s %d %s: %s\n", colors.Failure("✗"), i+1, r.Error, r.Message)
		if r.Error == errorUnconfirmed {
			fmt.Fprintf(&b, "      %s\n", colors.Faint("It may be on GitHub already; check before sending it again."))
		}
	}
	return b.String()
}

func countFailed(results []api.CommentResult) int {
	n := 0
	for i := range results {
		if !results[i].OK {
			n++
		}
	}
	return n
}

// commentsApplyError says when items may have applied despite the error, so
// the batch isn't blindly sent again and its GitHub writes posted twice.
func commentsApplyError(err error) error {
	var maybe *api.MaybeAppliedError
	if errors.As(err, &maybe) {
		return errors.Errorf("%v; items may have applied and posted to GitHub, and the server may still "+
			"be applying them, so wait a minute, then check with `aviator comments list` or "+
			"`aviator comments show` before sending them again", maybe.Err)
	}
	return commentsError(err)
}

// commentResultsError fails the command when any item failed, after the
// results are printed, so scripts can tell from the exit code. It says the
// rest applied, since resending them would apply them again.
func commentResultsError(results []api.CommentResult) error {
	failed := countFailed(results)
	if failed == 0 {
		return nil
	}
	msg := fmt.Sprintf("%d of %d %s failed", failed, len(results), english.PluralWord(len(results), "item", ""))
	if applied := len(results) - failed; applied > 0 {
		msg += fmt.Sprintf("; the other %d applied, so send only the failed %s again",
			applied, english.PluralWord(failed, "item", ""))
	}
	for i := range results {
		if results[i].Error == errorUnconfirmed {
			msg += "; check on the pull request whether unconfirmed ones posted before sending them again"
			break
		}
	}
	return errors.New(msg)
}

type commentResultJSON struct {
	OK      bool               `json:"ok"`
	Thread  *commentThreadJSON `json:"thread,omitempty"`
	Error   string             `json:"error,omitempty"`
	Message string             `json:"message,omitempty"`
}

type commentResultsJSON struct {
	ID      string              `json:"id"`
	Results []commentResultJSON `json:"results"`
}

func newCommentResultsJSON(runbookNumber int, results []api.CommentResult) commentResultsJSON {
	out := commentResultsJSON{ID: formatRunbookID(runbookNumber), Results: make([]commentResultJSON, 0, len(results))}
	for i := range results {
		r := &results[i]
		rj := commentResultJSON{OK: r.OK, Error: r.Error, Message: r.Message}
		if r.Thread != nil {
			t := newCommentThreadJSON(r.Thread)
			rj.Thread = &t
		}
		out.Results = append(out.Results, rj)
	}
	return out
}

func init() {
	commentsApplyCmd.Flags().StringVar(&commentsApplyFlags.File, "file", "", "the JSON batch file, or - for stdin")
	_ = commentsApplyCmd.MarkFlagRequired("file")

	commentsCmd.AddCommand(commentsApplyCmd)
}
