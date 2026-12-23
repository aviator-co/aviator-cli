package main

import (
	"fmt"
	"slices"
	"strings"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/spf13/cobra"
)

var attentionFlags struct {
	Repo      string
	PRs       []int
	Set       []string
	Author    bool
	Reviewers bool
	Remove    []string
	JSON      bool
}

var attentionCmd = &cobra.Command{
	Use:   "attention [r/<number>]",
	Short: "Show or change who pull requests are waiting on in the inbox",
	Long: "Show or change who pull requests are waiting on in the Aviator inbox.\n" +
		"\n" +
		"Name a Verify session (r/<number>), which stands for every open pull\n" +
		"request in it, or --repo and one or more --pr. With no changes, it shows\n" +
		"who has attention.\n" +
		"\n" +
		"--set gives attention to the PR's author or a reviewer, by GitHub login.\n" +
		"--author gives it to the author, and --reviewers to every reviewer who\n" +
		"hasn't approved, other than you and anyone you --remove. --remove takes\n" +
		"it away; `--remove me` drops your own. Removals apply after everything\n" +
		"else, so `--set alice --remove me` hands the PR to alice. When no\n" +
		"reviewer is left with attention, it goes back to the author.\n" +
		"\n" +
		"Each change applies on every named PR where that person is the author or\n" +
		"a reviewer, and every PR is checked before any changes.",
	Example: "  aviator attention r/42\n" +
		"  aviator attention r/42 --set bob --remove me\n" +
		"  aviator attention r/42 --reviewers --remove me\n" +
		"  aviator attention --repo acme/web --pr 12 --pr 13 --remove bob",
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		target, err := attentionTarget(args)
		if err != nil {
			return err
		}
		give, remove, done, err := attentionChanges(cmd, attentionFlags.Set, attentionFlags.Remove)
		if err != nil {
			return err
		}

		client, err := api.NewClient()
		if err != nil {
			return err
		}
		var roles []string
		if attentionFlags.Author {
			roles = append(roles, "author")
		}
		if attentionFlags.Reviewers {
			roles = append(roles, "reviewers")
		}
		changing := len(give) > 0 || len(roles) > 0 || len(remove) > 0 || done
		var resp *api.AttentionResponse
		if changing {
			resp, err = client.SetAttention(cmd.Context(), api.SetAttentionRequest{
				AttentionTarget: target, Give: give, GiveRoles: roles, Remove: remove, Done: done,
			})
		} else {
			resp, err = client.GetAttention(cmd.Context(), target)
		}
		if err != nil {
			return unsupportedError(err, "inbox attention")
		}
		if attentionFlags.JSON {
			return printJSON(newAttentionJSON(resp))
		}
		fmt.Print(formatAttention(resp, changing))
		return nil
	},
}

func attentionTarget(args []string) (api.AttentionTarget, error) {
	byPR := attentionFlags.Repo != "" || len(attentionFlags.PRs) > 0
	if len(args) == 1 {
		if byPR {
			return api.AttentionTarget{}, errors.New("pass a session or --repo and --pr, not both")
		}
		n, err := parseRunbookID(args[0])
		if err != nil {
			return api.AttentionTarget{}, err
		}
		return api.AttentionTarget{Session: n}, nil
	}
	if attentionFlags.Repo == "" || len(attentionFlags.PRs) == 0 {
		return api.AttentionTarget{}, errors.New("pass a session (r/<number>), or both --repo and --pr")
	}
	repo, err := parseRepo(attentionFlags.Repo)
	if err != nil {
		return api.AttentionTarget{}, err
	}
	var target api.AttentionTarget
	for _, n := range attentionFlags.PRs {
		if n <= 0 {
			return api.AttentionTarget{}, errors.Errorf("invalid --pr %d, expected a pull request number", n)
		}
		target.PullRequests = append(target.PullRequests, api.PullRequestRef{Repository: repo, Number: n})
	}
	return target, nil
}

// attentionChanges drops a leading @ from each login, so a mention can be
// pasted, and turns `--remove me` into done. A flag passed with nothing in
// it, such as --set "$LOGIN" with LOGIN unset, is refused rather than read
// as no change.
func attentionChanges(cmd *cobra.Command, add, remove []string) (give, take []string, done bool, err error) {
	blank := func(l string) bool { return strings.TrimPrefix(strings.TrimSpace(l), "@") == "" }
	for _, f := range []struct {
		name   string
		logins []string
	}{{"set", add}, {"remove", remove}} {
		if cmd.Flags().Changed(f.name) && (len(f.logins) == 0 || slices.ContainsFunc(f.logins, blank)) {
			return nil, nil, false, errors.Errorf("--%s needs a GitHub login", f.name)
		}
	}
	for _, l := range add {
		l = strings.TrimPrefix(strings.TrimSpace(l), "@")
		if strings.EqualFold(l, "me") {
			return nil, nil, false, errors.New("`me` only works with --remove; pass your GitHub login to --set")
		}
		give = append(give, l)
	}
	for _, l := range remove {
		l = strings.TrimPrefix(strings.TrimSpace(l), "@")
		if strings.EqualFold(l, "me") {
			done = true
			continue
		}
		take = append(take, l)
	}
	return give, take, done, nil
}

func formatAttention(resp *api.AttentionResponse, changed bool) string {
	var b strings.Builder
	for i, pr := range resp.PullRequests {
		if i > 0 {
			b.WriteString("\n")
		}
		var with, without []string
		for _, a := range pr.Attention {
			name := a.GithubLogin
			if a.Role == "author" {
				name += " (author)"
			}
			if a.HasAttention {
				with = append(with, name)
			} else {
				without = append(without, name)
			}
		}
		if changed {
			fmt.Fprintf(&b, "%s ", colors.Success("✓"))
		}
		fmt.Fprintf(&b, "%s/%s#%d attention\n", pr.Repository.Org, pr.Repository.Name, pr.Number)
		fmt.Fprintf(&b, "   with: %s\n", joinOrNobody(with))
		if len(without) > 0 {
			fmt.Fprintf(&b, "without: %s\n", strings.Join(without, ", "))
		}
	}
	return b.String()
}

func joinOrNobody(names []string) string {
	if len(names) == 0 {
		return "nobody"
	}
	return strings.Join(names, ", ")
}

type attentionEntryJSON struct {
	GithubLogin  string `json:"github_login"`
	Role         string `json:"role"`
	HasAttention bool   `json:"has_attention"`
	Reason       string `json:"reason"`
}

// attentionPullRequestJSON carries number and url the way show's
// pullRequestJSON does.
type attentionPullRequestJSON struct {
	Repository string `json:"repository"`
	pullRequestJSON
	Attention []attentionEntryJSON `json:"attention"`
}

type attentionJSON struct {
	PullRequests []attentionPullRequestJSON `json:"pull_requests"`
}

func newAttentionJSON(resp *api.AttentionResponse) attentionJSON {
	out := attentionJSON{PullRequests: make([]attentionPullRequestJSON, 0, len(resp.PullRequests))}
	for _, pr := range resp.PullRequests {
		entry := attentionPullRequestJSON{
			Repository:      pr.Repository.Org + "/" + pr.Repository.Name,
			pullRequestJSON: pullRequestJSON{Number: pr.Number, URL: pr.URL},
			Attention:       make([]attentionEntryJSON, 0, len(pr.Attention)),
		}
		for _, a := range pr.Attention {
			entry.Attention = append(entry.Attention, attentionEntryJSON{
				GithubLogin:  a.GithubLogin,
				Role:         a.Role,
				HasAttention: a.HasAttention,
				Reason:       a.Reason,
			})
		}
		out.PullRequests = append(out.PullRequests, entry)
	}
	return out
}

func init() {
	f := attentionCmd.Flags()
	f.StringVar(&attentionFlags.Repo, "repo", "", "GitHub repo as owner/repo, with --pr, instead of a session")
	f.IntSliceVar(&attentionFlags.PRs, "pr", nil, "pull request numbers, with --repo (comma-separated or repeated)")
	f.StringSliceVar(&attentionFlags.Set, "set", nil, "GitHub logins to give attention to (comma-separated or repeated)")
	f.BoolVar(&attentionFlags.Author, "author", false, "give attention to the PR's author")
	f.BoolVar(&attentionFlags.Reviewers, "reviewers", false,
		"give attention to every reviewer who hasn't approved, other than you and anyone removed")
	f.StringSliceVar(&attentionFlags.Remove, "remove", nil, "GitHub logins to take attention from, or me for your own; applied last")
	f.BoolVar(&attentionFlags.JSON, "json", false, "print the result as a single JSON object instead of the human summary")
}
