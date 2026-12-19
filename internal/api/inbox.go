package api

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

// InboxSession is the Verify session an inbox pull request is linked to.
type InboxSession struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
}

// InboxPullRequest is one pull request in an inbox section.
type InboxPullRequest struct {
	Repository   Repository    `json:"repository"`
	Number       int           `json:"number"`
	Title        string        `json:"title"`
	URL          string        `json:"url"`
	Author       string        `json:"author"`
	Session      *InboxSession `json:"session"`
	HasAttention bool          `json:"has_attention"`
	Reason       string        `json:"reason"`
	WaitingSince string        `json:"waiting_since"`
}

// InboxSection is one built-in inbox section. PullRequests is nil for a
// section that wasn't asked for, and empty for one that was but has none.
type InboxSection struct {
	Name         string             `json:"name"`
	Count        int                `json:"count"`
	PullRequests []InboxPullRequest `json:"pull_requests"`
}

// InboxResponse is the caller's inbox from GET /api/v1/inbox, every section in
// inbox order.
type InboxResponse struct {
	Sections []InboxSection `json:"sections"`
}

// GetInbox reads the caller's inbox. Sections picks which sections list their
// pull requests; empty leaves the backend's default. Limit caps each one; 0
// leaves the backend's default.
func (c *Client) GetInbox(ctx context.Context, sections []string, limit int) (*InboxResponse, error) {
	query := url.Values{}
	if len(sections) > 0 {
		query.Set("sections", strings.Join(sections, ","))
	}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	var out InboxResponse
	if err := c.getJSON(ctx, "/api/v1/inbox", query, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
