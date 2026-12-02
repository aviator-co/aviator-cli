package api

import (
	"context"
	"net/url"
	"strconv"
)

// AttentionTarget names a pull request by repository and number, or by the
// Verify session it's linked to. Set one or the other.
type AttentionTarget struct {
	Repository *Repository `json:"repository,omitempty"`
	PullNumber int         `json:"pull_number,omitempty"`
	Session    int         `json:"session,omitempty"`
}

// SetAttentionRequest is the body for POST /api/v1/inbox/attention. Give and
// Remove are GitHub logins. GiveRoles is "author" or "reviewers", the latter
// meaning those who haven't approved. Done drops the caller's own attention.
type SetAttentionRequest struct {
	AttentionTarget
	Give      []string `json:"give,omitempty"`
	GiveRoles []string `json:"give_roles,omitempty"`
	Remove    []string `json:"remove,omitempty"`
	Done      bool     `json:"done,omitempty"`
}

// PullRequestAttention is one participant's attention on a pull request.
type PullRequestAttention struct {
	GithubLogin  string `json:"github_login"`
	Role         string `json:"role"`
	HasAttention bool   `json:"has_attention"`
	Reason       string `json:"reason"`
}

// AttentionResponse is everyone's attention on a pull request, author first,
// from GET or POST /api/v1/inbox/attention.
type AttentionResponse struct {
	PullRequest struct {
		Repository Repository `json:"repository"`
		Number     int        `json:"number"`
	} `json:"pull_request"`
	Attention []PullRequestAttention `json:"attention"`
}

// GetAttention reads who a pull request is waiting on.
func (c *Client) GetAttention(ctx context.Context, target AttentionTarget) (*AttentionResponse, error) {
	query := url.Values{}
	if target.Session > 0 {
		query.Set("session", strconv.Itoa(target.Session))
	}
	if target.Repository != nil {
		query.Set("org", target.Repository.Org)
		query.Set("repo", target.Repository.Name)
	}
	if target.PullNumber > 0 {
		query.Set("pull_number", strconv.Itoa(target.PullNumber))
	}
	var out AttentionResponse
	if err := c.getJSON(ctx, "/api/v1/inbox/attention", query, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetAttention gives and removes attention on a pull request's inbox entry.
func (c *Client) SetAttention(ctx context.Context, req SetAttentionRequest) (*AttentionResponse, error) {
	var out AttentionResponse
	if err := c.postJSON(ctx, "/api/v1/inbox/attention", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
