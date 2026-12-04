package main

import (
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/spf13/cobra"
)

var attentionListFlags struct {
	Sections []string
	Limit    int
	JSON     bool
}

// inboxSections are the inbox's built-in sections in inbox order, with the
// heading each prints under.
var inboxSections = []struct{ name, title string }{
	{"needs_your_review", "Needs your review"},
	{"returned_to_you", "Returned to you"},
	{"approved", "Approved"},
	{"approved_by_me", "Approved by you"},
	{"waiting_for_reviewers", "Waiting for reviewers"},
	{"drafts", "Drafts"},
	{"queued", "Queued"},
}

var attentionListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the pull requests in your inbox",
	Long: "List the pull requests in your Aviator inbox, most recently changed first.\n" +
		"\n" +
		"By default it lists what needs your review, then counts the other\n" +
		"sections. --section picks the sections to list instead. With --json it\n" +
		"counts every section and, by default, lists needs_your_review,\n" +
		"returned_to_you, and approved.\n" +
		"\n" +
		"Sections: " + inboxSectionNames() + ".",
	Example: "  aviator attention list\n" +
		"  aviator attention list --section returned_to_you,approved\n" +
		"  aviator attention list --json --limit 25",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		sections, err := parseInboxSections(attentionListFlags.Sections)
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("limit") && (attentionListFlags.Limit < 1 || attentionListFlags.Limit > 50) {
			return errors.New("--limit must be between 1 and 50")
		}
		if len(sections) == 0 && !attentionListFlags.JSON {
			sections = []string{"needs_your_review"}
		}

		client, err := api.NewClient()
		if err != nil {
			return err
		}
		resp, err := client.GetInbox(cmd.Context(), sections, attentionListFlags.Limit)
		if err != nil {
			return attentionError(err)
		}
		if attentionListFlags.JSON {
			return printJSON(newInboxJSON(resp))
		}
		fmt.Print(formatInbox(resp))
		return nil
	},
}

func inboxSectionNameList() []string {
	names := make([]string, len(inboxSections))
	for i, s := range inboxSections {
		names[i] = s.name
	}
	return names
}

func inboxSectionNames() string {
	return strings.Join(inboxSectionNameList(), ", ")
}

// parseInboxSections checks each name, taking dashes for underscores, and
// returns them in inbox order without repeats.
func parseInboxSections(raw []string) ([]string, error) {
	var picked []string
	for _, r := range raw {
		name := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(r)), "-", "_")
		if !slices.Contains(inboxSectionNameList(), name) {
			return nil, errors.Errorf("unknown section %q; pick from %s", r, inboxSectionNames())
		}
		picked = append(picked, name)
	}
	var out []string
	for _, s := range inboxSections {
		if slices.Contains(picked, s.name) {
			out = append(out, s.name)
		}
	}
	return out, nil
}

func inboxSectionTitle(name string) string {
	for _, s := range inboxSections {
		if s.name == name {
			return s.title
		}
	}
	return name
}

// formatInbox lists each section that came back with its pull requests, then
// counts the rest on one line.
func formatInbox(resp *api.InboxResponse) string {
	var b strings.Builder
	var others []string
	listed := 0
	for _, s := range resp.Sections {
		if s.PullRequests == nil {
			if s.Count > 0 {
				others = append(others, fmt.Sprintf("%d %s", s.Count, strings.ToLower(inboxSectionTitle(s.Name))))
			}
			continue
		}
		if listed > 0 {
			b.WriteString("\n")
		}
		listed++
		fmt.Fprintf(&b, "%s (%d)\n", colors.Bold(inboxSectionTitle(s.Name)), s.Count)
		if len(s.PullRequests) == 0 {
			b.WriteString("  none\n")
			continue
		}
		w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
		for _, pr := range s.PullRequests {
			session := ""
			if pr.Session != nil {
				session = formatRunbookID(pr.Session.Number)
			}
			fmt.Fprintf(w, "  %s/%s#%d\t%s\t%s\t%s\n",
				pr.Repository.Org, pr.Repository.Name, pr.Number, pr.Author, session, pr.Title)
		}
		_ = w.Flush()
		if more := s.Count - len(s.PullRequests); more > 0 {
			fmt.Fprintf(&b, "  and %d more\n", more)
		}
	}
	if len(others) > 0 {
		fmt.Fprintf(&b, "\nalso: %s\n", strings.Join(others, " · "))
	}
	return b.String()
}

type inboxPullRequestJSON struct {
	Repository   string      `json:"repository"`
	Number       int         `json:"number"`
	Title        string      `json:"title"`
	URL          string      `json:"url"`
	Author       string      `json:"author"`
	Session      *sessionRef `json:"session,omitempty"`
	HasAttention bool        `json:"has_attention"`
	Reason       string      `json:"reason"`
	UpdatedAt    string      `json:"updated_at"`
}

// inboxSectionJSON leaves out has_more and pull_requests for a section that
// only has its count.
type inboxSectionJSON struct {
	Name         string                  `json:"name"`
	Count        int                     `json:"count"`
	HasMore      *bool                   `json:"has_more,omitempty"`
	PullRequests *[]inboxPullRequestJSON `json:"pull_requests,omitempty"`
}

type inboxJSON struct {
	Sections []inboxSectionJSON `json:"sections"`
}

func newInboxJSON(resp *api.InboxResponse) inboxJSON {
	out := inboxJSON{Sections: make([]inboxSectionJSON, 0, len(resp.Sections))}
	for _, s := range resp.Sections {
		section := inboxSectionJSON{Name: s.Name, Count: s.Count}
		if s.PullRequests != nil {
			more := s.Count > len(s.PullRequests)
			prs := make([]inboxPullRequestJSON, 0, len(s.PullRequests))
			for _, pr := range s.PullRequests {
				row := inboxPullRequestJSON{
					Repository:   pr.Repository.Org + "/" + pr.Repository.Name,
					Number:       pr.Number,
					Title:        pr.Title,
					URL:          pr.URL,
					Author:       pr.Author,
					HasAttention: pr.HasAttention,
					Reason:       pr.Reason,
					UpdatedAt:    pr.UpdatedAt,
				}
				if pr.Session != nil {
					ref := newSessionRef(pr.Session.Number, pr.Session.URL)
					row.Session = &ref
				}
				prs = append(prs, row)
			}
			section.HasMore, section.PullRequests = &more, &prs
		}
		out.Sections = append(out.Sections, section)
	}
	return out
}

func init() {
	f := attentionListCmd.Flags()
	f.StringSliceVar(&attentionListFlags.Sections, "section", nil, "sections to list (comma-separated or repeated)")
	f.IntVar(&attentionListFlags.Limit, "limit", 0, "most pull requests to list per section, 1 to 50 (default 10)")
	f.BoolVar(&attentionListFlags.JSON, "json", false, "print the inbox as a single JSON object instead of the human summary")
	_ = attentionListCmd.RegisterFlagCompletionFunc("section", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return inboxSectionNameList(), cobra.ShellCompDirectiveNoFileComp
	})
	attentionCmd.AddCommand(attentionListCmd)
}
