package main

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/dustin/go-humanize/english"
)

// firstLineWidth caps the first-comment column so a row fits a terminal.
const firstLineWidth = 72

// formatCommentThreadTable renders threads one per row. The first comment's
// first line is the last column so the one unpadded cell carries the long text.
func formatCommentThreadTable(threads []api.CommentThread) string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tSOURCE\tSTATUS\tCOMMENTS\tANCHOR\tFIRST COMMENT")
	for i := range threads {
		t := &threads[i]
		var first string
		if len(t.Comments) > 0 {
			first = firstLine(t.Comments[0].Body, firstLineWidth)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\n",
			t.ID, t.Source, formatThreadStatus(t), len(t.Comments), formatCommentAnchorCell(&t.Anchor), first)
	}
	_ = w.Flush()
	return b.String()
}

func formatThreadStatus(t *api.CommentThread) string {
	if t.Resolved {
		return "resolved"
	}
	return "open"
}

// formatCommentAnchor renders an anchor in a few words: its type and the id
// it names, or for GitHub the pull request and the line or file.
func formatCommentAnchor(a *api.CommentAnchor) string {
	var s string
	switch {
	case a.PRNumber > 0:
		s = fmt.Sprintf("PR #%d", a.PRNumber)
		if a.Path != "" {
			s += " " + a.Path
		}
		if a.Line > 0 {
			s += fmt.Sprintf(":%d", a.Line)
		}
		if a.Outdated != nil && *a.Outdated {
			s += " (outdated)"
		}
	default:
		s = a.Type
		for _, id := range []int{a.DecisionID, a.SpecbitID, a.ScenarioID, a.ScenarioStepID, a.EvidenceID} {
			if id > 0 {
				s += fmt.Sprintf(" #%d", id)
			}
		}
	}
	return s
}

// anchorLabelWidth caps a criterion's label in the table's anchor column.
const anchorLabelWidth = 32

// formatCommentAnchorCell is the table's anchor: a criterion's key means
// nothing to a reader, so its shortened label tells rows on different criteria
// apart. Show prints the key and the full label under the anchor instead.
func formatCommentAnchorCell(a *api.CommentAnchor) string {
	s := formatCommentAnchor(a)
	if label := firstLine(a.Label, anchorLabelWidth); a.Type == "criterion" && label != "" {
		s += ": " + label
	}
	return s
}

// formatCommentThreadDetail renders one thread and every comment in it.
func formatCommentThreadDetail(t *api.CommentThread) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s%s\n", colors.Bold(t.ID), colors.Bold(formatCommentAnchor(&t.Anchor)),
		formatHandle(t.Anchor.StableKey, t.Anchor.BaselineInvariantID))
	if label := strings.TrimSpace(t.Anchor.Label); label != "" {
		fmt.Fprintf(&b, "%s\n", indent(label, "  "))
	}
	status := formatThreadStatus(t)
	if t.ResolvedBy != nil {
		status += " by " + formatResolver(t.ResolvedBy)
	}
	fmt.Fprintf(&b, "  %s · %s · %s\n", t.Source, status, formatThreadAbilities(t))
	if t.URL != "" {
		fmt.Fprintf(&b, "  %s\n", t.URL)
	}
	fmt.Fprintf(&b, "\n%s\n", english.Plural(len(t.Comments), "comment", ""))
	for i := range t.Comments {
		c := &t.Comments[i]
		header := fmt.Sprintf("  %s %s %s", colors.Faint(c.ID), formatThreadCommentBy(c), colors.Faint(c.CreatedAt))
		if c.Minimized {
			header += " " + colors.Faint("(hidden on GitHub)")
		}
		fmt.Fprintf(&b, "%s\n%s\n", header, indent(strings.TrimSpace(c.Body), "    "))
	}
	return b.String()
}

// formatThreadAbilities says what the caller can do to the thread.
func formatThreadAbilities(t *api.CommentThread) string {
	switch {
	case t.CanReply && t.CanResolve:
		return "you can reply and resolve"
	case t.CanReply:
		return "you can reply"
	case t.CanResolve:
		return "you can resolve"
	default:
		return "read only for you"
	}
}

func formatResolver(r *api.CommentResolver) string {
	if r.Login != "" {
		return "@" + r.Login
	}
	return r.Name
}

// formatThreadCommentBy names a comment's writer: the Aviator user and the
// role they wrote as, or the GitHub login and, unless a person, what kind of
// account it is. Whatever the server sent as null is left out.
func formatThreadCommentBy(c *api.ThreadComment) string {
	var parts []string
	if c.User != nil {
		parts = append(parts, c.User.Name)
	}
	if c.Author != nil && c.Author.Role != "" {
		parts = append(parts, "as "+formatDecisionAuthor(*c.Author))
	}
	if c.GithubUser != nil {
		parts = append(parts, "@"+c.GithubUser.Login)
	} else if c.AuthorType != "" {
		parts = append(parts, "a deleted GitHub account")
	}
	if c.AuthorType != "" && c.AuthorType != "human" {
		parts = append(parts, "("+c.AuthorType+")")
	}
	return strings.Join(parts, " ")
}

// firstLine is s's first non-blank line, cut like truncateTitle.
func firstLine(s string, width int) string {
	for line := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return truncateTitle(line, width)
		}
	}
	return ""
}

type commentAnchorJSON struct {
	Type                string  `json:"type"`
	Label               string  `json:"label,omitempty"`
	StableKey           *string `json:"stable_key,omitempty"`
	BaselineInvariantID *int    `json:"baseline_invariant_id,omitempty"`
	DecisionID          int     `json:"decision_id,omitempty"`
	SpecbitID           int     `json:"specbit_id,omitempty"`
	ScenarioID          int     `json:"scenario_id,omitempty"`
	ScenarioStepID      int     `json:"scenario_step_id,omitempty"`
	EvidenceID          int     `json:"evidence_id,omitempty"`
	PRNumber            int     `json:"pr_number,omitempty"`
	Path                string  `json:"path,omitempty"`
	Line                int     `json:"line,omitempty"`
	Side                string  `json:"side,omitempty"`
	Outdated            *bool   `json:"outdated,omitempty"`
}

type commentResolverJSON struct {
	ID    int    `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	Login string `json:"login,omitempty"`
}

type githubUserJSON struct {
	Login string `json:"login"`
}

type threadCommentJSON struct {
	ID         string              `json:"id"`
	Body       string              `json:"body"`
	User       *decisionUserJSON   `json:"user"`
	Author     *decisionAuthorJSON `json:"author"`
	GithubUser *githubUserJSON     `json:"github_user"`
	// AuthorType and Minimized are set on GitHub comments only.
	AuthorType string `json:"author_type,omitempty"`
	Minimized  bool   `json:"minimized,omitempty"`
	CanEdit    bool   `json:"can_edit"`
	CreatedAt  string `json:"created_at"`
	ModifiedAt string `json:"modified_at"`
}

type commentThreadJSON struct {
	ID         string               `json:"id"`
	Source     string               `json:"source"`
	Anchor     commentAnchorJSON    `json:"anchor"`
	Resolved   bool                 `json:"resolved"`
	ResolvedBy *commentResolverJSON `json:"resolved_by"`
	CanReply   bool                 `json:"can_reply"`
	CanResolve bool                 `json:"can_resolve"`
	URL        string               `json:"url"`
	Comments   []threadCommentJSON  `json:"comments"`
}

type commentThreadListJSON struct {
	ID      string              `json:"id"`
	Threads []commentThreadJSON `json:"threads"`
	// HasMore and GithubSyncedAt are set by list, the one paged command.
	HasMore        *bool   `json:"has_more,omitempty"`
	GithubSyncedAt *string `json:"github_synced_at,omitempty"`
}

func newCommentThreadJSON(t *api.CommentThread) commentThreadJSON {
	out := commentThreadJSON{
		ID:         t.ID,
		Source:     t.Source,
		Anchor:     commentAnchorJSON(t.Anchor),
		Resolved:   t.Resolved,
		CanReply:   t.CanReply,
		CanResolve: t.CanResolve,
		URL:        t.URL,
		Comments:   make([]threadCommentJSON, 0, len(t.Comments)),
	}
	if t.ResolvedBy != nil {
		r := commentResolverJSON(*t.ResolvedBy)
		out.ResolvedBy = &r
	}
	for i := range t.Comments {
		c := &t.Comments[i]
		cj := threadCommentJSON{
			ID:         c.ID,
			Body:       c.Body,
			User:       newDecisionUserJSON(c.User),
			Author:     newDecisionAuthorJSON(c.Author),
			AuthorType: c.AuthorType,
			Minimized:  c.Minimized,
			CanEdit:    c.CanEdit,
			CreatedAt:  c.CreatedAt,
			ModifiedAt: c.ModifiedAt,
		}
		if c.GithubUser != nil {
			cj.GithubUser = &githubUserJSON{Login: c.GithubUser.Login}
		}
		out.Comments = append(out.Comments, cj)
	}
	return out
}

func newCommentThreadListJSON(runbookNumber int, threads []api.CommentThread) commentThreadListJSON {
	out := commentThreadListJSON{
		ID:      formatRunbookID(runbookNumber),
		Threads: make([]commentThreadJSON, 0, len(threads)),
	}
	for i := range threads {
		out.Threads = append(out.Threads, newCommentThreadJSON(&threads[i]))
	}
	return out
}
