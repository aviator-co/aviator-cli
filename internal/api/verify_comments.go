package api

import (
	"context"
	"fmt"
	"net/url"
)

// CommentAnchor is what a thread is on. Type is criterion, intent, session,
// overview, specbit, scenario, step, evidence, or decision for a thread
// written in Aviator, and line, file, or issue_comment for one copied from
// GitHub. Only the fields of its type are set; Label is the text the anchor
// names (a criterion, scenario, specbit, or decision title) when there is one.
// A criterion has at most one of StableKey and BaselineInvariantID.
type CommentAnchor struct {
	Type                string  `json:"type"`
	Label               string  `json:"label"`
	StableKey           *string `json:"stable_key"`
	BaselineInvariantID *int    `json:"baseline_invariant_id"`
	DecisionID          int     `json:"decision_id"`
	SpecbitID           int     `json:"specbit_id"`
	ScenarioID          int     `json:"scenario_id"`
	ScenarioStepID      int     `json:"scenario_step_id"`
	EvidenceID          int     `json:"evidence_id"`
	PRNumber            int     `json:"pr_number"`
	Path                string  `json:"path"`
	Line                int     `json:"line"`
	Side                string  `json:"side"`
	Outdated            *bool   `json:"outdated"`
}

// GithubUser is the GitHub account behind a comment copied from GitHub.
type GithubUser struct {
	Login string `json:"login"`
}

// CommentResolver is who resolved a thread: an Aviator user (ID and Name) on
// a thread written in Aviator, a GitHub account (Login) on one from GitHub.
type CommentResolver struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Login string `json:"login"`
}

// ThreadComment is one comment of a thread. ID is av_<n> or gh_<n>. User and
// Author are set on comments written in Aviator, GithubUser and AuthorType
// (human, agent, bot, or aviator) on comments from GitHub; any can be null.
type ThreadComment struct {
	ID         string          `json:"id"`
	Body       string          `json:"body"`
	User       *DecisionUser   `json:"user"`
	Author     *DecisionAuthor `json:"author"`
	GithubUser *GithubUser     `json:"github_user"`
	AuthorType string          `json:"author_type"`
	Minimized  bool            `json:"minimized"`
	CanEdit    bool            `json:"can_edit"`
	CreatedAt  string          `json:"created_at"`
	ModifiedAt string          `json:"modified_at"`
}

// CommentThread is a thread of comments, identified by its first comment's
// id. Source is aviator (written in Aviator) or github. CanReply and
// CanResolve say what the caller can do to it: a decision's thread can't be
// resolved, and a GitHub thread needs the caller's GitHub account connected.
type CommentThread struct {
	ID         string           `json:"id"`
	Source     string           `json:"source"`
	Anchor     CommentAnchor    `json:"anchor"`
	Resolved   bool             `json:"resolved"`
	ResolvedBy *CommentResolver `json:"resolved_by"`
	CanReply   bool             `json:"can_reply"`
	CanResolve bool             `json:"can_resolve"`
	URL        string           `json:"url"`
	Comments   []ThreadComment  `json:"comments"`
}

// ListCommentsParams filters and pages GET /api/v1/verify/<n>/comments.
// Status is open or resolved and Source is aviator or github, blank for both.
// A zero Page or PerPage leaves it to the server (page 1, 20 per page, at most
// 100).
type ListCommentsParams struct {
	Status  string
	Source  string
	Page    int
	PerPage int
}

// ListCommentsResponse is one page of a session's threads, oldest first.
// GithubSyncedAt is null until every linked pull request's GitHub comments
// have been copied, and stays null when the account doesn't copy them.
type ListCommentsResponse struct {
	Threads        []CommentThread `json:"threads"`
	Page           int             `json:"page"`
	PerPage        int             `json:"per_page"`
	HasMore        bool            `json:"has_more"`
	GithubSyncedAt *string         `json:"github_synced_at"`
}

// ListComments fetches one page of a session's comment threads.
func (c *Client) ListComments(
	ctx context.Context, runbookNumber int, params ListCommentsParams,
) (*ListCommentsResponse, error) {
	query := url.Values{}
	if params.Status != "" {
		query.Set("status", params.Status)
	}
	if params.Source != "" {
		query.Set("source", params.Source)
	}
	setPage(query, params.Page, params.PerPage)
	var out ListCommentsResponse
	if err := c.getJSON(ctx, commentsPath(runbookNumber), query, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetCommentThread fetches the thread holding commentID, which may be any of
// its comments.
func (c *Client) GetCommentThread(ctx context.Context, runbookNumber int, commentID string) (*CommentThread, error) {
	var out struct {
		Thread CommentThread `json:"thread"`
	}
	path := commentsPath(runbookNumber) + "/" + url.PathEscape(commentID)
	if err := c.getJSON(ctx, path, nil, &out); err != nil {
		return nil, err
	}
	return &out.Thread, nil
}

func commentsPath(runbookNumber int) string {
	return fmt.Sprintf("/api/v1/verify/%d/comments", runbookNumber)
}
