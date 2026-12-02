package main

import (
	"fmt"
	"net/http"
	"strings"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/spf13/cobra"
)

var attentionFlags struct {
	Repo      string
	PR        int
	Set       []string
	Author    bool
	Reviewers bool
	Remove    []string
	JSON      bool
}

var attentionCmd = &cobra.Command{
	Use:   "attention [r/<number>]",
	Short: "Show or change who a pull request is waiting on in the inbox",
	Long: "Show or change who a pull request is waiting on in the Aviator inbox.\n" +
		"\n" +
		"Name the pull request by its Verify session (r/<number>), or by --repo\n" +
		"and --pr. With no changes, it shows who has attention.\n" +
		"\n" +
		"--set gives attention to the PR's author or a reviewer, by GitHub login.\n" +
		"--author gives it to the author, and --reviewers to every reviewer who\n" +
		"hasn't approved. --remove takes it away; `--remove me` drops your own.\n" +
		"Removals apply after everything else, so `--set alice --remove me` hands\n" +
		"the PR to alice. When no reviewer is left with attention, it goes back\n" +
		"to the author.\n" +
		"\n" +
		"Everyone named must already be the PR's author or a reviewer.",
	Example: "  aviator attention r/42\n" +
		"  aviator attention r/42 --set bob --remove me\n" +
		"  aviator attention r/42 --reviewers --remove me\n" +
		"  aviator attention --repo acme/web --pr 12 --remove bob",
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		target, err := attentionTarget(args)
		if err != nil {
			return err
		}
		give, remove, done, err := attentionChanges(attentionFlags.Set, attentionFlags.Remove)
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
			return attentionError(err)
		}
		if attentionFlags.JSON {
			return printJSON(newAttentionJSON(resp))
		}
		fmt.Print(formatAttention(resp, changing))
		return nil
	},
}

func attentionTarget(args []string) (api.AttentionTarget, error) {
	byPR := attentionFlags.Repo != "" || attentionFlags.PR != 0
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
	if attentionFlags.Repo == "" || attentionFlags.PR <= 0 {
		return api.AttentionTarget{}, errors.New("pass a session (r/<number>), or both --repo and --pr")
	}
	repo, err := parseRepo(attentionFlags.Repo)
	if err != nil {
		return api.AttentionTarget{}, err
	}
	return api.AttentionTarget{Repository: &repo, PullNumber: attentionFlags.PR}, nil
}

// attentionChanges drops a leading @ from each login, so a mention can be
// pasted, and turns `--remove me` into done.
func attentionChanges(add, remove []string) (give, take []string, done bool, err error) {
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

// attentionError rewrites the bare 404 or 405 a backend without the inbox
// route answers into one message saying so. A JSON not-found is a real unknown
// session, repo, PR, or user and passes through unchanged.
func attentionError(err error) error {
	var ae *api.Error
	if errors.As(err, &ae) && ae.Code == "" &&
		(ae.Status == http.StatusNotFound || ae.Status == http.StatusMethodNotAllowed) {
		return errors.Errorf("this Aviator backend doesn't support inbox attention yet; %s %s returned %d",
			ae.Method, ae.Path, ae.Status)
	}
	return err
}

func formatAttention(resp *api.AttentionResponse, changed bool) string {
	var with, without []string
	for _, a := range resp.Attention {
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
	repo := resp.PullRequest.Repository.Org + "/" + resp.PullRequest.Repository.Name
	var b strings.Builder
	if changed {
		fmt.Fprintf(&b, "%s ", colors.Success("✓"))
	}
	fmt.Fprintf(&b, "%s attention\n", repo)
	fmt.Fprintf(&b, "   with: %s\n", joinOrNobody(with))
	if len(without) > 0 {
		fmt.Fprintf(&b, "without: %s\n", strings.Join(without, ", "))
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

type attentionJSON struct {
	Repository string               `json:"repository"`
	PullNumber int                  `json:"pull_number"`
	Attention  []attentionEntryJSON `json:"attention"`
}

func newAttentionJSON(resp *api.AttentionResponse) attentionJSON {
	out := attentionJSON{
		Repository: resp.PullRequest.Repository.Org + "/" + resp.PullRequest.Repository.Name,
		PullNumber: resp.PullRequest.Number,
		Attention:  make([]attentionEntryJSON, 0, len(resp.Attention)),
	}
	for _, a := range resp.Attention {
		out.Attention = append(out.Attention, attentionEntryJSON{
			GithubLogin:  a.GithubLogin,
			Role:         a.Role,
			HasAttention: a.HasAttention,
			Reason:       a.Reason,
		})
	}
	return out
}

func init() {
	f := attentionCmd.Flags()
	f.StringVar(&attentionFlags.Repo, "repo", "", "GitHub repo as owner/repo, with --pr, instead of a session")
	f.IntVar(&attentionFlags.PR, "pr", 0, "pull request number, with --repo")
	f.StringSliceVar(&attentionFlags.Set, "set", nil, "GitHub logins to give attention to (comma-separated or repeated)")
	f.BoolVar(&attentionFlags.Author, "author", false, "give attention to the PR's author")
	f.BoolVar(&attentionFlags.Reviewers, "reviewers", false, "give attention to every reviewer who hasn't approved")
	f.StringSliceVar(&attentionFlags.Remove, "remove", nil, "GitHub logins to take attention from, or me for your own; applied last")
	f.BoolVar(&attentionFlags.JSON, "json", false, "print the result as a single JSON object instead of the human summary")
}
