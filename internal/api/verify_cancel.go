package api

import (
	"context"
	"fmt"
)

// CancelVerifyRunResponse is the response from POST /api/v1/verify/<number>/cancel.
type CancelVerifyRunResponse struct {
	ReviewNumber int    `json:"runbook_number"`
	URL          string `json:"url"`
	RunID        int    `json:"run_id"`
	RunStatus    string `json:"run_status"`
}

// CancelVerifyRun cancels the session's in-flight verification run.
func (c *Client) CancelVerifyRun(ctx context.Context, reviewNumber int) (*CancelVerifyRunResponse, error) {
	var out CancelVerifyRunResponse
	path := fmt.Sprintf("/api/v1/verify/%d/cancel", reviewNumber)
	if err := c.postJSON(ctx, path, struct{}{}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
