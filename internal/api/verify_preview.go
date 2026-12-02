package api

import (
	"context"
	"fmt"
)

// WarmPreviewRequest is the body for POST /api/v1/verify/<number>/preview.
type WarmPreviewRequest struct {
	PreviewConfigName string `json:"preview_config_name,omitempty"`
}

// SessionPreview is the session's sandbox preview, as POST and GET
// /api/v1/verify/<number>/preview return it. Status is inactive, starting,
// running, or failed; PreviewURL and ExpiresInSeconds are set only while it
// runs, and Error only when the latest launch failed.
type SessionPreview struct {
	RunbookNumber     int     `json:"runbook_number"`
	URL               string  `json:"url"`
	Status            string  `json:"status"`
	PreviewURL        *string `json:"preview_url"`
	ExpiresInSeconds  *int    `json:"expires_in_seconds"`
	PreviewConfigName *string `json:"preview_config_name"`
	Error             *string `json:"error"`
	Message           *string `json:"message"`
}

// WarmPreview starts the session's sandbox preview, or keeps a running one
// warm. It starts no verification run.
func (c *Client) WarmPreview(
	ctx context.Context, runbookNumber int, req WarmPreviewRequest,
) (*SessionPreview, error) {
	var out SessionPreview
	path := fmt.Sprintf("/api/v1/verify/%d/preview", runbookNumber)
	if err := c.postJSON(ctx, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetPreview reads the session's sandbox preview.
func (c *Client) GetPreview(ctx context.Context, runbookNumber int) (*SessionPreview, error) {
	var out SessionPreview
	path := fmt.Sprintf("/api/v1/verify/%d/preview", runbookNumber)
	if err := c.getJSON(ctx, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
