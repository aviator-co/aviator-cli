package main

import (
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/spf13/cobra"
)

// decisionsSearchOptions is named so tests can reset the flags in one line.
type decisionsSearchOptions struct {
	Repos         []string
	RaisedBy      []string
	RaisedByTeams []string
	OwnerTeams    []string
	Types         []string
	Outcomes      []string
	Status        string
	Since         string
	Before        string
	Path          string
	Page          int
	Limit         int
}

var decisionsSearchFlags decisionsSearchOptions

var decisionsSearchCmd = &cobra.Command{
	Use:   "search [query]",
	Short: "Search the decisions on all of your account's sessions (e.g. aviator decisions search \"retry backoff\")",
	Long: "Search every session's decisions in your account by meaning: the\n" +
		"decisions whose text or comment threads best match the query come\n" +
		"first, and those too far from it are left out. Without a query, list\n" +
		"them most recently changed first.\n" +
		"\n" +
		"Filters narrow either one and are ANDed together; a filter given more\n" +
		"than once (or comma-separated) matches any of its values. --status open\n" +
		"with --outcome matches decisions that are open or settled with one of\n" +
		"those outcomes. Only decisions within your plan's decision history are\n" +
		"searched.",
	Args: cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		f := &decisionsSearchFlags
		query := strings.TrimSpace(strings.Join(args, " "))
		if len(args) > 0 && query == "" {
			return errors.New("the search query is blank; leave it out to list recent decisions")
		}
		now := time.Now()
		since, err := parseSince(f.Since, now)
		if err != nil {
			return err
		}
		before, err := parseSince(f.Before, now)
		if err != nil || f.Before == "all" {
			return errors.Errorf("invalid --before %q, expected <N>d or YYYY-MM-DD", f.Before)
		}
		client, err := api.NewClient()
		if err != nil {
			return err
		}
		resp, err := client.SearchDecisions(cmd.Context(), api.SearchDecisionsParams{
			Query:         query,
			Repos:         f.Repos,
			RaisedBy:      f.RaisedBy,
			RaisedByTeams: f.RaisedByTeams,
			OwnerTeams:    f.OwnerTeams,
			Types:         f.Types,
			Outcomes:      f.Outcomes,
			Status:        f.Status,
			ActiveAfter:   since.Param,
			ActiveBefore:  before.Param,
			PathPrefix:    f.Path,
			Page:          f.Page,
			PerPage:       f.Limit,
		})
		if err != nil {
			return unsupportedError(err, "searching decisions")
		}
		if decisionsFlags.JSON {
			return printJSON(newDecisionSearchJSON(query, resp))
		}
		switch {
		case len(resp.Decisions) == 0 && f.Page > 1:
			fmt.Printf("Nothing on page %d, the results end before it. Try a lower --page.\n", f.Page)
		case len(resp.Decisions) == 0:
			fmt.Println("No decisions found.")
		default:
			fmt.Print(formatDecisionSearchTable(resp.Decisions))
		}
		if resp.HasMore {
			fmt.Printf("\nSee more decisions --page %d\n", max(f.Page, 1)+1)
		}
		if resp.HistoryDays != nil {
			fmt.Println(colors.Faint(fmt.Sprintf(
				"Your plan's decision history covers the last %d days.", *resp.HistoryDays)))
		}
		return nil
	},
}

// formatDecisionSearchTable is formatDecisionTable with the session each
// decision is on, since search results span sessions.
func formatDecisionSearchTable(decisions []api.Decision) string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SESSION\tID\tSTATUS\tTYPE\tCOMMENTS\tTITLE")
	for i := range decisions {
		d := &decisions[i]
		fmt.Fprintf(w, "%s\t#%d\t%s\t%s\t%d\t%s\n", formatRunbookID(d.RunbookNumber), d.ID,
			formatDecisionStatus(d), d.Type, d.NumComments(), d.Title)
	}
	_ = w.Flush()
	return b.String()
}

type decisionRepoJSON struct {
	Org  string `json:"org"`
	Name string `json:"name"`
}

// decisionSearchResultJSON is a decision with the session (r/N) and
// repository it is on.
type decisionSearchResultJSON struct {
	SessionID string            `json:"session_id"`
	Repo      *decisionRepoJSON `json:"repo"`
	decisionJSON
}

type decisionSearchJSON struct {
	Query     string                     `json:"query,omitempty"`
	Decisions []decisionSearchResultJSON `json:"decisions"`
	HasMore   bool                       `json:"has_more"`
	// HistoryDays is null when the plan's decision history is unlimited.
	HistoryDays *int `json:"history_days"`
}

func newDecisionSearchJSON(query string, resp *api.SearchDecisionsResponse) decisionSearchJSON {
	out := decisionSearchJSON{
		Query:       query,
		Decisions:   make([]decisionSearchResultJSON, 0, len(resp.Decisions)),
		HasMore:     resp.HasMore,
		HistoryDays: resp.HistoryDays,
	}
	for i := range resp.Decisions {
		d := &resp.Decisions[i]
		r := decisionSearchResultJSON{
			SessionID:    formatRunbookID(d.RunbookNumber),
			decisionJSON: newDecisionJSON(d),
		}
		if d.Repo != nil {
			repo := decisionRepoJSON(*d.Repo)
			r.Repo = &repo
		}
		out.Decisions = append(out.Decisions, r)
	}
	return out
}

func init() {
	f := decisionsSearchCmd.Flags()
	f.StringSliceVar(&decisionsSearchFlags.Repos, "repo", nil, "only decisions in these owner/repo repositories")
	f.StringSliceVar(&decisionsSearchFlags.RaisedBy, "raised-by", nil, "only decisions raised by these users, by email")
	f.StringSliceVar(&decisionsSearchFlags.RaisedByTeams, "raised-by-team", nil,
		"only decisions raised by members of these org/team-slug teams, subteams included")
	f.StringSliceVar(&decisionsSearchFlags.OwnerTeams, "owner-team", nil,
		"only decisions on code these org/team-slug teams own")
	f.StringSliceVar(&decisionsSearchFlags.Types, "type", nil,
		"only these types (question, possible_bug, risk, choice)")
	f.StringSliceVar(&decisionsSearchFlags.Outcomes, "outcome", nil,
		"only decisions settled with these outcomes (fixed, intended, accepted_risk, follow_up, withdrawn, decided)")
	f.StringVar(&decisionsSearchFlags.Status, "status", "", "only open or settled decisions")
	f.StringVar(&decisionsSearchFlags.Since, "since", "",
		"only decisions changed since then: <N>d (e.g. 7d) or YYYY-MM-DD")
	f.StringVar(&decisionsSearchFlags.Before, "before", "",
		"only decisions last changed before then: <N>d (e.g. 7d) or YYYY-MM-DD")
	f.StringVar(&decisionsSearchFlags.Path, "path", "",
		"only decisions anchored to, or whose PR changed, a file whose path starts with this")
	f.IntVar(&decisionsSearchFlags.Page, "page", 1, "which page to show")
	f.IntVar(&decisionsSearchFlags.Limit, "limit", 20, "decisions per page (max 100)")
	decisionsCmd.AddCommand(decisionsSearchCmd)
}
