package api

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

// PullRequestRef names one pull request by repository and number.
type PullRequestRef struct {
	Repository Repository `json:"repository"`
	Number     int        `json:"number"`
}

// AttentionTarget names pull requests one by one, or as every open pull
// request linked to a Verify session. Set one or the other.
type AttentionTarget struct {
	PullRequests []PullRequestRef `json:"pull_requests,omitempty"`
	Session      int              `json:"session,omitempty"`
}

// SetAttentionRequest is the body for POST /api/v1/inbox/attention. Give and
// Remove are GitHub logins. GiveRoles is "author" or "reviewers", the latter
// meaning those who haven't approved, other than the caller and anyone in
// Remove. Done drops the caller's own attention. Each applies on every pull
// request where that person is the author or a reviewer.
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

// AttentionPullRequest is everyone's attention on one pull request, author
// first.
type AttentionPullRequest struct {
	Repository Repository             `json:"repository"`
	Number     int                    `json:"number"`
	URL        string                 `json:"url"`
	Attention  []PullRequestAttention `json:"attention"`
}

// AttentionResponse is the answer to GET and POST /api/v1/inbox/attention.
type AttentionResponse struct {
	PullRequests []AttentionPullRequest `json:"pull_requests"`
}

// GetAttention reads who pull requests are waiting on. Named pull requests
// must all be in one repository.
func (c *Client) GetAttention(ctx context.Context, target AttentionTarget) (*AttentionResponse, error) {
	query := url.Values{}
	if target.Session > 0 {
		query.Set("session", strconv.Itoa(target.Session))
	}
	if len(target.PullRequests) > 0 {
		numbers := make([]string, len(target.PullRequests))
		for i, pr := range target.PullRequests {
			numbers[i] = strconv.Itoa(pr.Number)
		}
		query.Set("org", target.PullRequests[0].Repository.Org)
		query.Set("repo", target.PullRequests[0].Repository.Name)
		query.Set("pull_number", strings.Join(numbers, ","))
	}
	var out AttentionResponse
	if err := c.getJSON(ctx, "/api/v1/inbox/attention", query, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetAttention gives and removes attention on pull requests' inbox entries.
func (c *Client) SetAttention(ctx context.Context, req SetAttentionRequest) (*AttentionResponse, error) {
	var out AttentionResponse
	if err := c.postJSON(ctx, "/api/v1/inbox/attention", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
