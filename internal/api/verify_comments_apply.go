package api

import (
	"context"
	"net/http"
	"time"

	"emperror.dev/errors"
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

// applyCommentsTimeout is how long apply waits for the whole batch to run. A
// gateway can cut the request off sooner (30s on Aviator cloud's load balancer).
var applyCommentsTimeout = 5 * time.Minute

// MaybeAppliedError is an ApplyComments failure after the batch was sent (a
// timeout, a dropped connection, or a 5xx), so items may have applied and
// posted to GitHub. A 4xx, or a 401 whose session can't be renewed, is a
// plain refusal: the server checks the caller and the whole batch's shape
// before applying any item.
type MaybeAppliedError struct {
	Err error
}

func (e *MaybeAppliedError) Error() string { return e.Err.Error() }

func (e *MaybeAppliedError) Unwrap() error { return e.Err }

// ApplyComments sends body, a {"threads": [...]} batch, to POST
// /api/v1/verify/<n>/comments as is. The server's strict models validate it
// and apply each item on its own; decoding and re-encoding it here would drop
// nulls and unknown keys before the server could see them.
func (c *Client) ApplyComments(ctx context.Context, runbookNumber int, body []byte) (*ApplyCommentsResponse, error) {
	// Resolve the credential first so a failure to get one isn't taken for a
	// failure after sending; the request reuses the cached token.
	if _, err := c.tokens.Token(ctx); err != nil {
		return nil, err
	}
	hc := *c.http
	hc.Timeout = applyCommentsTimeout
	long := *c
	long.http = &hc
	var out ApplyCommentsResponse
	if err := long.doPayload(ctx, http.MethodPost, commentsPath(runbookNumber), body, &out); err != nil {
		var ae *Error
		var re *renewError
		if errors.As(err, &re) || (errors.As(err, &ae) && ae.Status < http.StatusInternalServerError) {
			return nil, err
		}
		return nil, &MaybeAppliedError{Err: err}
	}
	return &out, nil
}
