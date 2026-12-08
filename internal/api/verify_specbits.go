package api

import (
	"context"
	"fmt"
	"net/http"
)

// SpecbitReference points a specbit at code. Type is file; Target is a path,
// path:40, or path:40-48.
type SpecbitReference struct {
	Type   string `json:"type"`
	Target string `json:"target"`
}

// Specbit describes one part of how a change is built: a Mermaid diagram, a
// markdown body, or both, with the files it's about.
type Specbit struct {
	ID         int                `json:"id"`
	Category   string             `json:"category"`
	Title      string             `json:"title"`
	Diagram    *string            `json:"diagram"`
	Body       *string            `json:"body"`
	References []SpecbitReference `json:"references"`
	PRNumbers  []int              `json:"pr_numbers"`
}

// SpecbitSet is one submission of a session's specbits. Author is who
// submitted it, the same shape decisions carry.
type SpecbitSet struct {
	ID        int             `json:"id"`
	Summary   *string         `json:"summary"`
	HeadSHA   *string         `json:"head_sha"`
	Author    *DecisionAuthor `json:"author"`
	CreatedAt string          `json:"created_at"`
	Specbits  []Specbit       `json:"specbits"`
}

// SpecbitSetResponse wraps a session's current specbit set, null on a GET
// before anything was submitted.
type SpecbitSetResponse struct {
	SpecbitSet *SpecbitSet `json:"specbit_set"`
}

// SubmitSpecbits sends body, a whole specbit set, to PUT
// /api/v1/verify/<n>/specbits as is. The server's strict models validate it,
// and a Go round trip would drop the unknown keys they reject.
func (c *Client) SubmitSpecbits(ctx context.Context, runbookNumber int, body []byte) (*SpecbitSetResponse, error) {
	var out SpecbitSetResponse
	err := c.doPayload(ctx, http.MethodPut, specbitsPath(runbookNumber), body, &out)
	if IsMissingRoute(err) {
		return c.submitArtifacts(ctx, runbookNumber, body)
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSpecbits fetches a session's current specbit set. SpecbitSet is nil
// when nothing has been submitted.
func (c *Client) GetSpecbits(ctx context.Context, runbookNumber int) (*SpecbitSetResponse, error) {
	var out SpecbitSetResponse
	err := c.getJSON(ctx, specbitsPath(runbookNumber), nil, &out)
	if IsMissingRoute(err) {
		return c.getArtifacts(ctx, runbookNumber)
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func specbitsPath(runbookNumber int) string {
	return fmt.Sprintf("/api/v1/verify/%d/specbits", runbookNumber)
}
