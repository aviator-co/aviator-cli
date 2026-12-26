package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/drafts"
	"github.com/aviator-co/aviator-cli/internal/git"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/dustin/go-humanize/english"
	"github.com/spf13/cobra"
)

var (
	decisionTypes    = []string{"choice", "possible_bug", "risk", "question"}
	decisionOutcomes = []string{"decided", "intended", "accepted_risk", "fixed", "follow_up", "withdrawn"}
	authorRoles      = map[string]string{"person": "person", "agent": "coding_agent", "reviewer": "review_agent"}
)

// draftTarget picks the branch whose drafts a command works on.
type draftTarget struct {
	dir    string
	branch string
}

func (t *draftTarget) resolve(ctx context.Context) (drafts.Branch, error) {
	b, err := drafts.BranchAt(ctx, t.dir)
	if t.branch != "" {
		b.Name = t.branch
	}
	return b, err
}

type authorFlags struct {
	by, model, harness string
	skills             []string
}

func (f *authorFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.by, "by", "", "who made the call: person, agent or reviewer (a review agent)")
	cmd.Flags().StringVar(&f.model, "model", "", "the agent's model id")
	cmd.Flags().StringVar(&f.harness, "harness", defaultHarness(), "the tool the agent runs in")
	cmd.Flags().StringSliceVar(&f.skills, "skills", nil, "comma-separated skills the agent had loaded")
	_ = cmd.MarkFlagRequired("by")
}

func defaultHarness() string {
	if os.Getenv("CLAUDECODE") != "" {
		return "claude-code"
	}
	return ""
}

// agentSession is the id Claude Code gives both its hooks and its commands.
func agentSession() string {
	return os.Getenv("CLAUDE_CODE_SESSION_ID")
}

func (f *authorFlags) author() (api.DecisionAuthor, error) {
	role, ok := authorRoles[f.by]
	if !ok {
		return api.DecisionAuthor{}, errors.Errorf("unknown --by %q (use person, agent or reviewer)", f.by)
	}
	if role == "person" {
		return api.DecisionAuthor{Role: role}, nil
	}
	return api.DecisionAuthor{Role: role, Model: f.model, Harness: f.harness, Skills: f.skills}, nil
}

func newDecisionsDraftCmd() *cobra.Command {
	target := &draftTarget{}
	cmd := &cobra.Command{
		Use:     "draft",
		Aliases: []string{"drafts"},
		Short:   "Keep a branch's decisions on this machine until you post them",
		Long: "Record decisions as you work, before there's a review to put them on.\n" +
			"Drafts stay on this machine, one list per branch, shared by all of a\n" +
			"repository's worktrees. submit posts the ones you name to a review.",
	}
	cmd.PersistentFlags().StringVarP(&target.dir, "dir", "C", ".", "work on the repository at this path")
	cmd.PersistentFlags().StringVar(&target.branch, "branch", "", "work on this branch's drafts instead of the current one's")
	cmd.AddCommand(
		newDraftAddCmd(target), newDraftListCmd(target), newDraftEditCmd(target), newDraftCommentCmd(target),
		newDraftSettleCmd(target), newDraftRemoveCmd(target), newDraftMoveCmd(target), newDraftSubmitCmd(target),
		newDraftCheckCmd(target), newDraftStatsCmd(),
	)
	return cmd
}

func newDraftAddCmd(target *draftTarget) *cobra.Command {
	var f struct {
		authorFlags
		kind, summary, outcome, resolution, file string
		start, end                               int
	}
	cmd := &cobra.Command{
		Use:   "add <title>",
		Short: "Record a decision on this branch",
		Example: "  aviator decisions draft add \"Rate limit per account, not per repo\" --type choice \\\n" +
			"    --by person --summary \"Repos share the account's budget.\" \\\n" +
			"    --outcome decided --resolution \"Matches how GitHub meters us.\"",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			author, err := f.author()
			if err != nil {
				return err
			}
			d := drafts.Draft{
				Type: f.kind, Title: strings.TrimSpace(args[0]), Summary: f.summary,
				Outcome: f.outcome, Resolution: f.resolution, Author: author, CreatedAt: time.Now().UTC(),
				Moment: drafts.CurrentMoment(agentSession()),
			}
			if err := checkDraft(&d); err != nil {
				return err
			}
			if f.file == "" && (f.start != 0 || f.end != 0) {
				return errors.New("--start and --end need --file")
			}
			if f.file != "" {
				sha, err := git.HeadCommit(cmd.Context(), target.dir)
				if err != nil {
					return err
				}
				d.Anchor = &api.DecisionAnchor{CommitSHA: sha, FilePath: f.file, StartLine: f.start, EndLine: max(f.start, f.end)}
			}
			return changeDrafts(cmd, target, func(list *drafts.List) (*drafts.Draft, error) {
				return list.Add(d), nil
			})
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&f.kind, "type", "", strings.Join(decisionTypes, ", "))
	fl.StringVar(&f.summary, "summary", "", "what was decided, in a sentence or two")
	fl.StringVar(&f.outcome, "outcome", "", "settle it as "+strings.Join(decisionOutcomes, ", ")+"; leave out if it's still open")
	fl.StringVar(&f.resolution, "resolution", "", "why it was settled this way")
	fl.StringVar(&f.file, "file", "", "the file it's about, relative to the repository root")
	fl.IntVar(&f.start, "start", 0, "first line in --file")
	fl.IntVar(&f.end, "end", 0, "last line in --file")
	_ = cmd.MarkFlagRequired("type")
	f.register(cmd)
	return cmd
}

func newDraftListCmd(target *draftTarget) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List this branch's drafts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			b, err := target.resolve(cmd.Context())
			if err != nil {
				return err
			}
			list, err := drafts.Read(b)
			if err != nil {
				return err
			}
			live := list.Live()
			if decisionsFlags.JSON {
				return writeJSON(cmd.OutOrStdout(), map[string]any{"repo": list.Repo, "branch": list.Branch, "drafts": live})
			}
			if len(live) == 0 {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "No drafts on %s.\n", b.Name)
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), formatDrafts(live))
			return err
		},
	}
}

func newDraftEditCmd(target *draftTarget) *cobra.Command {
	var kind, title, summary string
	cmd := &cobra.Command{
		Use:   "edit <number>",
		Short: "Change a draft's type, title or summary",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeDraft(cmd, target, args[0], func(d *drafts.Draft) error {
				if d.Posted != nil && d.Outcome != "" && !slices.Contains(d.Changed, "outcome") {
					return errors.Errorf("draft %d is settled on r/%d; reopen it there first with `aviator decisions apply`",
						d.Number, d.Posted.Review)
				}
				changed := false
				for _, f := range []struct {
					name       string
					field, new *string
				}{{"type", &d.Type, &kind}, {"title", &d.Title, &title}, {"summary", &d.Summary, &summary}} {
					if cmd.Flags().Changed(f.name) {
						*f.field = *f.new
						d.MarkChanged(f.name)
						changed = true
					}
				}
				if !changed {
					return errors.New("pass --type, --title or --summary")
				}
				return checkDraft(d)
			})
		},
	}
	cmd.Flags().StringVar(&kind, "type", "", strings.Join(decisionTypes, ", "))
	cmd.Flags().StringVar(&title, "title", "", "the new title")
	cmd.Flags().StringVar(&summary, "summary", "", "the new summary")
	return cmd
}

func newDraftCommentCmd(target *draftTarget) *cobra.Command {
	f := &authorFlags{}
	cmd := &cobra.Command{
		Use:   "comment <number> <text>",
		Short: "Add to a draft's thread",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			author, err := f.author()
			if err != nil {
				return err
			}
			if strings.TrimSpace(args[1]) == "" {
				return errors.New("the comment is empty")
			}
			return changeDraft(cmd, target, args[0], func(d *drafts.Draft) error {
				d.Comments = append(d.Comments, drafts.Comment{Author: author, Body: args[1]})
				return nil
			})
		},
	}
	f.register(cmd)
	return cmd
}

func newDraftSettleCmd(target *draftTarget) *cobra.Command {
	f := &authorFlags{}
	var outcome, resolution string
	cmd := &cobra.Command{
		Use:   "settle <number>",
		Short: "Settle an open draft, or change how it was settled",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			author, err := f.author()
			if err != nil {
				return err
			}
			return changeDraft(cmd, target, args[0], func(d *drafts.Draft) error {
				if d.Posted != nil && d.Outcome != "" && !slices.Contains(d.Changed, "outcome") {
					return errors.Errorf("draft %d is already settled on r/%d; reopen it there first with `aviator decisions apply`",
						d.Number, d.Posted.Review)
				}
				d.Outcome, d.Resolution, d.Author = outcome, resolution, author
				d.MarkChanged("outcome")
				return checkDraft(d)
			})
		},
	}
	cmd.Flags().StringVar(&outcome, "outcome", "", strings.Join(decisionOutcomes, ", "))
	cmd.Flags().StringVar(&resolution, "resolution", "", "why it was settled this way")
	_ = cmd.MarkFlagRequired("outcome")
	_ = cmd.MarkFlagRequired("resolution")
	f.register(cmd)
	return cmd
}

func newDraftRemoveCmd(target *draftTarget) *cobra.Command {
	return &cobra.Command{
		Use:     "remove <number>",
		Aliases: []string{"rm"},
		Short:   "Drop a draft that isn't posted yet",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeDraft(cmd, target, args[0], func(d *drafts.Draft) error {
				if d.Posted != nil {
					return errors.Errorf("draft %d is already on r/%d; settle it as withdrawn instead", d.Number, d.Posted.Review)
				}
				now := time.Now().UTC()
				d.RemovedAt = &now
				return nil
			})
		},
	}
}

func newDraftMoveCmd(target *draftTarget) *cobra.Command {
	var to string
	cmd := &cobra.Command{
		Use:   "move <number>...",
		Short: "Move drafts to another branch, such as ones recorded before it existed",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			from, err := target.resolve(cmd.Context())
			if err != nil {
				return err
			}
			numbers, err := parseDraftNumbers(args)
			if err != nil {
				return err
			}
			dest := drafts.Branch{Repo: from.Repo, Name: to}
			if dest == from {
				return errors.Errorf("the drafts are already on %s", to)
			}
			moved, err := drafts.Move(cmd.Context(), from, dest, numbers)
			if err != nil {
				return err
			}
			return printDrafts(cmd, "moved to "+to, moved)
		},
	}
	cmd.Flags().StringVar(&to, "to", "", "the branch to move them to")
	_ = cmd.MarkFlagRequired("to")
	return cmd
}

func newDraftSubmitCmd(target *draftTarget) *cobra.Command {
	return &cobra.Command{
		Use:   "submit <review> <number>...",
		Short: "Post the drafts you name to a review (e.g. aviator decisions draft submit r/123 1 3)",
		Long: "Post the drafts you name to a review, all or none. For a draft that's\n" +
			"already there, only what changed since is sent. Running the same submit\n" +
			"again posts nothing twice.",
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			review, err := parseRunbookID(args[0])
			if err != nil {
				return err
			}
			numbers, err := parseDraftNumbers(args[1:])
			if err != nil {
				return err
			}
			b, err := target.resolve(cmd.Context())
			if err != nil {
				return err
			}
			client, err := api.NewClient()
			if err != nil {
				return err
			}
			sent, err := drafts.Submit(cmd.Context(), client, b, review, numbers)
			if err != nil {
				return err
			}
			if len(sent) == 0 && !decisionsFlags.JSON {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "Nothing new to post to %s.\n", formatRunbookID(review))
				return err
			}
			return printDrafts(cmd, "posted to "+formatRunbookID(review), sent)
		},
	}
}

func parseDraftNumbers(args []string) ([]int, error) {
	numbers := make([]int, len(args))
	for i, arg := range args {
		n, err := parseID("draft", arg)
		if err != nil {
			return nil, err
		}
		numbers[i] = n
	}
	return numbers, nil
}

func checkDraft(d *drafts.Draft) error {
	switch {
	case d.Title == "":
		return errors.New("a decision needs a title")
	case !slices.Contains(decisionTypes, d.Type):
		return errors.Errorf("unknown type %q (use %s)", d.Type, strings.Join(decisionTypes, ", "))
	case d.Outcome != "" && !slices.Contains(decisionOutcomes, d.Outcome):
		return errors.Errorf("unknown outcome %q (use %s)", d.Outcome, strings.Join(decisionOutcomes, ", "))
	case (d.Outcome == "") != (strings.TrimSpace(d.Resolution) == ""):
		return errors.New("--outcome and --resolution go together")
	}
	return nil
}

func changeDraft(cmd *cobra.Command, target *draftTarget, arg string, change func(*drafts.Draft) error) error {
	number, err := parseID("draft", arg)
	if err != nil {
		return err
	}
	return changeDrafts(cmd, target, func(list *drafts.List) (*drafts.Draft, error) {
		d, err := list.Find(number)
		if err != nil {
			return nil, err
		}
		if d.SendingTo != 0 {
			return nil, errors.Errorf("draft %d may already be on r/%d; run `aviator decisions draft submit r/%d %d` to finish that first",
				number, d.SendingTo, d.SendingTo, number)
		}
		return d, change(d)
	})
}

func changeDrafts(cmd *cobra.Command, target *draftTarget, change func(*drafts.List) (*drafts.Draft, error)) error {
	b, err := target.resolve(cmd.Context())
	if err != nil {
		return err
	}
	var changed drafts.Draft
	err = drafts.Update(cmd.Context(), b, func(list *drafts.List, _ func() error) error {
		d, err := change(list)
		if err == nil {
			changed = *d
		}
		return err
	})
	if err != nil {
		return err
	}
	verb := "saved on " + b.Name
	if changed.RemovedAt != nil {
		verb = "removed from " + b.Name
	}
	return printDrafts(cmd, verb, []drafts.Draft{changed})
}

func printDrafts(cmd *cobra.Command, verb string, changed []drafts.Draft) error {
	if decisionsFlags.JSON {
		if changed == nil {
			changed = []drafts.Draft{}
		}
		return writeJSON(cmd.OutOrStdout(), map[string]any{"drafts": changed})
	}
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s %s %s\n%s", colors.Success("✓"),
		english.Plural(len(changed), "draft", ""), verb, formatDrafts(changed))
	return err
}

func formatDrafts(list []drafts.Draft) string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "DRAFT\tSTATUS\tTYPE\tPOSTED\tTITLE")
	for i := range list {
		d := &list[i]
		status := "open"
		if d.Outcome != "" {
			status = "settled (" + d.Outcome + ")"
		}
		posted := "no"
		if d.Posted != nil {
			posted = fmt.Sprintf("%s #%d", formatRunbookID(d.Posted.Review), d.Posted.ID)
			if d.Unposted() {
				posted += ", edited since"
			}
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\n", d.Number, status, d.Type, posted, d.Title)
	}
	_ = w.Flush()
	return b.String()
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func init() {
	decisionsCmd.AddCommand(newDecisionsDraftCmd())
}
