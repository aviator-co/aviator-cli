package api

import (
	"context"
	"net/http"
)

// CommentResult is one batch item's outcome: Thread when OK, else Error, the
// item's error code, and Message. Error unconfirmed means a GitHub write may
// have gone through, so the item must not be sent again.
type CommentResult struct {
	OK      bool           `json:"ok"`
	Thread  *CommentThread `json:"thread"`
	Error   string         `json:"error"`
	Message string         `json:"message"`
}

// ApplyCommentsResponse is each item's result, in request order.
type ApplyCommentsResponse struct {
	Results []CommentResult `json:"results"`
}

// ApplyComments sends body, a {"threads": [...]} batch, to POST
// /api/v1/verify/<n>/comments as is. The server's strict models validate it
// and apply each item on its own; decoding and re-encoding it here would drop
// nulls and unknown keys before the server could see them.
func (c *Client) ApplyComments(ctx context.Context, runbookNumber int, body []byte) (*ApplyCommentsResponse, error) {
	var out ApplyCommentsResponse
	if err := c.doPayload(ctx, http.MethodPost, commentsPath(runbookNumber), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
