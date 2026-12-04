package main

import (
	"fmt"
	"strconv"
	"strings"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/spf13/cobra"
)

// commentsFlags holds the flags every comments subcommand shares.
var commentsFlags struct {
	JSON bool
}

var commentsCmd = &cobra.Command{
	Use:     "comments",
	Aliases: []string{"comment"},
	Short:   "Read and write the comment threads on a session",
	// Hidden until the comments API ships on every backend.
	Hidden: true,
	Long: "A session's comments come in threads: ones written in Aviator on a\n" +
		"criterion, the intent, a scenario, a step, evidence, or a decision, and\n" +
		"ones on the session's pull requests copied from GitHub. A comment's id\n" +
		"says which: av_<n> or gh_<n>. A thread goes by its first comment's id,\n" +
		"and any of its comments' ids finds it.\n" +
		"\n" +
		"list and show read them. apply opens, replies to, edits, and resolves\n" +
		"threads from a JSON batch, each item on its own.",
}

var commentsListFlags struct {
	Status string
	Source string
	Page   int
	Limit  int
}

var commentsListCmd = &cobra.Command{
	Use:   "list <id>",
	Short: "List a session's comment threads (e.g. aviator comments list r/123 --status open)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		runbookNumber, err := parseRunbookID(args[0])
		if err != nil {
			return err
		}
		client, err := api.NewClient()
		if err != nil {
			return err
		}
		f := &commentsListFlags
		resp, err := client.ListComments(cmd.Context(), runbookNumber, api.ListCommentsParams{
			Status:  f.Status,
			Source:  f.Source,
			Page:    f.Page,
			PerPage: f.Limit,
		})
		if err != nil {
			return commentsError(err)
		}
		if commentsFlags.JSON {
			out := newCommentThreadListJSON(runbookNumber, resp.Threads)
			out.HasMore = &resp.HasMore
			out.GithubSyncedAt = resp.GithubSyncedAt
			return printJSON(out)
		}
		if f.Source != "aviator" && resp.GithubSyncedAt == nil {
			fmt.Println(colors.Faint(githubNotSyncedWarning))
		}
		if len(resp.Threads) == 0 {
			fmt.Println(noCommentsMessage(runbookNumber))
			return nil
		}
		fmt.Print(formatCommentThreadTable(resp.Threads))
		if resp.HasMore {
			fmt.Printf("\nSee more threads --page %d\n", max(f.Page, 1)+1)
		}
		return nil
	},
}

// githubNotSyncedWarning covers every reason the server leaves github_synced_at null.
const githubNotSyncedWarning = "GitHub comments may be missing: not copied yet, " +
	"not copied for this account, or no linked pull request."

// noCommentsMessage says what was listed, and past the last page says that
// instead, since "no threads" there would be a lie.
func noCommentsMessage(runbookNumber int) string {
	f := &commentsListFlags
	if f.Page > 1 {
		return fmt.Sprintf("Nothing on page %d, the listing ends before it. Try a lower --page.", f.Page)
	}
	var kind []string
	if f.Status != "" {
		kind = append(kind, f.Status)
	}
	switch f.Source {
	case "aviator":
		kind = append(kind, "Aviator")
	case "github":
		kind = append(kind, "GitHub")
	}
	kind = append(kind, "comment threads")
	return fmt.Sprintf("No %s on %s.", strings.Join(kind, " "), formatRunbookID(runbookNumber))
}

var commentsShowCmd = &cobra.Command{
	Use:   "show <id> <comment-id>",
	Short: "Show the thread holding a comment (av_<n> or gh_<n>) with all its comments",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		runbookNumber, err := parseRunbookID(args[0])
		if err != nil {
			return err
		}
		commentID, err := parseCommentID(args[1])
		if err != nil {
			return err
		}
		client, err := api.NewClient()
		if err != nil {
			return err
		}
		thread, err := client.GetCommentThread(cmd.Context(), runbookNumber, commentID)
		if err != nil {
			return commentsError(err)
		}
		if commentsFlags.JSON {
			return printJSON(newCommentThreadJSON(thread))
		}
		fmt.Print(formatCommentThreadDetail(thread))
		return nil
	},
}

// parseCommentID checks arg is av_<n> or gh_<n>, the only ids the API takes.
func parseCommentID(arg string) (string, error) {
	s := strings.TrimSpace(arg)
	prefix, number, _ := strings.Cut(s, "_")
	if n, err := strconv.Atoi(number); (prefix == "av" || prefix == "gh") && err == nil && n > 0 {
		return s, nil
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(s, "#")); err == nil && n > 0 {
		return "", errors.Errorf(
			"invalid comment ID %q, expected av_<number> or gh_<number>; a decision comment #%d is av_%d", arg, n, n)
	}
	return "", errors.Errorf("invalid comment ID %q, expected av_<number> or gh_<number>", arg)
}

// commentsError reports a bare 404 or 405, which a backend without the
// comments routes answers, as unsupported rather than as a missing session.
func commentsError(err error) error {
	return unsupportedError(err, "comments")
}

func init() {
	commentsCmd.PersistentFlags().BoolVar(&commentsFlags.JSON, "json", false,
		"print the result as a single JSON object instead of the human summary")

	lf := commentsListCmd.Flags()
	lf.StringVar(&commentsListFlags.Status, "status", "", "only open or resolved threads")
	lf.StringVar(&commentsListFlags.Source, "source", "", "only aviator (written in Aviator) or github threads")
	lf.IntVar(&commentsListFlags.Page, "page", 1, "which page to show")
	lf.IntVar(&commentsListFlags.Limit, "limit", 20, "threads per page (max 100)")

	commentsCmd.AddCommand(
		commentsListCmd,
		commentsShowCmd,
	)
	rootCmd.AddCommand(commentsCmd)
}
