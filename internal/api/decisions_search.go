package api

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

// SearchDecisionsParams filters and pages GET /api/v1/verify/decisions. A
// blank Query lists the account's decisions most recently changed first; a
// set one ranks them by how closely they match it in meaning, best first.
// Filters are ANDed together and each list ORs within itself. Repos are
// org/name, RaisedBy emails, and RaisedByTeams and OwnerTeams org/slug.
// ActiveAfter and ActiveBefore are RFC 3339 times. A zero Page or PerPage
// leaves it to the server (page 1, 20 per page, at most 100).
type SearchDecisionsParams struct {
	Query         string
	Repos         []string
	RaisedBy      []string
	RaisedByTeams []string
	OwnerTeams    []string
	Types         []string
	Outcomes      []string
	Status        string
	ActiveAfter   string
	ActiveBefore  string
	PathPrefix    string
	Page          int
	PerPage       int
}

// SearchDecisionsResponse is one page of the account's decisions, each with
// its RunbookNumber and CommentCount. HistoryDays is how many days back the
// plan's decision history reaches, nil when unlimited.
type SearchDecisionsResponse struct {
	Decisions   []Decision `json:"decisions"`
	Page        int        `json:"page"`
	PerPage     int        `json:"per_page"`
	HasMore     bool       `json:"has_more"`
	HistoryDays *int       `json:"history_days"`
}

// SearchDecisions fetches one page of the account's decisions, without
// comments.
func (c *Client) SearchDecisions(ctx context.Context, params SearchDecisionsParams) (*SearchDecisionsResponse, error) {
	query := url.Values{}
	for key, value := range map[string]string{
		"query":         params.Query,
		"status":        params.Status,
		"active_after":  params.ActiveAfter,
		"active_before": params.ActiveBefore,
		"path_prefix":   params.PathPrefix,
	} {
		if value != "" {
			query.Set(key, value)
		}
	}
	for key, values := range map[string][]string{
		"repo":           params.Repos,
		"raised_by":      params.RaisedBy,
		"raised_by_team": params.RaisedByTeams,
		"owner_team":     params.OwnerTeams,
		"type":           params.Types,
		"outcome":        params.Outcomes,
	} {
		if len(values) > 0 {
			query.Set(key, strings.Join(values, ","))
		}
	}
	if params.Page > 0 {
		query.Set("page", strconv.Itoa(params.Page))
	}
	if params.PerPage > 0 {
		query.Set("per_page", strconv.Itoa(params.PerPage))
	}
	var out SearchDecisionsResponse
	if err := c.getJSON(ctx, "/api/v1/verify/decisions", query, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
